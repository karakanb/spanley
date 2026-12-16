import type { TraceEvent } from '@/types';
import {
    asNumber,
    asObject,
    asString,
    categorizeTool,
    contentToText,
    parseMaybeJson,
    payloadOf,
    summarizeToolInput,
} from './shared';
import type { Json } from './shared';
import type {
    AssistantItem,
    SystemItem,
    TokenUsage,
    ToolCategory,
    ToolItem,
    TranscriptAdapter,
    TranscriptItem,
} from './types';

/**
 * Codex CLI rollout adapter.
 *
 * Rollout lines are `{timestamp, type, payload}`:
 * - `response_item`: the model-visible history (message / reasoning / function_call / custom_tool_call /
 *   local_shell_call / web_search_call / tool_search_call and their `*_output` results, paired by `call_id`).
 * - `event_msg`: UI events. `user_message` / `agent_message` / `agent_reasoning` / `item_completed` mostly
 *   duplicate response items and are only used when no matching response item exists; `token_count` carries
 *   per-response usage; `turn_aborted` / `error` / `stream_error` / `warning` become system items.
 * - `token_usage_record`: per-response usage (preferred over token_count when present).
 * - `turn_context` (model), `session_meta`, `world_state`, `inter_agent_communication_metadata`: bookkeeping.
 *
 * A session can contain several rollout files (e.g. a spawned sub-agent inherits the parent's history), so lines
 * are re-sorted by their own timestamp and response items are de-duplicated by `payload.id` / `call_id`.
 */

interface Entry {
    e: TraceEvent;
    p: Json | null;
    at: string;
    ts: number;
    idx: number;
}

/** User-role messages Codex injects into history that are not typed by the human. */
const INJECTED_PREFIXES = [
    '<environment_context>',
    '<user_instructions>',
    '# AGENTS.md instructions',
    '<INSTRUCTIONS>',
    '<turn_aborted>',
    '<subagent_notification>',
    '<user_shell_command>',
    '<collaboration_mode>',
    '<permissions instructions>',
    '<skills_instructions>',
];

/** Harness wrapper blocks that can surround the human text inside one user message (e.g. Conductor). */
const WRAPPER_BLOCK = /<(system_instruction|system-reminder|environment_context|user_instructions)>[\s\S]*?<\/\1>/g;

function cleanUserText(text: string): string {
    const t = text.replace(WRAPPER_BLOCK, '').trim();
    if (!t) return '';
    if (INJECTED_PREFIXES.some((p) => t.startsWith(p))) return '';
    return t;
}

/** Cleans every text block of a user message separately (Codex packs AGENTS.md + env context as separate blocks). */
function userTextFromContent(content: unknown): string {
    if (typeof content === 'string') return cleanUserText(content);
    if (!Array.isArray(content)) return '';
    return content
        .map((b) => {
            const o = asObject(b);
            if (!o) return typeof b === 'string' ? cleanUserText(b) : '';
            const ty = asString(o.type);
            if (ty === 'input_image' || ty === 'image') return '[image]';
            return cleanUserText(asString(o.text) ?? '');
        })
        .filter(Boolean)
        .join('\n\n');
}

function norm(s: string): string {
    return s.replace(/\s+/g, ' ').trim();
}

function reasoningText(p: Json): string {
    const fromList = (v: unknown) =>
        Array.isArray(v)
            ? v
                  .map((b) => (typeof b === 'string' ? b : (asString(asObject(b)?.text) ?? '')))
                  .filter((s) => s.trim())
                  .join('\n\n')
            : '';
    return fromList(p.summary) || fromList(p.summary_text) || fromList(p.content) || fromList(p.raw_content);
}

function toUsage(u: Json | null): TokenUsage | undefined {
    if (!u) return undefined;
    const input = asNumber(u.input_tokens) ?? 0;
    const cacheRead = asNumber(u.cached_input_tokens) ?? 0;
    const cacheWrite = asNumber(u.cache_write_input_tokens) ?? 0;
    const output = asNumber(u.output_tokens) ?? 0;
    if (!input && !output && !cacheRead && !cacheWrite) return undefined;
    // OpenAI-style input_tokens include cached and cache-write tokens; report them separately.
    const usage: TokenUsage = { input: Math.max(0, input - cacheRead - cacheWrite), output };
    if (cacheRead) usage.cacheRead = cacheRead;
    if (cacheWrite) usage.cacheWrite = cacheWrite;
    return usage;
}

// ---------------------------------------------------------------------------------------------------------------
// Tool calls

function shellCommandString(cmd: unknown): string | undefined {
    if (typeof cmd === 'string') return cmd;
    if (!Array.isArray(cmd)) return undefined;
    const parts = cmd.filter((c): c is string => typeof c === 'string');
    if (parts.length >= 3 && /(^|\/)(ba|z|da)?sh$/.test(parts[0]) && /^-l?c$/.test(parts[1])) {
        return parts.slice(2).join(' ');
    }
    return parts.join(' ');
}

function firstLine(s: string | undefined): string | undefined {
    if (!s) return undefined;
    const line = s
        .split('\n')
        .map((l) => l.trim())
        .find(Boolean);
    return line ? line.slice(0, 200) : undefined;
}

/**
 * The string passed as `cmd:` in an exec cell. A linear scan, not a regex: a backtracking pattern
 * hangs on long commands full of escapes whose closing quote was clipped away.
 */
function cmdLiteral(code: string): string | undefined {
    const start = /\bcmd\s*:\s*(["'`])/.exec(code);
    if (!start) return undefined;
    const quote = start[1];
    let out = '';
    for (let i = start.index + start[0].length; i < code.length; i++) {
        const c = code[i];
        if (c === '\\') {
            out += c + (code[i + 1] ?? '');
            i++;
        } else if (c === quote) {
            return out;
        } else {
            out += c;
        }
    }
    return out;
}

/** `exec` runs a JavaScript cell that calls nested tools (`tools.exec_command({cmd: ...})`, `tools.mcp__x__y(...)`). */
function describeExecCell(code: string): { summary?: string; category: ToolCategory } {
    const nested = [...new Set([...code.matchAll(/\btools\.([A-Za-z0-9_$]+)\s*\(/g)].map((m) => m[1]))];
    let category: ToolCategory = 'shell';
    if (nested.length > 0 && nested.every((n) => n.startsWith('mcp__'))) category = 'mcp';
    else if (nested.length > 0 && nested.every((n) => n.startsWith('web__'))) category = 'web';

    const cmd = cmdLiteral(code);
    if (cmd !== undefined) return { summary: firstLine(cmd.replace(/\\n/g, '\n')), category };
    if (nested.length > 0) return { summary: nested.join(', ').slice(0, 200), category };
    const body = code
        .split('\n')
        .filter((l) => !l.trim().startsWith('// @exec'))
        .join('\n');
    return { summary: firstLine(body), category };
}

function describePatch(patch: string): string | undefined {
    const files = [...patch.matchAll(/^\*\*\* (?:Add|Update|Delete) File: (.+)$/gm)].map((m) => m[1].trim());
    return files.length ? files.join(', ').slice(0, 200) : firstLine(patch);
}

function categorize(name: string, namespace?: string): ToolCategory {
    if (namespace?.startsWith('mcp__')) return 'mcp';
    if (namespace === 'collaboration') return 'task';
    switch (name) {
        case 'exec_command':
        case 'write_stdin':
        case 'shell':
        case 'local_shell':
        case 'exec':
            return 'shell';
        case 'apply_patch':
            return 'write';
        case 'update_plan':
        case 'spawn_agent':
        case 'send_message':
        case 'wait':
            return 'task';
        case 'view_image':
            return 'read';
        case 'web_search':
            return 'web';
        case 'tool_search':
            return 'search';
        default:
            return categorizeTool(name);
    }
}

function summarizeArgs(name: string, input: unknown): string | undefined {
    const o = asObject(input);
    if (o) {
        if (o.command !== undefined) {
            const c = shellCommandString(o.command);
            if (c) return firstLine(c);
        }
        if (name === 'spawn_agent' && typeof o.task_name === 'string') return o.task_name;
        if (name === 'send_message' && typeof o.target === 'string') return `to ${o.target}`;
        if (name === 'wait' && typeof o.cell_id === 'string') return `cell ${o.cell_id}`;
        if (name === 'update_plan' && Array.isArray(o.plan)) return `${o.plan.length} steps`;
    }
    if (typeof input === 'string' && name === 'apply_patch') return describePatch(input);
    return summarizeToolInput(input) ?? primitiveArgs(o);
}

/** Last resort for arbitrary (e.g. MCP) args: `app=Finder x=10 y=20`. */
function primitiveArgs(o: Json | null): string | undefined {
    if (!o) return undefined;
    const parts = Object.entries(o)
        .filter(([, v]) => ['string', 'number', 'boolean'].includes(typeof v))
        .map(([k, v]) => `${k}=${String(v).split('\n')[0]}`);
    return parts.length ? parts.join(' ').slice(0, 200) : undefined;
}

function webSearchSummary(action: Json | null): string | undefined {
    if (!action) return undefined;
    const queries = Array.isArray(action.queries) ? action.queries.filter((q) => typeof q === 'string') : [];
    return firstLine(
        asString(action.query) ?? (queries.length ? queries.join(' | ') : undefined) ?? asString(action.url),
    );
}

// ---------------------------------------------------------------------------------------------------------------
// Tool output

const HEADER_LINE = /^(Script completed|Wall time:? [\d.]+ ?seconds?|Chunk ID: \S+|Original token count: \d+)$/;
const ERROR_HEADER = /^Script (failed|error|threw|timed out)/i;

/** Strips Codex's bookkeeping header (`Script completed / Wall time … / Output:`), keeping exit codes and errors. */
function stripHeader(text: string): { text: string; isError: boolean } {
    const lines = text.split('\n');
    const outIdx = lines.findIndex((l) => l === 'Output:');
    const isError = ERROR_HEADER.test(lines[0] ?? '');
    if (outIdx === -1 || outIdx > 8) return { text, isError };
    const exitRe = /^(?:Process exited with code|Exit code:) (\d+)$/;
    const header = lines.slice(0, outIdx).map((l) => l.trim());
    const exit = header.map((l) => l.match(exitRe)).find(Boolean);
    // Exit code 0 is noise; a non-zero one is kept (at the end, where readers look for it).
    const kept = header.filter((l) => l && !HEADER_LINE.test(l) && !exitRe.test(l));
    const body = flattenContentJson(lines.slice(outIdx + 1).join('\n'));
    const failed = !!exit && exit[1] !== '0';
    return {
        text: [...kept, body, failed ? `\nExit code: ${exit[1]}` : ''].filter((s) => s.trim()).join('\n'),
        isError: isError || failed,
    };
}

/** MCP results are often serialized content blocks: `[{"type":"text","text":"…"}]`. */
function flattenContentJson(text: string): string {
    const parsed = parseMaybeJson(text);
    if (!Array.isArray(parsed) || parsed.length === 0) return text;
    const blocks = parsed.map(asObject);
    if (!blocks.every((b) => b && typeof b.type === 'string')) return text;
    return blocks
        .map((b) => (b?.type === 'text' ? (asString(b.text) ?? '') : b?.type === 'image' ? '[image]' : ''))
        .filter(Boolean)
        .join('\n');
}

function exitSuffix(code: number | undefined): string {
    return code !== undefined && code !== 0 ? `\n\nExit code: ${code}` : '';
}

/** One nested result inside an `exec` cell's output (often JSON from `exec_command` or Promise.allSettled). */
function formatBlockText(text: string): { text: string; isError: boolean } {
    const parsed = parseMaybeJson(text);
    let o = asObject(parsed);
    if (!o) return { text, isError: false };
    let isError = false;
    if (o.status === 'rejected') {
        const reason = o.reason;
        return { text: typeof reason === 'string' ? reason : JSON.stringify(reason, null, 2), isError: true };
    }
    if (o.status === 'fulfilled' && 'value' in o) {
        const v = o.value;
        if (typeof v === 'string') return { text: v, isError };
        o = asObject(v);
        if (!o) return { text: JSON.stringify(v, null, 2), isError };
    }
    if (typeof o.output === 'string' && ('exit_code' in o || 'chunk_id' in o || 'wall_time_seconds' in o)) {
        const code = asNumber(o.exit_code);
        return { text: o.output + exitSuffix(code), isError: code !== undefined && code !== 0 };
    }
    if (Array.isArray(o.content)) {
        return { text: contentToText(o.content), isError: o.isError === true || o.is_error === true };
    }
    return { text, isError };
}

function formatOutput(raw: unknown): { text: string; isError: boolean } {
    if (Array.isArray(raw)) {
        let isError = false;
        const parts: string[] = [];
        raw.forEach((b, i) => {
            const o = asObject(b);
            const ty = asString(o?.type);
            if (ty === 'input_image' || ty === 'image') {
                parts.push('[image]');
                return;
            }
            let t = typeof b === 'string' ? b : (asString(o?.text) ?? '');
            if (i === 0) {
                const h = stripHeader(t);
                t = h.text;
                isError ||= h.isError;
            } else {
                const f = formatBlockText(t);
                t = f.text;
                isError ||= f.isError;
            }
            if (t.trim()) parts.push(t);
        });
        return { text: parts.join('\n'), isError };
    }
    if (typeof raw !== 'string') {
        const o = asObject(raw);
        if (!o) return { text: '', isError: false };
        return formatOutputObject(o) ?? { text: JSON.stringify(o, null, 2), isError: false };
    }
    const parsed = asObject(parseMaybeJson(raw));
    if (parsed) {
        const f = formatOutputObject(parsed);
        if (f) return f;
    }
    const h = stripHeader(raw);
    return { text: h.text, isError: h.isError || /^(exec command )?(rejected|aborted) by user/i.test(raw.trim()) };
}

/** Older Codex shell output: `{"output": "...", "metadata": {"exit_code": 1, "duration_seconds": 0.1}}`. */
function formatOutputObject(o: Json): { text: string; isError: boolean } | null {
    if (typeof o.output !== 'string') return null;
    const code = asNumber(asObject(o.metadata)?.exit_code) ?? asNumber(o.exit_code);
    const h = stripHeader(o.output);
    return { text: h.text + exitSuffix(code), isError: h.isError || (code !== undefined && code !== 0) };
}

function toolSearchOutput(p: Json): string {
    const names: string[] = [];
    const walk = (v: unknown) => {
        if (!Array.isArray(v)) return;
        for (const t of v) {
            const o = asObject(t);
            if (!o) continue;
            if (Array.isArray(o.tools)) walk(o.tools);
            else if (typeof o.name === 'string') names.push(o.name);
        }
    };
    walk(p.tools);
    return names.length ? `Loaded ${names.length} tools: ${names.join(', ')}` : '';
}

// ---------------------------------------------------------------------------------------------------------------

function parseTs(v: unknown): number | undefined {
    if (typeof v !== 'string') return undefined;
    const t = Date.parse(v);
    return Number.isNaN(t) ? undefined : t;
}

/** Item types that older Codex rollouts (2025) wrote as bare lines, before items were wrapped in `response_item`. */
const BARE_ITEM_TYPES = new Set([
    'message',
    'reasoning',
    'function_call',
    'function_call_output',
    'custom_tool_call',
    'custom_tool_call_output',
    'local_shell_call',
    'local_shell_call_output',
    'web_search_call',
]);

function toEntries(events: TraceEvent[]): Entry[] {
    const entries = events.map((e, idx) => {
        const raw = payloadOf(e);
        const p: Json | null =
            raw && typeof raw.type === 'string' && BARE_ITEM_TYPES.has(raw.type)
                ? { type: 'response_item', payload: raw }
                : raw;
        const own = parseTs(p?.timestamp);
        const ts = own ?? parseTs(e.occurred_at) ?? 0;
        const at = own !== undefined ? new Date(own).toISOString() : e.occurred_at;
        return { e, p, at, ts, idx };
    });
    return entries.sort((a, b) => a.ts - b.ts || a.idx - b.idx);
}

export const codexAdapter: TranscriptAdapter = (events) => {
    const entries = toEntries(events);
    const out: TranscriptItem[] = [];

    // Pre-scan: texts present as response items, so the event_msg duplicates can be skipped.
    const humanTexts = new Set<string>();
    const assistantTexts = new Set<string>();
    const reasoningTexts = new Set<string>();
    let hasUsageRecords = false;
    for (const { p } of entries) {
        if (!p) continue;
        if (p.type === 'token_usage_record') hasUsageRecords = true;
        if (p.type !== 'response_item') continue;
        const pl = asObject(p.payload);
        if (!pl) continue;
        if (pl.type === 'message' && pl.role === 'user') humanTexts.add(norm(userTextFromContent(pl.content)));
        if (pl.type === 'message' && pl.role === 'assistant') assistantTexts.add(norm(contentToText(pl.content)));
        if (pl.type === 'reasoning') reasoningTexts.add(norm(reasoningText(pl)));
    }

    const seenIds = new Set<string>();
    const tools = new Map<string, ToolItem>();
    let model: string | undefined;
    let usageTarget: AssistantItem | ToolItem | null = null;
    let lastRateLimit = '';

    const base = (en: Entry, suffix?: string) => ({
        id: suffix ? `${en.e.id}:${suffix}` : String(en.e.id),
        eventId: en.e.id,
        sequence: en.e.sequence,
        at: en.at,
    });

    const pushModelItem = (item: AssistantItem | ToolItem) => {
        if (model) item.model = model;
        out.push(item);
        usageTarget ??= item;
    };

    const pushUser = (en: Entry, text: string) => {
        if (!text) return;
        out.push({ ...base(en), kind: 'user', text });
        humanTexts.add(norm(text));
        usageTarget = null;
    };

    const pushSystem = (en: Entry, label: string, level: SystemItem['level'], text?: string) => {
        out.push({ ...base(en), kind: 'system', label, level, ...(text ? { text } : {}) });
    };

    /** One item per compaction: the summary response (`metadata.compaction_output`) and the completion event merge. */
    const pushCompaction = (en: Entry, summary?: string) => {
        const last = out[out.length - 1];
        if (last?.kind === 'system' && last.label === 'Context compacted') {
            if (summary && !last.text) last.text = summary;
            return;
        }
        pushSystem(en, 'Context compacted', 'info', summary);
        usageTarget = null;
    };

    const attachUsage = (u: TokenUsage | undefined) => {
        if (!u || !usageTarget) return;
        usageTarget.usage = u;
        usageTarget = null;
    };

    const pushTool = (
        en: Entry,
        callId: string | undefined,
        name: string,
        input: unknown,
        summary: string | undefined,
        category: ToolCategory,
    ) => {
        if (callId && tools.has(callId)) return;
        const item: ToolItem = { ...base(en), kind: 'tool', name, category, input };
        if (callId) item.callId = callId;
        if (summary) item.summary = summary;
        if (callId) tools.set(callId, item);
        pushModelItem(item);
    };

    const pairOutput = (en: Entry, callId: string | undefined, text: string, isError: boolean) => {
        const tool = callId ? tools.get(callId) : undefined;
        if (!tool || tool.resultEventId !== undefined) return;
        tool.output = text;
        if (isError) tool.isError = true;
        tool.endedAt = en.at;
        tool.resultEventId = en.e.id;
    };

    for (const en of entries) {
        const { e, p } = en;

        // Truncated / unparseable lines: degrade to the collector's coarse classification.
        if (!p || p._truncated || typeof p.type !== 'string') {
            const text = e.content_preview ?? '';
            if (e.event_type === 'user_message') {
                const t = cleanUserText(text);
                if (t && !humanTexts.has(norm(t))) pushUser(en, t);
            } else if (e.event_type === 'assistant_message' && e.role === 'assistant' && text) {
                pushModelItem({ ...base(en), kind: 'assistant', text });
            } else if (e.event_type === 'tool_use') {
                const name = e.tool_name || 'tool';
                const input = parseMaybeJson(text);
                pushTool(en, undefined, name, input, summarizeArgs(name, input), categorize(name));
            }
            continue;
        }

        const pl = asObject(p.payload) ?? {};
        const pType = asString(pl.type);

        switch (p.type) {
            case 'turn_context':
                model = asString(pl.model) ?? model;
                break;

            case 'compacted':
                pushCompaction(en);
                break;

            case 'token_usage_record':
                model = asString(pl.model) ?? model;
                attachUsage(toUsage(asObject(pl.usage) ?? asObject(pl.turn_token_usage)));
                break;

            case 'response_item': {
                const rid = asString(pl.id);
                if (rid) {
                    if (seenIds.has(rid)) break;
                    seenIds.add(rid);
                }
                const callId = asString(pl.call_id);

                if (asObject(p.metadata)?.compaction_output === true) {
                    // The compaction request's own response: its message is the summary carried into the new context.
                    if (pType === 'message') pushCompaction(en, contentToText(pl.content).trim() || undefined);
                    break;
                }

                switch (pType) {
                    case 'message': {
                        if (pl.role === 'user') {
                            pushUser(en, userTextFromContent(pl.content));
                        } else if (pl.role === 'assistant') {
                            const text = contentToText(pl.content);
                            if (text.trim()) pushModelItem({ ...base(en), kind: 'assistant', text });
                        }
                        // developer/system messages are harness instructions.
                        break;
                    }
                    case 'reasoning': {
                        const text = reasoningText(pl);
                        if (text.trim()) out.push({ ...base(en), kind: 'thinking', text });
                        break;
                    }
                    case 'function_call': {
                        const rawName = asString(pl.name) ?? 'function';
                        const ns = asString(pl.namespace);
                        const name = ns?.startsWith('mcp__') ? `${ns}__${rawName}` : rawName;
                        const input = parseMaybeJson(pl.arguments ?? null);
                        pushTool(en, callId, name, input, summarizeArgs(rawName, input), categorize(rawName, ns));
                        break;
                    }
                    case 'custom_tool_call': {
                        const name = asString(pl.name) ?? 'custom_tool';
                        const input = pl.input ?? null;
                        if (name === 'exec' && typeof input === 'string') {
                            const d = describeExecCell(input);
                            pushTool(en, callId, name, input, d.summary, d.category);
                        } else {
                            pushTool(en, callId, name, input, summarizeArgs(name, input), categorize(name));
                        }
                        break;
                    }
                    case 'local_shell_call': {
                        const action = asObject(pl.action);
                        const cmd = shellCommandString(action?.command);
                        pushTool(en, callId ?? rid, 'shell', action ?? null, firstLine(cmd), 'shell');
                        break;
                    }
                    case 'web_search_call': {
                        const action = asObject(pl.action);
                        const before = out.length;
                        pushTool(en, callId, 'web_search', action ?? null, webSearchSummary(action), 'web');
                        const item = out[before];
                        if (item?.kind === 'tool' && pl.status === 'failed') item.isError = true;
                        break;
                    }
                    case 'tool_search_call': {
                        const input = parseMaybeJson(pl.arguments ?? null);
                        pushTool(en, callId, 'tool_search', input, summarizeToolInput(input), 'search');
                        break;
                    }
                    case 'function_call_output':
                    case 'custom_tool_call_output':
                    case 'local_shell_call_output': {
                        const f = formatOutput(pl.output);
                        pairOutput(en, callId, f.text, f.isError);
                        break;
                    }
                    case 'tool_search_output':
                        pairOutput(en, callId, toolSearchOutput(pl), pl.status === 'failed');
                        break;
                    case 'compaction':
                    case 'compaction_summary':
                        pushCompaction(en);
                        break;
                    default:
                        // agent_message (encrypted inter-agent traffic), additional_tools, … are bookkeeping.
                        break;
                }
                break;
            }

            case 'event_msg': {
                switch (pType) {
                    case 'user_message': {
                        const t = cleanUserText(asString(pl.message) ?? '');
                        if (t && !humanTexts.has(norm(t))) pushUser(en, t);
                        break;
                    }
                    case 'agent_message': {
                        const t = asString(pl.message) ?? '';
                        if (t.trim() && !assistantTexts.has(norm(t))) {
                            assistantTexts.add(norm(t));
                            pushModelItem({ ...base(en), kind: 'assistant', text: t });
                        }
                        break;
                    }
                    case 'agent_reasoning': {
                        const t = asString(pl.text) ?? '';
                        if (t.trim() && !reasoningTexts.has(norm(t))) {
                            reasoningTexts.add(norm(t));
                            out.push({ ...base(en), kind: 'thinking', text: t });
                        }
                        break;
                    }
                    case 'item_completed': {
                        const item = asObject(pl.item);
                        const iType = asString(item?.type);
                        const iid = asString(item?.id);
                        if (!item || (iid && seenIds.has(iid))) break;
                        if (iType === 'UserMessage') {
                            const t = userTextFromContent(item.content);
                            if (t && !humanTexts.has(norm(t))) pushUser(en, t);
                        } else if (iType === 'AgentMessage') {
                            const t = contentToText(item.content);
                            if (t.trim() && !assistantTexts.has(norm(t))) {
                                assistantTexts.add(norm(t));
                                pushModelItem({ ...base(en), kind: 'assistant', text: t });
                            }
                        } else if (iType === 'Reasoning') {
                            const t = reasoningText(item);
                            if (t.trim() && !reasoningTexts.has(norm(t))) {
                                reasoningTexts.add(norm(t));
                                out.push({ ...base(en), kind: 'thinking', text: t });
                            }
                        } else if (iType === 'ContextCompaction') {
                            if (iid) seenIds.add(iid);
                            pushCompaction(en);
                        }
                        // CommandExecution / McpToolCall / WebSearch / SubAgentActivity mirror tool calls already
                        // represented by response items.
                        break;
                    }
                    case 'token_count': {
                        if (!hasUsageRecords) attachUsage(toUsage(asObject(asObject(pl.info)?.last_token_usage)));
                        const rl = asObject(pl.rate_limits);
                        const reached = asString(rl?.rate_limit_reached_type);
                        if (reached && reached !== lastRateLimit) {
                            pushSystem(en, 'Rate limit', 'warning', `Rate limit reached (${reached})`);
                        }
                        lastRateLimit = reached ?? '';
                        break;
                    }
                    case 'turn_aborted': {
                        const reason = asString(pl.reason);
                        pushSystem(
                            en,
                            'Interrupted',
                            'warning',
                            reason === 'interrupted'
                                ? 'Turn interrupted'
                                : reason
                                  ? `Turn aborted: ${reason}`
                                  : undefined,
                        );
                        break;
                    }
                    case 'error':
                        pushSystem(en, 'Error', 'error', asString(pl.message));
                        break;
                    case 'stream_error':
                        pushSystem(en, 'Stream error', 'warning', asString(pl.message));
                        break;
                    case 'warning':
                        pushSystem(en, 'Warning', 'warning', asString(pl.message));
                        break;
                    case 'context_compacted':
                        pushCompaction(en);
                        break;
                    default:
                        // task_started / task_complete / thread_settings_applied / exec_* begin-end … are bookkeeping.
                        break;
                }
                break;
            }

            default:
                // session_meta, world_state, inter_agent_communication_metadata: bookkeeping.
                break;
        }
    }

    return out;
};
