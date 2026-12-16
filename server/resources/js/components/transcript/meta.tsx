import {
    Bot,
    FilePen,
    FileText,
    Globe,
    ListChecks,
    type LucideIcon,
    Plug,
    Search,
    SquareTerminal,
    Wrench,
} from 'lucide-react';
import type { ToolCategory, ToolItem, TranscriptItem } from '@/lib/transcript';

export const TOOL_CATEGORY: Record<ToolCategory, { label: string; icon: LucideIcon; color: string }> = {
    shell: { label: 'Shell', icon: SquareTerminal, color: 'var(--chart-1)' },
    read: { label: 'Read', icon: FileText, color: 'var(--chart-3)' },
    write: { label: 'Edit', icon: FilePen, color: 'var(--chart-2)' },
    search: { label: 'Search', icon: Search, color: 'var(--chart-7)' },
    web: { label: 'Web', icon: Globe, color: 'var(--chart-5)' },
    task: { label: 'Agent / task', icon: ListChecks, color: 'var(--chart-4)' },
    mcp: { label: 'MCP', icon: Plug, color: 'var(--chart-6)' },
    other: { label: 'Other', icon: Wrench, color: 'var(--muted-foreground)' },
};

export const MODEL_COLOR = 'oklch(0.708 0 0)';
export const ModelIcon = Bot;

export function durationMs(start: string | undefined, end: string | undefined): number | null {
    if (!start || !end) return null;
    const ms = new Date(end).getTime() - new Date(start).getTime();
    return Number.isFinite(ms) && ms >= 0 ? ms : null;
}

export function formatDuration(ms: number | null | undefined): string {
    if (ms === null || ms === undefined) return '';
    if (ms < 1000) return `${Math.round(ms)}ms`;
    const s = ms / 1000;
    if (s < 60) return `${s < 10 ? s.toFixed(1) : Math.round(s)}s`;
    const m = Math.floor(s / 60);
    if (m < 60) return `${m}m ${Math.round(s % 60)}s`;
    const h = Math.floor(m / 60);
    if (h < 48) return `${h}h ${m % 60}m`;
    return `${Math.floor(h / 24)}d ${h % 24}h`;
}

export function formatClock(iso: string): string {
    return new Date(iso).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

export function itemAnchor(id: string): string {
    return `t-${id.replace(/[^a-zA-Z0-9_-]/g, '_')}`;
}

export function isTool(item: TranscriptItem): item is ToolItem {
    return item.kind === 'tool';
}

/** Pretty-prints tool input: JSON objects as indented JSON, strings as-is. */
export function formatInput(input: unknown): string {
    if (input === null || input === undefined) return '';
    if (typeof input === 'string') return input;
    try {
        return JSON.stringify(input, null, 2) ?? '';
    } catch {
        return '';
    }
}
