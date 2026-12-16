import type { TraceEvent } from '@/types';

/**
 * A normalized, agent-agnostic view of a session. Every agent adapter turns its raw
 * events (TraceEvent.resolved_payload) into an ordered list of these items.
 */

export interface TokenUsage {
    input?: number;
    output?: number;
    cacheRead?: number;
    cacheWrite?: number;
}

interface BaseItem {
    /** Stable unique key, e.g. `${eventId}` or `${eventId}:${blockIndex}`. */
    id: string;
    /** TraceEvent.id this item came from (the first one, for merged items). */
    eventId: number;
    /** TraceEvent.sequence of that event. */
    sequence: number;
    /** ISO timestamp the item started. */
    at: string;
}

export interface UserItem extends BaseItem {
    kind: 'user';
    text: string;
}

export interface AssistantItem extends BaseItem {
    kind: 'assistant';
    /** Markdown text produced by the model. */
    text: string;
    model?: string;
    usage?: TokenUsage;
}

export interface ThinkingItem extends BaseItem {
    kind: 'thinking';
    text: string;
}

export type ToolCategory = 'shell' | 'read' | 'write' | 'search' | 'web' | 'task' | 'mcp' | 'other';

export interface ToolItem extends BaseItem {
    kind: 'tool';
    /** Provider call id used to pair the call with its result, when the agent has one. */
    callId?: string;
    name: string;
    category: ToolCategory;
    /** Parsed arguments object (or raw string when unparseable). */
    input: unknown;
    /** One-line human summary of the call, e.g. the command, file path or query. */
    summary?: string;
    /** Result text, when a result was recorded. */
    output?: string;
    isError?: boolean;
    /** ISO timestamp the result arrived; with `at` gives the duration. */
    endedAt?: string;
    /** TraceEvent.id holding the result. */
    resultEventId?: number;
    model?: string;
    usage?: TokenUsage;
    /** Sub-agent launched by this call (e.g. Claude's Task/Agent tool), when the agent records one. */
    agentId?: string;
    /** The sub-agent's own transcript, nested under the call that started it. */
    children?: TranscriptItem[];
}

export interface SystemItem extends BaseItem {
    kind: 'system';
    /** Short label, e.g. "Hook", "Session started", "Rate limit", "Error". */
    label: string;
    text?: string;
    level: 'info' | 'warning' | 'error';
}

export type TranscriptItem = UserItem | AssistantItem | ThinkingItem | ToolItem | SystemItem;

/** Adapters receive events sorted by sequence and must return items in chronological order. */
export type TranscriptAdapter = (events: TraceEvent[]) => TranscriptItem[];
