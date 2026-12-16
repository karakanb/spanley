import type { TraceEvent } from '@/types';
import { asNumber, asObject, asString, categorizeTool, parseMaybeJson, payloadOf, summarizeToolInput } from './shared';
import type { Json } from './shared';
import type { AssistantItem, TokenUsage, ToolItem, TranscriptAdapter, TranscriptItem } from './types';

/**
 * OpenCode adapter.
 *
 * The collector reads OpenCode's SQLite `message` (v1) / `session_message` (v2) rows. v2 rows hold the message
 * content inline (see normalizeV2). A v1 row's `data` is message METADATA only: `{role, time: {created, completed}, modelID, providerID, tokens, cost, finish, error, parentID, …}`.
 * The message text, reasoning and tool calls live in OpenCode's separate `part` table, which the collector does not
 * read today — so with current data a transcript is turn structure + per-step usage/timing + errors, with
 * placeholders where the content would be.
 *
 * If content is present (a `content_preview`, an inline `parts` array, or standalone part rows carrying
 * `messageID` + part `type`), it is mapped faithfully: text → assistant/user, reasoning → thinking, tool parts →
 * tool items (input/output/error/timing from `state`), compaction/retry → system items.
 */

const PART_TYPES = new Set([
    'text',
    'reasoning',
    'tool',
    'file',
    'step-start',
    'step-finish',
    'snapshot',
    'patch',
    'agent',
    'subtask',
    'retry',
    'compaction',
]);

const USER_PLACEHOLDER = '(prompt text not captured)';

interface Entry {
    e: TraceEvent;
    p: Json;
    ts: number;
    idx: number;
}

function msToIso(v: unknown): string | undefined {
    const n = asNumber(v);
    if (n === undefined) return undefined;
    const d = new Date(n < 1e12 ? n * 1000 : n);
    return Number.isNaN(d.getTime()) ? undefined : d.toISOString();
}

function tokensToUsage(t: Json | null): TokenUsage | undefined {
    if (!t) return undefined;
    const cache = asObject(t.cache);
    const usage: TokenUsage = {};
    const input = asNumber(t.input) ?? 0;
    const output = asNumber(t.output) ?? 0;
    const cacheRead = asNumber(cache?.read) ?? 0;
    const cacheWrite = asNumber(cache?.write) ?? 0;
    if (!input && !output && !cacheRead && !cacheWrite) return undefined;
    usage.input = input;
    usage.output = output;
    if (cacheRead) usage.cacheRead = cacheRead;
    if (cacheWrite) usage.cacheWrite = cacheWrite;
    return usage;
}

function addUsage(a: TokenUsage | undefined, b: TokenUsage | undefined): TokenUsage | undefined {
    if (!a) return b;
    if (!b) return a;
    const sum: TokenUsage = {};
    for (const k of ['input', 'output', 'cacheRead', 'cacheWrite'] as const) {
        const v = (a[k] ?? 0) + (b[k] ?? 0);
        if (v) sum[k] = v;
    }
    return sum;
}

function messageId(e: TraceEvent, p: Json): string {
    return asString(p.id) ?? e.event_key.replace(/^oc:/, '');
}

function errorInfo(err: Json): { label: string; level: 'warning' | 'error'; text?: string } {
    const name = asString(err.name) ?? 'Error';
    const data = asObject(err.data);
    const message = asString(data?.message) ?? asString(err.message);
    if (name === 'MessageAbortedError') return { label: 'Interrupted', level: 'warning', text: message };
    const status = asNumber(data?.statusCode);
    const label = name === 'APIError' ? 'API error' : name === 'ProviderAuthError' ? 'Auth error' : name;
    return { label, level: 'error', text: [status ? `HTTP ${status}` : '', message ?? ''].filter(Boolean).join(': ') };
}

function stringify(v: unknown): string {
    if (v === undefined || v === null) return '';
    return typeof v === 'string' ? v : JSON.stringify(v, null, 2);
}

function entryTime(p: Json): number | undefined {
    const time = asObject(p.time);
    const state = asObject(asObject(p.state)?.time);
    const v = asNumber(time?.created) ?? asNumber(time?.start) ?? asNumber(state?.start);
    return v === undefined ? undefined : v < 1e12 ? v * 1000 : v;
}

const v2Time = (time: Json | null) => ({ start: time?.created, end: time?.completed });

/** A v2 content part in the v1 part shape: tools carry `name` and their output as content blocks. */
function v2Part(part: Json): Json {
    const time = v2Time(asObject(part.time));
    if (part.type !== 'tool') return { ...part, time };
    const state = asObject(part.state) ?? {};
    const output = Array.isArray(state.content)
        ? state.content
              .map(asObject)
              .map((c) => (c?.type === 'text' ? asString(c.text) : `[${asString(c?.type) ?? 'content'}]`))
              .filter((t): t is string => t !== undefined)
              .join('\n')
        : state.output;
    return { type: 'tool', id: part.id, callID: part.id, tool: part.name, state: { ...state, output, time } };
}

/**
 * v2 `session_message` rows carry no `role` (it is the row's type, which the collector maps to the event type)
 * and hold their content inline: `content` parts on assistant rows, `text` on user rows.
 */
function normalizeV2(e: TraceEvent, p: Json): Json {
    if (p.role || p.messageID) return p;
    const role =
        e.event_type === 'user_message' ? 'user' : e.event_type === 'assistant_message' ? 'assistant' : undefined;
    if (!role) return p;
    const content = Array.isArray(p.content)
        ? p.content.map(asObject).filter((x): x is Json => !!x)
        : typeof p.text === 'string'
          ? [{ type: 'text', text: p.text, time: p.time }]
          : [];
    const model = asObject(p.model);
    return { ...p, role, modelID: asString(model?.id) ?? asString(p.model), parts: content.map(v2Part) };
}

export const opencodeAdapter: TranscriptAdapter = (events) => {
    const entries: Entry[] = [];
    events.forEach((e, idx) => {
        const raw = payloadOf(e);
        if (!raw) return;
        const p = normalizeV2(e, raw);
        const ts = entryTime(p) ?? Date.parse(e.occurred_at);
        entries.push({ e, p, ts: Number.isNaN(ts) ? 0 : ts, idx });
    });
    // Rows are collected in `time_updated` order; restore creation order.
    entries.sort((a, b) => a.ts - b.ts || a.idx - b.idx);

    // Messages whose content arrives as standalone part rows.
    const messagesWithParts = new Set<string>();
    for (const { p } of entries) {
        const mid = asString(p.messageID);
        if (mid && !p.role && PART_TYPES.has(asString(p.type) ?? '')) messagesWithParts.add(mid);
    }

    const out: TranscriptItem[] = [];
    const toolsByPart = new Map<string, ToolItem>();
    const seenParts = new Set<string>();
    const pendingUsage = new Map<string, { usage?: TokenUsage; model?: string }>();
    const roleOf = new Map<string, string>();
    /** Consecutive content-less assistant steps of one turn, merged into one placeholder item. */
    let group: { item: AssistantItem; parentID?: string; steps: number; toolSteps: number } | null = null;

    const closeGroup = () => {
        if (!group) return;
        const { item, steps, toolSteps } = group;
        const what = steps === 1 ? '1 model step' : `${steps} model steps`;
        const tools = toolSteps ? `, ${toolSteps === steps ? 'all' : toolSteps} with tool calls` : '';
        item.text = `*Response content not captured (${what}${tools}).*`;
        group = null;
    };

    const baseOf = (en: Entry, suffix?: string, at?: string) => ({
        id: suffix ? `${en.e.id}:${suffix}` : String(en.e.id),
        eventId: en.e.id,
        sequence: en.e.sequence,
        at: at ?? msToIso(en.ts) ?? en.e.occurred_at,
    });

    /** Maps one OpenCode part to items. `meta` carries the owning message's role/model/usage. */
    const emitPart = (
        en: Entry,
        part: Json,
        suffix: string | undefined,
        meta: { role: string; model?: string; take: () => TokenUsage | undefined },
    ) => {
        const type = asString(part.type);
        const partId = asString(part.id);
        const time = asObject(part.time);
        const at = msToIso(time?.start) ?? msToIso(time?.created);

        if (type === 'tool') {
            const state = asObject(part.state) ?? {};
            const existing = partId ? toolsByPart.get(partId) : undefined;
            const name = asString(part.tool) ?? 'tool';
            const input = parseMaybeJson(state.input ?? null);
            const status = asString(state.status);
            const st = asObject(state.time);
            const item: ToolItem = existing ?? {
                ...baseOf(en, suffix, msToIso(st?.start) ?? at),
                kind: 'tool',
                name,
                category: categorizeTool(name),
                input,
            };
            item.input = input;
            const callId = asString(part.callID);
            if (callId) item.callId = callId;
            const summary = asString(state.title) || summarizeToolInput(input);
            if (summary) item.summary = summary.split('\n')[0].slice(0, 200);
            if (status === 'completed' || status === 'error') {
                item.output = status === 'error' ? stringify(state.error) : stringify(state.output);
                item.isError = status === 'error' || undefined;
                const end = msToIso(st?.end);
                if (end) item.endedAt = end;
                item.resultEventId = en.e.id;
            }
            if (!existing) {
                if (meta.model) item.model = meta.model;
                const u = meta.take();
                if (u) item.usage = u;
                if (partId) toolsByPart.set(partId, item);
                out.push(item);
            }
            return;
        }

        // Non-tool parts are immutable once finished; a later row for the same part replaces nothing.
        if (partId) {
            if (seenParts.has(partId)) return;
            seenParts.add(partId);
        }
        const base = baseOf(en, suffix, at);
        const text = asString(part.text) ?? '';
        switch (type) {
            case 'text':
                if (!text.trim()) return;
                if (meta.role === 'user') {
                    if (part.synthetic === true) return;
                    out.push({ ...base, kind: 'user', text });
                } else {
                    const item: AssistantItem = { ...base, kind: 'assistant', text };
                    if (meta.model) item.model = meta.model;
                    const u = meta.take();
                    if (u) item.usage = u;
                    out.push(item);
                }
                return;
            case 'reasoning':
                if (text.trim()) out.push({ ...base, kind: 'thinking', text });
                return;
            case 'file':
                if (meta.role === 'user') {
                    out.push({
                        ...base,
                        kind: 'user',
                        text: `[file: ${asString(part.filename) ?? asString(part.url) ?? 'attachment'}]`,
                    });
                }
                return;
            case 'compaction':
                out.push({ ...base, kind: 'system', label: 'Context compacted', level: 'info' });
                return;
            case 'retry': {
                const err = asObject(part.error);
                const info = err ? errorInfo(err) : undefined;
                out.push({ ...base, kind: 'system', label: 'Retry', level: 'warning', text: info?.text });
                return;
            }
            default:
                // step-start / step-finish / snapshot / patch / agent / subtask: bookkeeping (usage is on the message).
                return;
        }
    };

    for (const en of entries) {
        const { e, p } = en;
        const role = asString(p.role);

        // Standalone part rows.
        if (!role && PART_TYPES.has(asString(p.type) ?? '')) {
            closeGroup();
            const mid = asString(p.messageID) ?? '';
            const pending = pendingUsage.get(mid);
            const take = () => {
                const u = pending?.usage;
                if (pending) pending.usage = undefined;
                return u;
            };
            if (p.type === 'step-finish' && !pending) {
                // Usage only reported on the step: attach to the latest model item without one.
                const u = tokensToUsage(asObject(p.tokens));
                const last = [...out].reverse().find((i) => i.kind === 'assistant' || i.kind === 'tool');
                if (u && last && (last.kind === 'assistant' || last.kind === 'tool') && !last.usage) last.usage = u;
                continue;
            }
            emitPart(en, p, undefined, { role: roleOf.get(mid) ?? 'assistant', model: pending?.model, take });
            continue;
        }

        if (role !== 'user' && role !== 'assistant') continue;
        const mid = messageId(e, p);
        roleOf.set(mid, role);
        const parts = Array.isArray(p.parts) ? p.parts.map(asObject).filter((x): x is Json => !!x) : [];
        const preview = (e.content_preview ?? '').trim();
        const hasContent = parts.length > 0 || preview !== '' || messagesWithParts.has(mid);

        if (role === 'user') {
            closeGroup();
            const before = out.length;
            parts.forEach((part, i) => emitPart(en, part, String(i), { role, take: () => undefined }));
            if (out.length === before && !messagesWithParts.has(mid)) {
                out.push({ ...baseOf(en), kind: 'user', text: preview || USER_PLACEHOLDER });
            }
            continue;
        }

        const model = asString(p.modelID) ?? e.model ?? undefined;
        const usage = tokensToUsage(asObject(p.tokens));
        const err = asObject(p.error);
        const parentID = asString(p.parentID);

        if (hasContent) {
            closeGroup();
            let u = usage;
            const take = () => {
                const v = u;
                u = undefined;
                return v;
            };
            if (messagesWithParts.has(mid)) {
                pendingUsage.set(mid, { usage, model });
            } else if (parts.length > 0) {
                parts.forEach((part, i) => emitPart(en, part, String(i), { role, model, take }));
            } else {
                const item: AssistantItem = { ...baseOf(en), kind: 'assistant', text: preview };
                if (model) item.model = model;
                const v = take();
                if (v) item.usage = v;
                out.push(item);
            }
        } else if (!err) {
            if (group && group.parentID === parentID) {
                group.steps++;
                group.item.usage = addUsage(group.item.usage, usage);
                if (model) group.item.model = model;
            } else {
                closeGroup();
                const item: AssistantItem = { ...baseOf(en), kind: 'assistant', text: '' };
                if (model) item.model = model;
                if (usage) item.usage = usage;
                out.push(item);
                group = { item, parentID, steps: 1, toolSteps: 0 };
            }
            if (p.finish === 'tool-calls') group.toolSteps++;
        }

        if (err) {
            closeGroup();
            const info = errorInfo(err);
            const at = msToIso(asObject(p.time)?.completed) ?? baseOf(en).at;
            out.push({
                ...baseOf(en, 'error', at),
                kind: 'system',
                label: info.label,
                level: info.level,
                ...(info.text ? { text: info.text } : {}),
            });
        }
    }
    closeGroup();
    return out;
};
