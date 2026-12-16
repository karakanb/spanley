import type { TraceEvent } from '@/types';
import { antigravityAdapter } from './antigravity';
import { claudeCodeAdapter, claudeCoworkAdapter } from './claude';
import { codexAdapter } from './codex';
import { opencodeAdapter } from './opencode';
import { fallbackItems } from './shared';
import type { ToolItem, TranscriptAdapter, TranscriptItem } from './types';

export * from './types';

/** Every tool call in the tree, including those made by nested sub-agents. */
export function flattenTools(items: TranscriptItem[], depth = 0, out: { item: ToolItem; depth: number }[] = []) {
    for (const item of items) {
        if (item.kind !== 'tool') continue;
        out.push({ item, depth });
        if (item.children) flattenTools(item.children, depth + 1, out);
    }
    return out;
}

/** Whether `id` is this item or anywhere inside its nested sub-agent transcript. */
export function containsItem(item: TranscriptItem, id: string | null | undefined): boolean {
    if (!id) return false;
    if (item.id === id) return true;
    return item.kind === 'tool' && !!item.children?.some((c) => containsItem(c, id));
}

const ADAPTERS: Record<string, TranscriptAdapter> = {
    claude_code: claudeCodeAdapter,
    claude_cowork: claudeCoworkAdapter,
    codex: codexAdapter,
    antigravity: antigravityAdapter,
    opencode: opencodeAdapter,
};

export function buildTranscript(agentType: string, events: TraceEvent[]): TranscriptItem[] {
    // Bookkeeping events arrive without payloads; they never contribute to the transcript.
    const sorted = events.filter((e) => !e.payload_omitted).sort((a, b) => a.sequence - b.sequence || a.id - b.id);
    const adapter = ADAPTERS[agentType];
    if (!adapter) return fallbackItems(sorted);
    try {
        return adapter(sorted);
    } catch (err) {
        console.error(`[transcript] ${agentType} adapter failed, using fallback`, err);
        return fallbackItems(sorted);
    }
}
