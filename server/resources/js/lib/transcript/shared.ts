import type { TraceEvent } from '@/types';
import type { ToolCategory, TranscriptItem } from './types';

export type Json = Record<string, unknown>;

export function asObject(v: unknown): Json | null {
    return v && typeof v === 'object' && !Array.isArray(v) ? (v as Json) : null;
}

export function asString(v: unknown): string | undefined {
    return typeof v === 'string' ? v : undefined;
}

export function asNumber(v: unknown): number | undefined {
    return typeof v === 'number' && Number.isFinite(v) ? v : undefined;
}

export function payloadOf(e: TraceEvent): Json | null {
    let p: unknown = e.resolved_payload;
    if (typeof p === 'string') {
        try {
            p = JSON.parse(p);
        } catch {
            return null;
        }
    }
    return asObject(p);
}

/** Parses a JSON string if possible, otherwise returns it unchanged. */
export function parseMaybeJson(v: unknown): unknown {
    if (typeof v !== 'string') return v;
    const t = v.trim();
    if (!(t.startsWith('{') || t.startsWith('['))) return v;
    try {
        return JSON.parse(t);
    } catch {
        return v;
    }
}

/** Flattens Anthropic/OpenAI-style content (string | blocks[]) to plain text. */
export function contentToText(content: unknown): string {
    if (typeof content === 'string') return content;
    if (Array.isArray(content)) {
        return content
            .map((b) => {
                if (typeof b === 'string') return b;
                const o = asObject(b);
                if (!o) return '';
                return (
                    asString(o.text) ??
                    asString(o.content) ??
                    (Array.isArray(o.content) ? contentToText(o.content) : '')
                );
            })
            .filter(Boolean)
            .join('\n');
    }
    const o = asObject(content);
    if (o) return asString(o.text) ?? '';
    return '';
}

export function categorizeTool(name: string): ToolCategory {
    const n = name.toLowerCase();
    if (n.startsWith('mcp__') || n.includes('mcp')) return 'mcp';
    if (/(bash|shell|command|exec|terminal|run_)/.test(n)) return 'shell';
    if (/(web|fetch|browse|url|http)/.test(n)) return 'web';
    if (/(grep|glob|search|find|list_dir|ls\b|codebase)/.test(n)) return 'search';
    if (/(write|edit|patch|replace|create_file|apply|multi_edit|notebook)/.test(n)) return 'write';
    if (/(read|view|cat|open)/.test(n)) return 'read';
    if (/(task|agent|todo|plan)/.test(n)) return 'task';
    return 'other';
}

/** Picks the most telling argument of a tool call for a one-line summary. */
export function summarizeToolInput(input: unknown): string | undefined {
    const o = asObject(input);
    if (!o) return typeof input === 'string' ? input.split('\n')[0].slice(0, 200) : undefined;
    const keys = [
        'command',
        'cmd',
        'CommandLine',
        'file_path',
        'filePath',
        'path',
        'AbsolutePath',
        'TargetFile',
        'pattern',
        'query',
        'Query',
        'url',
        'Url',
        'description',
        'prompt',
    ];
    for (const k of keys) {
        const raw = o[k];
        const v = Array.isArray(raw) ? raw.join(' ') : typeof raw === 'string' ? parseMaybeJson(raw) : undefined;
        if (typeof v === 'string' && v.trim()) return v.trim().split('\n')[0].slice(0, 200);
    }
    return undefined;
}

/** Fallback adapter: one item per event, using the event's coarse type and preview. */
export function fallbackItems(events: TraceEvent[]): TranscriptItem[] {
    const out: TranscriptItem[] = [];
    for (const e of events) {
        const base = { id: String(e.id), eventId: e.id, sequence: e.sequence, at: e.occurred_at };
        const text = e.content_preview ?? '';
        switch (e.event_type) {
            case 'user_message':
                if (text) out.push({ ...base, kind: 'user', text });
                break;
            case 'assistant_message':
                if (text) out.push({ ...base, kind: 'assistant', text, model: e.model ?? undefined });
                break;
            case 'thinking':
                if (text) out.push({ ...base, kind: 'thinking', text });
                break;
            case 'tool_use': {
                const name = e.tool_name || 'tool';
                out.push({
                    ...base,
                    kind: 'tool',
                    name,
                    category: categorizeTool(name),
                    input: null,
                    model: e.model ?? undefined,
                });
                break;
            }
            case 'tool_result': {
                const last = [...out].reverse().find((i) => i.kind === 'tool' && i.output === undefined);
                if (last && last.kind === 'tool') {
                    last.output = text;
                    last.endedAt = e.occurred_at;
                    last.resultEventId = e.id;
                }
                break;
            }
            default:
                break;
        }
    }
    return out;
}
