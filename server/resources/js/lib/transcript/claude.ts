import type { TraceEvent } from '@/types';
import { asNumber, asObject, asString, categorizeTool, parseMaybeJson, payloadOf, summarizeToolInput } from './shared';
import type { Json } from './shared';
import type { SystemItem, TokenUsage, ToolCategory, ToolItem, TranscriptAdapter, TranscriptItem } from './types';

/*
 * Claude Code and Claude Cowork transcripts.
 *
 * Claude Code (~/.claude/projects/*.jsonl) writes one line per content block: assistant lines of one API
 * response share `message.id` / `requestId`, tool results come back as `type: user` lines whose
 * `message.content[]` holds `tool_result` blocks (plus a structured `toolUseResult`), and many bookkeeping
 * line types (attachment, api-request*, ai-title, last-prompt, file-history-snapshot, ...) are interleaved.
 *
 * Cowork logs come in two shapes, which can be told apart line by line, so one builder handles both:
 *  - Claude-Code-like lines (same as above).
 *  - Agent-SDK stream lines (`_audit_timestamp`, `parent_tool_use_id`, `tool_use_result`, plus `system`
 *    init / permission_request / permission_response, `tool_use_summary`, `rate_limit_event`, `result`).
 */

interface Ctx {
    items: TranscriptItem[];
    /** Sort key per item (parallel to `items`). */
    keys: number[];
    lastKey: number;
    toolsById: Map<string, ToolItem>;
    openTools: ToolItem[];
    /** message.id -> first item of that response that can carry usage, plus the merged usage so far. */
    usageByMessage: Map<string, { item?: { usage?: TokenUsage }; usage: TokenUsage }>;
    seenLines: Set<string>;
    lastCompaction?: SystemItem;
}

/** Bookkeeping line types that never carry conversation content. */
const DROPPED_TYPES = new Set([
    'agent-name',
    'ai-title',
    'api-request',
    'api-request-blob',
    'api-request-route',
    'api-request-shape',
    'atis-latch',
    'cost-state',
    'custom-title',
    'data-flow-records',
    'derived-from',
    'file-history-snapshot',
    'last-prompt',
    'mode',
    'permission-mode',
    'queue-operation',
    'session-owner',
    'summary',
    'tool_use_summary',
    'tools-used',
]);

const INTERRUPT_RE = /^\[Request interrupted by user( for tool use)?\]$/;

/**
 * Lines of one sub-agent run: Claude Code sidechain lines grouped by `agentId`, or Agent-SDK stream lines
 * grouped by `parent_tool_use_id` (the id of the call that launched the sub-agent).
 */
interface SubAgent {
    kind: 'agent' | 'parent';
    id: string;
    ctx: Ctx;
    items: TranscriptItem[];
    keys: number[];
    /** The sub-agent whose tool call launched this one; null for the main conversation. */
    parent?: SubAgent | null;
}

function newCtx(): Ctx {
    return {
        items: [],
        keys: [],
        lastKey: 0,
        toolsById: new Map(),
        openTools: [],
        usageByMessage: new Map(),
        seenLines: new Set(),
    };
}

function sidechainOf(p: Json | null): { kind: SubAgent['kind']; id: string } | undefined {
    if (!p) return undefined;
    if (p.isSidechain === true) return { kind: 'agent', id: asString(p.agentId) || 'sidechain' };
    const parent = asString(p.parent_tool_use_id);
    return parent ? { kind: 'parent', id: parent } : undefined;
}

function buildClaudeTranscript(events: TraceEvent[]): TranscriptItem[] {
    const main = newCtx();
    // Sub-agent lines come from their own files and interleave with the main conversation, so each run
    // gets its own context (dedup, usage, tool pairing, timestamp inheritance).
    const subAgents = new Map<string, SubAgent>();

    for (const e of events) {
        const p = payloadOf(e);
        const side = sidechainOf(p);
        let ctx = main;
        if (side) {
            const key = `${side.kind}:${side.id}`;
            let sub = subAgents.get(key);
            if (!sub) {
                sub = { ...side, ctx: newCtx(), items: [], keys: [] };
                subAgents.set(key, sub);
            }
            ctx = sub.ctx;
        }
        try {
            handleEvent(ctx, e, p);
        } catch {
            // Never let one odd line break the transcript.
        }
    }

    const root = sortedItems(main);
    if (subAgents.size === 0) return root.items;

    const subs: SubAgent[] = [];
    for (const s of subAgents.values()) {
        ({ items: s.items, keys: s.keys } = sortedItems(s.ctx));
        if (s.items.length > 0) subs.push(s);
    }
    nestSubAgents(root, subs);
    return root.items;
}

/** Stable sort by timestamp; lines without their own timestamp inherited the previous key. */
function sortedItems(ctx: Ctx): { items: TranscriptItem[]; keys: number[] } {
    const order = ctx.items.map((_, i) => i).sort((a, b) => ctx.keys[a] - ctx.keys[b] || a - b);
    return { items: order.map((i) => ctx.items[i]), keys: order.map((i) => ctx.keys[i]) };
}

/**
 * Attaches each sub-agent's items as `children` of the call that launched it (found in the main
 * conversation or in another sub-agent), and inserts a synthetic Agent item for runs without one.
 */
function nestSubAgents(root: { items: TranscriptItem[]; keys: number[] }, subs: SubAgent[]): void {
    type Owned = { tool: ToolItem; owner: SubAgent | null };
    const byAgentId = new Map<string, Owned>();
    const byCallId = new Map<string, Owned>();
    const index = (items: TranscriptItem[], owner: SubAgent | null) => {
        for (const item of items) {
            if (item.kind !== 'tool') continue;
            if (item.agentId && !byAgentId.has(item.agentId)) byAgentId.set(item.agentId, { tool: item, owner });
            if (item.callId && !byCallId.has(item.callId)) byCallId.set(item.callId, { tool: item, owner });
        }
    };
    index(root.items, null);
    for (const s of subs) index(s.items, s);

    const orphans: SubAgent[] = [];
    for (const s of subs) {
        const found = (s.kind === 'agent' ? byAgentId : byCallId).get(s.id);
        if (!found || found.tool.children || createsCycle(s, found.owner)) {
            orphans.push(s);
            continue;
        }
        s.parent = found.owner;
        found.tool.children = s.items;
    }
    if (orphans.length === 0) return;

    const items = [...root.items];
    const keys = [...root.keys];
    for (const s of orphans) {
        s.parent = null;
        items.push(syntheticAgent(s));
        keys.push(s.keys[0]);
    }
    // Synthetic items were appended last, so on equal keys they follow the main conversation's items.
    const order = items.map((_, i) => i).sort((a, b) => keys[a] - keys[b] || a - b);
    root.items = order.map((i) => items[i]);
    root.keys = order.map((i) => keys[i]);
}

/** Nesting `s` under a call made by `owner` would make `s` its own ancestor. */
function createsCycle(s: SubAgent, owner: SubAgent | null): boolean {
    for (let o: SubAgent | null | undefined = owner; o; o = o.parent) if (o === s) return true;
    return false;
}

function syntheticAgent(s: SubAgent): ToolItem {
    const first = s.items[0];
    const prompt = s.items.find((i) => i.kind === 'user');
    let endedAt = first.at;
    for (const item of s.items) {
        const end = (item.kind === 'tool' && item.endedAt) || item.at;
        if (Date.parse(end) > Date.parse(endedAt)) endedAt = end;
    }
    return {
        id: `agent:${s.id}`,
        eventId: first.eventId,
        sequence: first.sequence,
        at: first.at,
        kind: 'tool',
        name: 'Agent',
        category: 'task',
        input: undefined,
        output: undefined,
        summary: (prompt?.kind === 'user' ? firstLine(prompt.text) : undefined) ?? `Sub-agent ${s.id}`,
        endedAt,
        agentId: s.id,
        children: s.items,
    };
}

function handleEvent(ctx: Ctx, e: TraceEvent, p: Json | null): void {
    const ts = asString(p?.timestamp) ?? asString(p?._audit_timestamp) ?? asString(p?.created_at);
    const at = ts ?? e.occurred_at;
    const degraded = !p || isTruncated(p);
    const parsed = ts ? Date.parse(ts) : NaN;
    const occurred = Date.parse(e.occurred_at);
    // Intact lines without a timestamp of their own were stamped at ingest time, so they inherit the
    // previous line's position; degraded lines keep occurred_at, which the collector took from the line.
    let key = Number.isFinite(parsed) ? parsed : ctx.lastKey;
    if (!ts && (degraded || !ctx.lastKey)) key = Number.isFinite(occurred) ? occurred : ctx.lastKey;
    ctx.lastKey = key;

    const base = { eventId: e.id, sequence: e.sequence, at };
    const push = (item: TranscriptItem) => {
        ctx.items.push(item);
        ctx.keys.push(key);
    };

    if (degraded) {
        handleDegraded(ctx, e, base, push);
        return;
    }

    const type = asString(p.type) ?? '';
    if (DROPPED_TYPES.has(type)) return;

    if (type === 'user' || type === 'assistant') {
        const uuid = asString(p.uuid);
        if (uuid) {
            const dedupKey = `${type}:${uuid}`;
            if (ctx.seenLines.has(dedupKey)) return;
            ctx.seenLines.add(dedupKey);
        }
    }

    switch (type) {
        case 'user':
            handleUser(ctx, e, p, base, push);
            return;
        case 'assistant':
            handleAssistant(ctx, e, p, base, push);
            return;
        case 'attachment':
            handleAttachment(e, p, base, push);
            return;
        case 'system':
            handleSystem(ctx, e, p, base, push);
            return;
        case 'result':
            handleResult(ctx, e, p, base, push);
            return;
        case 'rate_limit_event':
            handleRateLimit(e, p, base, push);
            return;
        default:
            return;
    }
}

type Base = { eventId: number; sequence: number; at: string };
type Push = (item: TranscriptItem) => void;

function isTruncated(p: Json): boolean {
    if (p._truncated || p.truncated_fields) return true;
    // A preview stub without the actual line content.
    return 'preview' in p && !('type' in p);
}

/** Payload missing or truncated: fall back to the event's coarse columns. */
function handleDegraded(ctx: Ctx, e: TraceEvent, base: Base, push: Push): void {
    const text = (e.content_preview ?? '').trim();
    const model = e.model ?? undefined;
    switch (e.event_type) {
        case 'user_message': {
            const cleaned = cleanUserText(text);
            if (cleaned) push({ ...base, id: String(e.id), kind: 'user', text: cleaned });
            return;
        }
        case 'assistant_message':
            if (text) push({ ...base, id: String(e.id), kind: 'assistant', text, model });
            return;
        case 'thinking':
            if (text) push({ ...base, id: String(e.id), kind: 'thinking', text });
            return;
        case 'tool_use': {
            const name = e.tool_name || 'tool';
            const item: ToolItem = {
                ...base,
                id: String(e.id),
                kind: 'tool',
                name,
                category: toolCategory(name),
                input: null,
                model,
            };
            ctx.openTools.push(item);
            push(item);
            return;
        }
        case 'tool_result': {
            const tool = ctx.openTools.shift();
            if (tool) {
                tool.output = text;
                tool.endedAt = base.at;
                tool.resultEventId = e.id;
            }
            return;
        }
        default:
            return;
    }
}

// ---------------------------------------------------------------- user lines

function handleUser(ctx: Ctx, e: TraceEvent, p: Json, base: Base, push: Push): void {
    const msg = asObject(p.message);
    const content = msg?.content;

    if (p.isCompactSummary === true) {
        const summary = typeof content === 'string' ? content : textBlocks(content);
        if (ctx.lastCompaction && summary)
            ctx.lastCompaction.text = joinNonEmpty([ctx.lastCompaction.text, summary.trim()], '\n\n');
        else if (summary)
            push({
                ...base,
                id: String(e.id),
                kind: 'system',
                label: 'Context compacted',
                text: summary.trim(),
                level: 'info',
            });
        return;
    }
    // Harness-injected lines (skill bodies, caveats, reminders).
    if (p.isMeta === true || p.isSynthetic === true || p.isVisibleInTranscriptOnly === true) return;

    if (typeof content === 'string') {
        emitUserText(e, content, base, push, String(e.id));
        return;
    }
    if (!Array.isArray(content)) return;

    const toolResult = asObject(p.toolUseResult) ?? asObject(p.tool_use_result) ?? p.toolUseResult ?? p.tool_use_result;
    const texts: string[] = [];
    let images = 0;
    content.forEach((raw) => {
        const b = asObject(raw);
        if (!b) return;
        switch (b.type) {
            case 'tool_result':
                pairToolResult(ctx, e, b, toolResult, base.at);
                return;
            case 'text': {
                const t = asString(b.text);
                if (t) texts.push(t);
                return;
            }
            case 'image':
                images++;
                return;
            default:
                return;
        }
    });

    let text = texts.join('\n');
    if (images > 0) {
        const marker = images === 1 ? '[image]' : `[${images} images]`;
        // Only show image markers for real prompts, not for images riding along with tool results.
        if (!content.some((b) => asObject(b)?.type === 'tool_result')) text = joinNonEmpty([text, marker], '\n');
    }
    if (text) emitUserText(e, text, base, push, `${e.id}:text`);
}

/** Turns one user text into user / system items, cleaning harness wrappers. */
function emitUserText(e: TraceEvent, raw: string, base: Base, push: Push, id: string): void {
    const text = raw.trim();
    if (!text) return;

    if (INTERRUPT_RE.test(text)) {
        push({
            ...base,
            id,
            kind: 'system',
            label: 'Interrupted',
            text: 'Request interrupted by user',
            level: 'warning',
        });
        return;
    }

    // Local slash command invocation: <command-name>/x</command-name><command-args>..</command-args>
    const cmdName = tagContent(text, 'command-name');
    if (cmdName !== undefined) {
        const args = (tagContent(text, 'command-args') ?? '').trim();
        const name = cmdName.trim().startsWith('/') ? cmdName.trim() : `/${cmdName.trim()}`;
        push({ ...base, id, kind: 'user', text: args ? `${name} ${args}` : name });
        return;
    }

    const stdout = tagContent(text, 'local-command-stdout');
    const stderr = tagContent(text, 'local-command-stderr');
    if (stdout !== undefined || stderr !== undefined) {
        const out = joinNonEmpty([stdout?.trim(), stderr?.trim()], '\n');
        if (out)
            push({
                ...base,
                id,
                kind: 'system',
                label: 'Command output',
                text: stripAnsi(out),
                level: stderr?.trim() ? 'warning' : 'info',
            });
        return;
    }

    // `!` shell mode.
    const bashInput = tagContent(text, 'bash-input');
    if (bashInput !== undefined) {
        push({ ...base, id, kind: 'user', text: `! ${bashInput.trim()}` });
        return;
    }
    const bashOut = tagContent(text, 'bash-stdout');
    const bashErr = tagContent(text, 'bash-stderr');
    if (bashOut !== undefined || bashErr !== undefined) {
        const out = joinNonEmpty([bashOut?.trim(), bashErr?.trim()], '\n');
        if (out)
            push({
                ...base,
                id,
                kind: 'system',
                label: 'Shell output',
                text: stripAnsi(out),
                level: bashErr?.trim() ? 'warning' : 'info',
            });
        return;
    }

    const notification = tagContent(text, 'task-notification');
    if (notification !== undefined) {
        const summary = tagContent(notification, 'summary') ?? tagContent(notification, 'status') ?? '';
        push({
            ...base,
            id,
            kind: 'system',
            label: 'Background task',
            text: summary.trim() || undefined,
            level: 'info',
        });
        return;
    }

    const cleaned = cleanUserText(text);
    if (!cleaned) return;
    if (INTERRUPT_RE.test(cleaned)) {
        push({
            ...base,
            id,
            kind: 'system',
            label: 'Interrupted',
            text: 'Request interrupted by user',
            level: 'warning',
        });
        return;
    }
    push({ ...base, id, kind: 'user', text: cleaned });
}

/** Removes harness injections around the human text, keeping the text itself intact. */
export function cleanUserText(raw: string): string {
    let t = raw;
    // Harness context blocks that are not part of what the human typed.
    for (const tag of [
        'system-reminder',
        'system_instruction',
        'system-instruction',
        'local-command-caveat',
        'ide_opened_file',
        'ide_selection',
        'ide_diagnostics',
        'user-prompt-submit-hook',
    ]) {
        t = t.replace(new RegExp(`<${tag}(?:\\s[^>]*)?>[\\s\\S]*?</${tag}>`, 'g'), '');
    }
    // Wrappers around human-provided text: keep the inner text.
    t = t.replace(/<\/?pasted_content(?:\s[^>]*)?>/g, '');
    t = t.replace(
        /^\s*Caveat: The messages below were generated by the user while running local commands\.[^\n]*\n?/,
        '',
    );
    return t.replace(/\n{3,}/g, '\n\n').trim();
}

// ---------------------------------------------------------------- tool results

function pairToolResult(ctx: Ctx, e: TraceEvent, block: Json, structured: unknown, at: string): void {
    const callId = asString(block.tool_use_id);
    let tool = callId ? ctx.toolsById.get(callId) : undefined;
    if (!tool && !callId) tool = ctx.openTools.find((t) => t.output === undefined);
    if (!tool || tool.resultEventId !== undefined) return;

    let output = toolResultText(block.content);
    if (!output) output = structuredResultText(structured);
    if (!output && e.content_preview) output = e.content_preview;

    tool.output = output;
    tool.isError = block.is_error === true ? true : undefined;
    tool.endedAt = at;
    tool.resultEventId = e.id;
    // Task/Agent calls record the sub-agent they launched (sync or async_launched alike).
    const agentId = asString(asObject(structured)?.agentId);
    if (agentId) tool.agentId = agentId;
    ctx.openTools = ctx.openTools.filter((t) => t !== tool);
}

/** Flattens tool_result content into the text the model saw, minus harness reminders. */
export function toolResultText(content: unknown): string {
    let text: string;
    if (typeof content === 'string') text = content;
    else if (Array.isArray(content)) {
        text = content
            .map((raw) => {
                const b = asObject(raw);
                if (!b) return typeof raw === 'string' ? raw : '';
                switch (b.type) {
                    case 'text':
                        return asString(b.text) ?? '';
                    case 'image':
                        return '[image]';
                    case 'document':
                        return '[document]';
                    case 'tool_reference':
                        return asString(b.tool_name) ? `Loaded tool: ${asString(b.tool_name)}` : '';
                    default:
                        return asString(b.text) ?? (typeof b.content === 'string' ? b.content : '');
                }
            })
            .filter(Boolean)
            .join('\n');
    } else return '';

    text = text.replace(/<system-reminder>[\s\S]*?<\/system-reminder>/g, '');
    const err = tagContent(text.trim(), 'tool_use_error');
    if (err !== undefined && text.trim().startsWith('<tool_use_error>')) text = err;
    // Keep leading indentation (e.g. Read's line-number gutter); drop only blank edges.
    return text
        .replace(/\n{3,}/g, '\n\n')
        .replace(/^(?:[ \t]*\n)+/, '')
        .trimEnd();
}

function structuredResultText(r: unknown): string {
    if (typeof r === 'string') return r;
    const o = asObject(r);
    if (!o) return Array.isArray(r) ? toolResultText(r) : '';
    const stdout = asString(o.stdout);
    const stderr = asString(o.stderr);
    if (stdout !== undefined || stderr !== undefined) return joinNonEmpty([stdout?.trim(), stderr?.trim()], '\n');
    if (Array.isArray(o.content)) return toolResultText(o.content);
    return asString(o.content) ?? asString(o.result) ?? '';
}

// ---------------------------------------------------------------- assistant lines

function handleAssistant(ctx: Ctx, e: TraceEvent, p: Json, base: Base, push: Push): void {
    const msg = asObject(p.message);
    if (!msg) return;
    const model = asString(msg.model) ?? e.model ?? undefined;
    const content = msg.content;

    // Synthetic assistant lines: API errors surfaced by the client, or filler like "No response requested."
    if (model === '<synthetic>' || p.isApiErrorMessage === true) {
        const text = typeof content === 'string' ? content : textBlocks(content);
        if (p.isApiErrorMessage === true || /^API Error/i.test(text.trim())) {
            push({
                ...base,
                id: String(e.id),
                kind: 'system',
                label: 'API error',
                text: text.trim() || asString(p.error),
                level: 'error',
            });
        }
        return;
    }

    const messageId = asString(msg.id) ?? asString(p.requestId);
    const usage = usageOf(msg.usage);
    let entry = messageId ? ctx.usageByMessage.get(messageId) : undefined;
    if (messageId && !entry) {
        entry = { usage: {} };
        ctx.usageByMessage.set(messageId, entry);
    }
    if (entry && usage) {
        entry.usage = maxUsage(entry.usage, usage);
        if (entry.item) entry.item.usage = entry.usage;
    }
    const claimUsage = (item: { usage?: TokenUsage }) => {
        if (entry) {
            if (!entry.item) {
                entry.item = item;
                if (hasUsage(entry.usage)) item.usage = entry.usage;
            }
        } else if (usage) item.usage = usage;
    };

    const blocks: unknown[] =
        typeof content === 'string' ? [{ type: 'text', text: content }] : Array.isArray(content) ? content : [];
    blocks.forEach((raw, i) => {
        const b = asObject(raw);
        if (!b) return;
        const id = blocks.length > 1 ? `${e.id}:${i}` : String(e.id);
        switch (b.type) {
            case 'text': {
                const text = (asString(b.text) ?? '').trim();
                if (!text) return;
                const item: TranscriptItem = { ...base, id, kind: 'assistant', text, model };
                claimUsage(item);
                push(item);
                return;
            }
            case 'thinking': {
                const text = (asString(b.thinking) ?? '').trim();
                if (text) push({ ...base, id, kind: 'thinking', text });
                return;
            }
            case 'tool_use':
            case 'server_tool_use': {
                const callId = asString(b.id);
                if (callId && ctx.toolsById.has(callId)) return;
                const name = asString(b.name) || e.tool_name || 'tool';
                const input = normalizeInput(b.input);
                const item: ToolItem = {
                    ...base,
                    id,
                    kind: 'tool',
                    callId,
                    name,
                    category: toolCategory(name),
                    input,
                    summary: summarizeClaudeTool(name, input),
                    model,
                };
                claimUsage(item);
                if (callId) ctx.toolsById.set(callId, item);
                ctx.openTools.push(item);
                push(item);
                return;
            }
            case 'web_search_tool_result':
            case 'web_fetch_tool_result': {
                // Server-side tool results arrive inline in the assistant message.
                const callId = asString(b.tool_use_id);
                const tool = callId ? ctx.toolsById.get(callId) : undefined;
                if (tool && tool.resultEventId === undefined) {
                    tool.output = serverToolResultText(b.content);
                    tool.endedAt = base.at;
                    tool.resultEventId = e.id;
                    ctx.openTools = ctx.openTools.filter((t) => t !== tool);
                }
                return;
            }
            default:
                return;
        }
    });
}

function serverToolResultText(content: unknown): string {
    if (!Array.isArray(content)) {
        const o = asObject(content);
        return o ? (asString(o.error_code) ? `Error: ${asString(o.error_code)}` : '') : '';
    }
    return content
        .map((raw) => {
            const r = asObject(raw);
            if (!r) return '';
            return joinNonEmpty([asString(r.title), asString(r.url)], ' — ');
        })
        .filter(Boolean)
        .join('\n');
}

function usageOf(u: unknown): TokenUsage | undefined {
    const o = asObject(u);
    if (!o) return undefined;
    const usage: TokenUsage = {
        input: asNumber(o.input_tokens),
        output: asNumber(o.output_tokens),
        cacheRead: asNumber(o.cache_read_input_tokens),
        cacheWrite: asNumber(o.cache_creation_input_tokens),
    };
    return hasUsage(usage) ? usage : undefined;
}

function hasUsage(u: TokenUsage): boolean {
    return u.input !== undefined || u.output !== undefined || u.cacheRead !== undefined || u.cacheWrite !== undefined;
}

/** Streamed lines of one message can carry growing partial counts; keep the largest of each. */
function maxUsage(a: TokenUsage, b: TokenUsage): TokenUsage {
    const m = (x?: number, y?: number) => (x === undefined ? y : y === undefined ? x : Math.max(x, y));
    return {
        input: m(a.input, b.input),
        output: m(a.output, b.output),
        cacheRead: m(a.cacheRead, b.cacheRead),
        cacheWrite: m(a.cacheWrite, b.cacheWrite),
    };
}

// ---------------------------------------------------------------- tool naming

const CATEGORY_OVERRIDES: Record<string, ToolCategory> = {
    Agent: 'task',
    Task: 'task',
    TodoWrite: 'task',
    TaskCreate: 'task',
    TaskUpdate: 'task',
    ExitPlanMode: 'task',
    Bash: 'shell',
    BashOutput: 'shell',
    KillShell: 'shell',
    KillBash: 'shell',
    Read: 'read',
    NotebookRead: 'read',
    Write: 'write',
    Edit: 'write',
    MultiEdit: 'write',
    NotebookEdit: 'write',
    Grep: 'search',
    Glob: 'search',
    LS: 'search',
    WebSearch: 'web',
    WebFetch: 'web',
    ToolSearch: 'other',
    Skill: 'other',
    AskUserQuestion: 'other',
};

function toolCategory(name: string): ToolCategory {
    return CATEGORY_OVERRIDES[name] ?? categorizeTool(name);
}

/** Content-like arguments that must stay raw strings even when they look like JSON. */
const RAW_STRING_ARGS = new Set([
    'content',
    'new_string',
    'old_string',
    'file_text',
    'text',
    'command',
    'prompt',
    'new_source',
]);

function normalizeInput(input: unknown): unknown {
    const parsed = parseMaybeJson(input);
    const o = asObject(parsed);
    if (!o) return parsed ?? null;
    const out: Json = {};
    for (const [k, v] of Object.entries(o)) out[k] = RAW_STRING_ARGS.has(k) ? v : parseMaybeJson(v);
    return out;
}

function firstLine(s: string | undefined, max = 200): string | undefined {
    if (!s) return undefined;
    const line = s.trim().split('\n')[0].trim();
    return line ? line.slice(0, max) : undefined;
}

export function summarizeClaudeTool(name: string, input: unknown): string | undefined {
    const o = asObject(input);
    if (!o) return summarizeToolInput(input);
    const s = (k: string) => asString(o[k]);
    switch (name) {
        case 'Bash':
            return firstLine(s('command')) ?? firstLine(s('description'));
        case 'Read':
        case 'Write':
        case 'Edit':
        case 'MultiEdit':
            return s('file_path');
        case 'NotebookEdit':
        case 'NotebookRead':
            return s('notebook_path') ?? s('file_path');
        case 'Grep': {
            const pattern = s('pattern');
            const where = s('path') ?? s('glob');
            return pattern ? (where ? `${pattern} in ${where}` : pattern) : undefined;
        }
        case 'Glob':
            return s('pattern');
        case 'WebSearch':
        case 'ToolSearch':
            return s('query');
        case 'WebFetch':
            return s('url');
        case 'Agent':
        case 'Task': {
            const desc = firstLine(s('description')) ?? firstLine(s('prompt'));
            const agent = s('subagent_type');
            return desc && agent ? `${agent}: ${desc}` : (desc ?? agent);
        }
        case 'Skill':
            return s('skill') ?? s('command');
        case 'TodoWrite': {
            const todos = Array.isArray(o.todos) ? o.todos.map(asObject).filter((t): t is Json => !!t) : [];
            const active = todos.find((t) => t.status === 'in_progress');
            const label = asString(active?.activeForm) ?? asString(active?.content);
            return todos.length ? `${todos.length} todos${label ? ` · ${label}` : ''}` : undefined;
        }
        case 'AskUserQuestion': {
            const qs = Array.isArray(o.questions) ? o.questions : [];
            return firstLine(asString(asObject(qs[0])?.question)) ?? firstLine(s('question'));
        }
        case 'BashOutput':
        case 'KillShell':
        case 'KillBash':
            return s('bash_id') ?? s('shell_id');
        default: {
            const generic = summarizeToolInput(o);
            if (generic) return generic;
            for (const v of Object.values(o)) {
                if (typeof v === 'string' && v.trim()) return firstLine(v);
                if (Array.isArray(v) && v.length && v.every((x) => typeof x === 'string'))
                    return firstLine(v.join(' '));
            }
            return undefined;
        }
    }
}

// ---------------------------------------------------------------- attachments, system, result

function handleAttachment(e: TraceEvent, p: Json, base: Base, push: Push): void {
    const a = asObject(p.attachment);
    if (!a) return;
    const id = String(e.id);
    const type = asString(a.type) ?? '';

    if (type === 'queued_command') {
        // A message the human sent while the agent was working (absorbed mid-turn).
        if (a.isMeta === true) return;
        const origin = asString(asObject(a.origin)?.kind);
        if (origin && origin !== 'human') return;
        const mode = asString(a.commandMode) ?? 'prompt';
        if (mode !== 'prompt' && mode !== 'bash') return;
        const prompt = typeof a.prompt === 'string' ? a.prompt : textBlocks(a.prompt);
        const text = cleanUserText(prompt);
        if (text)
            push({
                ...base,
                at: asString(a.timestamp) ?? base.at,
                id,
                kind: 'user',
                text: mode === 'bash' ? `! ${text}` : text,
            });
        return;
    }

    if (
        type.startsWith('hook_') &&
        type !== 'hook_success' &&
        type !== 'hook_additional_context' &&
        type !== 'hook_system_message'
    ) {
        const hook = asString(a.hookName) ?? asString(a.hookEvent);
        const blocking = asObject(a.blockingError);
        const detail =
            asString(blocking?.blockingError) ??
            asString(a.stderr)?.trim() ??
            asString(a.content) ??
            asString(a.message) ??
            asString(a.stdout)?.trim();
        const exit = asNumber(a.exitCode);
        const text = joinNonEmpty(
            [hook, detail || undefined, exit !== undefined && exit !== 0 ? `exit code ${exit}` : undefined],
            ' · ',
        );
        const level = type === 'hook_blocking_error' || type === 'hook_error_during_execution' ? 'error' : 'warning';
        const label =
            type === 'hook_stopped_continuation'
                ? 'Hook stopped the turn'
                : type === 'hook_cancelled'
                  ? 'Hook cancelled'
                  : 'Hook failed';
        push({ ...base, id, kind: 'system', label, text: text || undefined, level });
        return;
    }

    if (type === 'hook_system_message') {
        const text = asString(a.content) ?? asString(a.message);
        if (text?.trim()) push({ ...base, id, kind: 'system', label: 'Hook', text: text.trim(), level: 'info' });
    }
}

function handleSystem(ctx: Ctx, e: TraceEvent, p: Json, base: Base, push: Push): void {
    const id = String(e.id);
    const subtype = asString(p.subtype) ?? '';
    const levelOf = (v: unknown, dflt: SystemItem['level'] = 'info'): SystemItem['level'] =>
        v === 'error' ? 'error' : v === 'warning' ? 'warning' : dflt;

    switch (subtype) {
        case 'compact_boundary':
        case 'microcompact_boundary': {
            const meta = asObject(p.compactMetadata) ?? asObject(p.microcompactMetadata);
            const trigger = asString(meta?.trigger);
            const pre = asNumber(meta?.preTokens);
            const text = joinNonEmpty(
                [
                    trigger ? `${trigger} compaction` : undefined,
                    pre !== undefined ? `${pre.toLocaleString('en-US')} tokens before` : undefined,
                ],
                ' · ',
            );
            const item: SystemItem = {
                ...base,
                id,
                kind: 'system',
                label: 'Context compacted',
                text: text || undefined,
                level: 'info',
            };
            ctx.lastCompaction = item;
            push(item);
            return;
        }
        case 'api_error': {
            const err = asObject(p.error);
            const message =
                asString(asObject(asObject(err?.error)?.error)?.message) ??
                asString(asObject(err?.error)?.message) ??
                asString(err?.message) ??
                asString(p.content) ??
                (typeof p.error === 'string' ? p.error : undefined);
            const status = asNumber(err?.status);
            const attempt = asNumber(p.retryAttempt);
            const max = asNumber(p.maxRetries);
            const text = joinNonEmpty(
                [
                    status !== undefined ? `HTTP ${status}` : undefined,
                    message,
                    attempt !== undefined ? `retry ${attempt}${max !== undefined ? `/${max}` : ''}` : undefined,
                ],
                ' · ',
            );
            push({
                ...base,
                id,
                kind: 'system',
                label: 'API error',
                text: text || undefined,
                level: levelOf(p.level, 'warning'),
            });
            return;
        }
        case 'stop_hook_summary': {
            const errors = Array.isArray(p.hookErrors)
                ? p.hookErrors.map((x) => (typeof x === 'string' ? x : JSON.stringify(x)))
                : [];
            if (errors.length)
                push({ ...base, id, kind: 'system', label: 'Hook failed', text: errors.join('\n'), level: 'warning' });
            if (p.preventedContinuation === true) {
                const reason = asString(p.stopReason);
                push({
                    ...base,
                    id: `${id}:stop`,
                    kind: 'system',
                    label: 'Hook stopped the turn',
                    text: reason || undefined,
                    level: 'warning',
                });
            }
            return;
        }
        case 'local_command': {
            const content = asString(p.content) ?? '';
            emitUserText(e, content, base, push, id);
            return;
        }
        case 'permission_response': {
            // Cowork SDK stream: only denials are interesting.
            if (p.granted === false || p.decision === 'deny' || p.decision === 'denied') {
                const tool = asString(p.tool_name);
                push({ ...base, id, kind: 'system', label: 'Permission denied', text: tool, level: 'warning' });
            }
            return;
        }
        case 'init':
        case 'permission_request':
        case 'turn_duration':
        case 'away_summary':
            return;
        default: {
            const content = asString(p.content)?.trim();
            const level = asString(p.level);
            if (content && (level === 'warning' || level === 'error')) {
                push({
                    ...base,
                    id,
                    kind: 'system',
                    label: level === 'error' ? 'Error' : 'Warning',
                    text: stripAnsi(content),
                    level,
                });
            }
            return;
        }
    }
}

function handleResult(ctx: Ctx, e: TraceEvent, p: Json, base: Base, push: Push): void {
    const subtype = asString(p.subtype) ?? '';
    const isError = p.is_error === true || (subtype !== '' && subtype !== 'success');
    const turns = asNumber(p.num_turns);
    const ms = asNumber(p.duration_ms);
    const cost = asNumber(p.total_cost_usd);
    const denials = Array.isArray(p.permission_denials) ? p.permission_denials : [];

    for (const d of denials) {
        const tool = ctx.toolsById.get(asString(asObject(d)?.tool_use_id) ?? '');
        if (tool) tool.isError = true;
    }

    const parts = [
        isError ? subtype.replace(/_/g, ' ') || 'error' : undefined,
        turns !== undefined ? `${turns} turn${turns === 1 ? '' : 's'}` : undefined,
        ms !== undefined ? formatDuration(ms) : undefined,
        cost !== undefined ? `$${cost.toFixed(2)}` : undefined,
        denials.length ? `${denials.length} permission denial${denials.length === 1 ? '' : 's'}` : undefined,
    ];
    let text = joinNonEmpty(parts, ' · ');
    if (isError) {
        const detail =
            asString(p.result) ??
            (Array.isArray(p.errors) ? p.errors.filter((x) => typeof x === 'string').join('\n') : undefined);
        if (detail?.trim()) text = joinNonEmpty([text, detail.trim()], '\n');
    }
    push({
        ...base,
        id: String(e.id),
        kind: 'system',
        label: isError ? 'Error' : 'Turn complete',
        text: text || undefined,
        level: isError ? 'error' : denials.length ? 'warning' : 'info',
    });
}

function handleRateLimit(e: TraceEvent, p: Json, base: Base, push: Push): void {
    const info = asObject(p.rate_limit_info);
    const status = asString(info?.status);
    if (!info || !status || status === 'allowed') return;
    const resets = asNumber(info.resetsAt);
    const kind = asString(info.rateLimitType)?.replace(/_/g, ' ');
    const text = joinNonEmpty(
        [
            status.replace(/_/g, ' '),
            kind,
            resets !== undefined ? `resets ${new Date(resets * 1000).toISOString()}` : undefined,
        ],
        ' · ',
    );
    push({
        ...base,
        id: String(e.id),
        kind: 'system',
        label: 'Rate limit',
        text,
        level: status === 'rejected' ? 'error' : 'warning',
    });
}

// ---------------------------------------------------------------- small utils

function textBlocks(content: unknown): string {
    if (typeof content === 'string') return content;
    if (!Array.isArray(content)) return '';
    return content
        .map((b) => (asObject(b)?.type === 'text' ? (asString(asObject(b)?.text) ?? '') : ''))
        .filter(Boolean)
        .join('\n');
}

function tagContent(text: string, tag: string): string | undefined {
    const m = new RegExp(`<${tag}(?:\\s[^>]*)?>([\\s\\S]*?)</${tag}>`).exec(text);
    return m ? m[1] : undefined;
}

function joinNonEmpty(parts: (string | undefined)[], sep: string): string {
    return parts.filter((x): x is string => !!x && x.trim() !== '').join(sep);
}

function stripAnsi(s: string): string {
    // eslint-disable-next-line no-control-regex
    return s.replace(/\u001b\[[0-9;]*[A-Za-z]/g, '');
}

function formatDuration(ms: number): string {
    if (ms < 1000) return `${Math.round(ms)}ms`;
    const s = ms / 1000;
    if (s < 60) return `${s.toFixed(1)}s`;
    const m = Math.floor(s / 60);
    return `${m}m ${Math.round(s % 60)}s`;
}

export const claudeCodeAdapter: TranscriptAdapter = (events) => buildClaudeTranscript(events);
export const claudeCoworkAdapter: TranscriptAdapter = (events) => buildClaudeTranscript(events);
