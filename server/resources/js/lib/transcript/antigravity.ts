import type { TraceEvent } from '@/types';
import { asNumber, asObject, asString, categorizeTool, payloadOf, summarizeToolInput, type Json } from './shared';
import type { SystemItem, TokenUsage, ToolCategory, ToolItem, TranscriptAdapter, TranscriptItem } from './types';

/*
 * Antigravity (Gemini) transcript.jsonl: one "step" per line, keyed by `type`:
 *   USER_INPUT       human prompt wrapped in <USER_REQUEST>…</USER_REQUEST> plus harness sections
 *                    (<ADDITIONAL_METADATA>, <USER_SETTINGS_CHANGE>, Conductor <system_instruction>s).
 *   PLANNER_RESPONSE one model response: thinking, optional markdown content, tool_calls[{name, args}] where
 *                    every arg VALUE is a JSON-encoded string; token counts on the step.
 *   GENERIC          one tool result, `Created At: …\nCompleted At: …\n` header (sometimes repeated), optional
 *                    exit_code / error. Results have no call ids; the k-th call of planner step S lands at
 *                    step_index S+k+1, with order as the fallback.
 *   SYSTEM_MESSAGE   harness injections: background-task completions, subagent reports, scheduled prompts,
 *                    notices, and "work efficiently" reminders.
 *   ERROR_MESSAGE    API errors.
 */

const TOOL_CATEGORIES: Record<string, ToolCategory> = {
    run_command: 'shell',
    read_file: 'read',
    write_file: 'write',
    edit_file: 'write',
    search_web: 'web',
    invoke_subagent: 'task',
    send_message: 'task',
    manage_task: 'task',
    update_steps: 'task',
    schedule: 'task',
    ask_question: 'other',
};

/** Decodes one JSON-encoded arg value, tolerating values cut by the collector's `<truncated N bytes>` marker. */
function decodeArg(v: unknown): unknown {
    if (typeof v !== 'string') return v;
    try {
        return JSON.parse(v);
    } catch {
        // fall through
    }
    const marker = v.match(/\n?<truncated \d+ bytes>\s*$/);
    const head = marker ? v.slice(0, marker.index) : v;
    if (head.startsWith('"')) {
        // Close the cut string; drop a dangling escape first.
        for (const candidate of [head + '"', head.replace(/\\+$/, '') + '"', head.replace(/\\[^"]*$/, '') + '"']) {
            try {
                const s = JSON.parse(candidate) as string;
                return marker ? `${s}\n${marker[0].trim()}` : s;
            } catch {
                // try next
            }
        }
        return v.slice(1);
    }
    return v;
}

function decodeArgs(args: unknown): Json {
    const o = asObject(args);
    if (!o) return {};
    const out: Json = {};
    for (const [k, v] of Object.entries(o)) out[k] = decodeArg(v);
    return out;
}

function firstLine(s: string | undefined, max = 200): string | undefined {
    const t = s?.trim().split('\n')[0]?.trim();
    return t ? t.slice(0, max) : undefined;
}

function summarize(name: string, input: Json, toolSummary: string | undefined): string | undefined {
    if (toolSummary) return firstLine(toolSummary);
    const str = (k: string) => asString(input[k]);
    switch (name) {
        case 'read_file': {
            const path = str('Path');
            if (!path) break;
            const start = asNumber(input.StartLine) ?? (str('StartLine') ? Number(str('StartLine')) : undefined);
            const end = asNumber(input.EndLine) ?? (str('EndLine') ? Number(str('EndLine')) : undefined);
            return start !== undefined ? `${path}:${start}${end !== undefined ? `-${end}` : ''}` : path;
        }
        case 'write_file':
        case 'edit_file':
            return str('Path');
        case 'search_web': {
            const q = str('query');
            const domain = str('domain');
            return q ? firstLine(domain ? `${q} (${domain})` : q) : undefined;
        }
        case 'invoke_subagent':
            return firstLine(str('Role')) ?? firstLine(str('Prompt'));
        case 'send_message': {
            const msg = firstLine(str('Message'), 160);
            const to = str('Recipient');
            return to && msg ? `→ ${to}: ${msg}` : (msg ?? to);
        }
        case 'schedule':
            return firstLine(str('Prompt'));
        case 'manage_task':
            return [str('Action'), str('TaskId')].filter(Boolean).join(' ') || undefined;
        case 'update_steps':
            return Array.isArray(input.steps) ? `${input.steps.length} steps` : undefined;
        case 'ask_question': {
            const q = Array.isArray(input.questions) ? asObject(input.questions[0]) : null;
            return firstLine(asString(q?.question) ?? asString(q?.Question) ?? asString(q?.text));
        }
    }
    return summarizeToolInput(input);
}

function toIso(s: string | undefined): string | undefined {
    if (!s) return undefined;
    const d = new Date(s.trim());
    return Number.isNaN(d.getTime()) ? undefined : d.toISOString();
}

const HEADER_RE = /^(?:Created At: ([^\n]+)\n)(?:Completed At: ([^\n]+)\n?)?/;
const TRUNC_PREAMBLE_RE =
    /^The tool's output was truncated due to being too long\. You can find the full output in a file at [^\n]*\n+(?:Here is a preview with the middle of the output truncated:\n)?/;

/** Strips the GENERIC bookkeeping header(s) and returns its timestamps. */
function parseResult(content: string): { createdAt?: string; completedAt?: string; text: string } {
    let text = content;
    let createdAt: string | undefined;
    let completedAt: string | undefined;
    for (let guard = 0; guard < 6; guard++) {
        const h = text.match(HEADER_RE);
        if (h) {
            createdAt ??= toIso(h[1]);
            completedAt ??= h[2] ? toIso(h[2]) : undefined;
            text = text.slice(h[0].length);
            continue;
        }
        const t = text.match(TRUNC_PREAMBLE_RE);
        if (t) {
            text = text.slice(t[0].length);
            continue;
        }
        break;
    }
    // Instructions to the model appended to background-task notices.
    text = text.replace(/\n*YOU MUST TAKE ONE OF THE FOLLOWING[\s\S]*$/, '');
    return { createdAt, completedAt, text: text.replace(/\s+$/, '') };
}

function exitCodeOf(text: string): number | undefined {
    const m = text.match(/^Command exited with code (-?\d+)\./m);
    return m ? Number(m[1]) : undefined;
}

/** Keeps only the human request from a USER_INPUT step. */
export function cleanUserInput(content: string): string {
    const blocks = [...content.matchAll(/<USER_REQUEST>([\s\S]*?)(?:<\/USER_REQUEST>|$)/g)].map((m) => m[1]);
    let text = blocks.length
        ? blocks.join('\n\n')
        : content.replace(/<(ADDITIONAL_METADATA|USER_SETTINGS_CHANGE)>[\s\S]*?(?:<\/\1>|$)/g, '');
    // An unclosed USER_REQUEST (truncated payload) may run into the trailing sections.
    text = text.replace(/<(ADDITIONAL_METADATA|USER_SETTINGS_CHANGE)>[\s\S]*$/, '');
    // Harness instructions (e.g. Conductor) injected inside the request.
    text = text.replace(/<system_instruction>[\s\S]*?<\/system_instruction>/g, '');
    return text.replace(/\n{3,}/g, '\n\n').trim();
}

function settingsChanges(content: string): string[] {
    const out: string[] = [];
    for (const m of content.matchAll(/<USER_SETTINGS_CHANGE>([\s\S]*?)<\/USER_SETTINGS_CHANGE>/g)) {
        const c = m[1].match(/changed setting `([^`]+)` from (.+?) to (.+?)\.(?:\s|$)/);
        if (c && c[2] !== 'None') out.push(`${c[1]}: ${c[2]} → ${c[3]}`);
    }
    return out;
}

interface ParsedSystemMessage {
    timestamp?: string;
    sender?: string;
    content: string;
}

/** Parses `<SYSTEM_MESSAGE>[Message] timestamp=… sender=… priority=… content=…</SYSTEM_MESSAGE>`. */
function parseSystemMessage(raw: string): ParsedSystemMessage | null {
    // The preamble mentions "<SYSTEM_MESSAGE>" inline; the real block starts on its own line.
    const start = raw.search(/(?:^|\n)<SYSTEM_MESSAGE>/);
    const inner = (start >= 0 ? raw.slice(start).replace(/^\n?<SYSTEM_MESSAGE>\n?/, '') : raw).replace(
        /\n?<\/SYSTEM_MESSAGE>\s*$/,
        '',
    );
    const m = inner.match(/^\[Message\] timestamp=(\S+) sender=(\S+)(?: priority=\S+)? content=([\s\S]*)$/);
    if (!m) return null; // plain reminders / injected guidance
    return { timestamp: toIso(m[1]), sender: m[2], content: m[3].trim() };
}

function usageOf(p: Json, e: TraceEvent): TokenUsage | undefined {
    const input = asNumber(p.input_tokens) ?? e.input_tokens;
    const output = asNumber(p.output_tokens) ?? e.output_tokens;
    const cacheRead = asNumber(p.cache_read_tokens) ?? e.cache_read_tokens;
    if (!input && !output && !cacheRead) return undefined;
    const u: TokenUsage = {};
    if (input) u.input = input;
    if (output) u.output = output;
    if (cacheRead) u.cacheRead = cacheRead;
    return u;
}

/** Builds a minimal step from the event columns when the raw payload is missing or was truncated by the client. */
function syntheticStep(e: TraceEvent): Json | null {
    const content = e.content_preview ?? '';
    const base: Json = { created_at: e.occurred_at, content };
    switch (e.event_type) {
        case 'user_message':
            return { ...base, type: 'USER_INPUT' };
        case 'assistant_message':
            return { ...base, type: 'PLANNER_RESPONSE' };
        case 'tool_use':
            return {
                type: 'PLANNER_RESPONSE',
                created_at: e.occurred_at,
                tool_calls: [{ name: e.tool_name || 'tool', args: {} }],
            };
        case 'tool_result':
            return { ...base, type: 'GENERIC' };
        case 'system':
            if (content.startsWith('Created At:')) return { ...base, type: 'GENERIC' };
            if (content.includes('<SYSTEM_MESSAGE>')) return { ...base, type: 'SYSTEM_MESSAGE' };
            return null;
        default:
            return null;
    }
}

export const antigravityAdapter: TranscriptAdapter = (events) => {
    const out: TranscriptItem[] = [];
    /** Calls of the latest planner step still waiting for a result, in call order. */
    let pending: ToolItem[] = [];
    /** step_index a result is expected at → the call it belongs to. */
    const byStep = new Map<number, ToolItem>();
    /** Background task id → the call that launched it. */
    const byTask = new Map<string, ToolItem>();
    /** Subagent conversation id → its role, from invoke_subagent calls/results. */
    const subagents = new Map<string, string>();
    let lastModelError: SystemItem | null = null;
    /** Sender of the task a subagent session starts with (it has no human prompt). */
    let parentSender: string | undefined;

    for (const e of events) {
        const raw = payloadOf(e);
        const p = raw && !raw._truncated && typeof raw.type === 'string' ? raw : syntheticStep(e);
        if (!p) continue;
        const type = (asString(p.type) ?? '').toUpperCase();
        const at = toIso(asString(p.created_at)) ?? e.occurred_at;
        const stepIndex = asNumber(p.step_index);
        const base = { eventId: e.id, sequence: e.sequence, at };
        const content = asString(p.content) ?? '';

        switch (type) {
            case 'USER_INPUT': {
                const text = cleanUserInput(content);
                if (text) out.push({ ...base, id: String(e.id), kind: 'user', text });
                const changes = settingsChanges(content);
                if (changes.length) {
                    out.push({
                        ...base,
                        id: `${e.id}:settings`,
                        kind: 'system',
                        label: 'Settings changed',
                        text: changes.join('\n'),
                        level: 'info',
                    });
                }
                break;
            }

            case 'PLANNER_RESPONSE': {
                pending = [];
                const model = asString(p.model) ?? e.model ?? undefined;
                let usage = usageOf(p, e);
                const thinking = asString(p.thinking)?.trim();
                if (thinking) out.push({ ...base, id: `${e.id}:thinking`, kind: 'thinking', text: thinking });
                const text = content.trim();
                if (text) {
                    out.push({ ...base, id: `${e.id}:text`, kind: 'assistant', text, model, usage });
                    usage = undefined;
                }
                const calls = Array.isArray(p.tool_calls) ? p.tool_calls : [];
                calls.forEach((c, i) => {
                    const call = asObject(c);
                    const name = asString(call?.name) ?? (typeof c === 'string' ? c : undefined) ?? 'tool';
                    const input = decodeArgs(call?.args);
                    const toolSummary = asString(input.toolSummary);
                    delete input.toolSummary;
                    const item: ToolItem = {
                        ...base,
                        id: `${e.id}:tool:${i}`,
                        kind: 'tool',
                        name,
                        category: TOOL_CATEGORIES[name] ?? categorizeTool(name),
                        input,
                        summary: summarize(name, input, toolSummary),
                        model,
                        usage,
                    };
                    usage = undefined;
                    out.push(item);
                    pending.push(item);
                    if (stepIndex !== undefined) byStep.set(stepIndex + i + 1, item);
                });
                const error = asString(p.error);
                if (error) {
                    lastModelError = {
                        ...base,
                        id: `${e.id}:error`,
                        kind: 'system',
                        label: 'Model error',
                        text: error,
                        level: 'error',
                    };
                    out.push(lastModelError);
                }
                break;
            }

            case 'GENERIC': {
                const { createdAt, completedAt, text } = parseResult(content);
                const error = asString(p.error);
                const status = asString(p.status);
                let tool = stepIndex !== undefined ? byStep.get(stepIndex) : undefined;
                if (tool && tool.resultEventId !== undefined) tool = undefined;
                if (!tool) tool = pending.find((t) => t.resultEventId === undefined);
                if (stepIndex !== undefined) byStep.delete(stepIndex);
                if (!tool) {
                    // A result with no call to attach to: only worth showing when it failed.
                    if (error) {
                        out.push({
                            ...base,
                            id: String(e.id),
                            kind: 'system',
                            label: 'Tool error',
                            text: error,
                            level: 'warning',
                        });
                    }
                    break;
                }
                pending = pending.filter((t) => t !== tool);
                tool.output = text || error || '';
                tool.resultEventId = e.id;
                if (createdAt && createdAt >= tool.at) tool.at = createdAt;
                if (completedAt) tool.endedAt = completedAt;
                else if (status !== 'RUNNING') tool.endedAt = at;
                const exit = asNumber(p.exit_code) ?? exitCodeOf(text);
                if (error || status === 'ERROR' || (exit !== undefined && exit !== 0)) tool.isError = true;
                if (status === 'RUNNING') {
                    const taskId = text.match(/background task with task id: (\S+)/)?.[1];
                    if (taskId) byTask.set(taskId, tool);
                }
                if (tool.name === 'invoke_subagent') {
                    const conv = text.match(/"conversationId":\s*"([^"]+)"/)?.[1];
                    const role = asString(asObject(tool.input)?.Role);
                    if (conv) subagents.set(conv, role || 'Subagent');
                }
                break;
            }

            case 'SYSTEM_MESSAGE': {
                const msg = parseSystemMessage(content);
                if (!msg) break; // reminders and other injected guidance
                const msgAt = msg.timestamp ?? at;
                const done = msg.content.match(/^Task id "([^"]+)" (finished|was canceled) with result:\n?([\s\S]*)$/);
                if (done) {
                    const [, taskId, how, result] = done;
                    const tool = byTask.get(taskId);
                    const resultText = parseResult(result).text;
                    if (tool) {
                        tool.output = resultText;
                        tool.endedAt = msgAt;
                        const exit = exitCodeOf(resultText);
                        tool.isError = exit !== undefined && exit !== 0 ? true : undefined;
                        byTask.delete(taskId);
                    } else {
                        const exit = exitCodeOf(resultText);
                        out.push({
                            ...base,
                            at: msgAt,
                            id: String(e.id),
                            kind: 'system',
                            label: how === 'finished' ? 'Background task finished' : 'Background task canceled',
                            text: resultText,
                            level: exit !== undefined && exit !== 0 ? 'warning' : 'info',
                        });
                    }
                    break;
                }
                if (msg.content.startsWith('Background command is still running after')) break;
                const sender = msg.sender ?? '';
                let label: string;
                let level: SystemItem['level'] = 'info';
                let text = msg.content;
                if (sender === 'system') {
                    label = 'Notice';
                    level = 'warning';
                    text = text.replace(/^\[Notice\]\s*/, '');
                } else if (sender.includes('/task-')) {
                    label = 'Scheduled prompt';
                } else if (subagents.has(sender)) {
                    label = `Report from ${subagents.get(sender)}`;
                } else {
                    if (!parentSender && !out.some((i) => i.kind === 'user')) parentSender = sender;
                    label = sender === parentSender ? 'Message from parent agent' : 'Agent message';
                }
                out.push({ ...base, at: msgAt, id: String(e.id), kind: 'system', label, text, level });
                break;
            }

            case 'ERROR_MESSAGE': {
                const error = asString(p.error) ?? content;
                if (!error) break;
                if (lastModelError?.text && error.includes(lastModelError.text)) {
                    lastModelError.text = error;
                    lastModelError.label = 'API error';
                    lastModelError = null;
                    break;
                }
                out.push({
                    ...base,
                    id: String(e.id),
                    kind: 'system',
                    label: 'API error',
                    text: error,
                    level: 'error',
                });
                break;
            }

            default:
                break;
        }
    }
    // A call whose result never arrived keeps the planner's timestamp, which can precede a sibling's start.
    let prevAt = '';
    for (const item of out) {
        if (item.kind === 'tool' && item.resultEventId === undefined && item.at < prevAt) item.at = prevAt;
        prevAt = item.at;
    }
    return out;
};
