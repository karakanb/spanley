import { Brain, CircleAlert, MessageSquare, User } from 'lucide-react';
import * as React from 'react';
import { EmptyState } from '@/components/EmptyState';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { ChartLegend } from '@/components/ui/chart';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import type { ToolCategory, ToolItem, TranscriptItem } from '@/lib/transcript';
import { useVirtualRows } from '@/lib/use-virtual-rows';
import { cn } from '@/lib/utils';
import { Markdown } from './Markdown';
import { ToolRow } from './Conversation';
import { formatClock, formatDuration, MODEL_COLOR, TOOL_CATEGORY } from './meta';

/** Gaps longer than this are drawn as a compressed break so active work stays legible. */
const GAP_THRESHOLD_MS = 90_000;
const GAP_DRAWN_MS = 20_000;

type RowKind = 'user' | 'model' | 'tool' | 'system';

interface Row {
    item: TranscriptItem;
    kind: RowKind;
    start: number;
    end: number;
    label: string;
    detail?: string;
    color: string;
    error?: boolean;
    /** Nesting level: 0 for the main agent, 1+ for steps of sub-agents. */
    depth: number;
}

interface Segment {
    start: number;
    end: number;
    vStart: number;
}

interface Scale {
    toV: (t: number) => number;
    fromV: (v: number) => number;
    total: number;
    breaks: { vAt: number; ms: number }[];
    activeMs: number;
}

function buildRows(items: TranscriptItem[], depth = 0, rows: Row[] = []): Row[] {
    let cursor: number | null = null;
    for (const item of items) {
        const at = new Date(item.at).getTime();
        if (!Number.isFinite(at)) continue;
        switch (item.kind) {
            case 'user':
                rows.push({
                    item,
                    kind: 'user',
                    start: at,
                    end: at,
                    label: depth > 0 ? 'Sub-agent prompt' : 'User prompt',
                    detail: item.text,
                    color: 'var(--foreground)',
                    depth,
                });
                cursor = at;
                break;
            case 'assistant':
            case 'thinking': {
                // The model's own latency is the time since the previous step finished.
                const start = cursor !== null && cursor <= at ? cursor : at;
                rows.push({
                    item,
                    kind: 'model',
                    start,
                    end: at,
                    label: item.kind === 'thinking' ? 'Thinking' : 'Response',
                    detail: item.text,
                    color: MODEL_COLOR,
                    depth,
                });
                cursor = Math.max(cursor ?? at, at);
                break;
            }
            case 'tool': {
                const endIso = item.endedAt ? new Date(item.endedAt).getTime() : at;
                const ownEnd = Number.isFinite(endIso) && endIso >= at ? endIso : at;
                let end = ownEnd;
                const row: Row = {
                    item,
                    kind: 'tool',
                    start: at,
                    end,
                    label: item.name,
                    detail: item.summary,
                    color: item.isError ? 'var(--destructive)' : TOOL_CATEGORY[item.category].color,
                    error: item.isError,
                    depth,
                };
                rows.push(row);
                if (item.children?.length) {
                    // A sub-agent's steps follow its launching call; the call's bar spans the whole sub-agent run.
                    const before = rows.length;
                    buildRows(item.children, depth + 1, rows);
                    for (let i = before; i < rows.length; i++) end = Math.max(end, rows[i].end);
                    row.end = end;
                }
                // Background sub-agents return at launch, so the next step waits on the call itself, not the run.
                cursor = Math.max(cursor ?? ownEnd, ownEnd);
                break;
            }
            case 'system':
                rows.push({
                    item,
                    kind: 'system',
                    start: at,
                    end: at,
                    label: item.label,
                    detail: item.text,
                    color: item.level === 'error' ? 'var(--destructive)' : 'var(--warning)',
                    error: item.level === 'error',
                    depth,
                });
                break;
        }
    }
    return rows;
}

function buildScale(rows: Row[]): Scale {
    const spans = rows.map((r) => [r.start, r.end] as const).sort((a, b) => a[0] - b[0]);
    const merged: [number, number][] = [];
    for (const [s, e] of spans) {
        const last = merged[merged.length - 1];
        if (last && s <= last[1] + GAP_THRESHOLD_MS) last[1] = Math.max(last[1], e);
        else merged.push([s, e]);
    }
    const segments: Segment[] = [];
    const breaks: { vAt: number; ms: number }[] = [];
    let v = 0;
    merged.forEach(([s, e], i) => {
        if (i > 0) {
            breaks.push({ vAt: v + GAP_DRAWN_MS / 2, ms: s - merged[i - 1][1] });
            v += GAP_DRAWN_MS;
        }
        segments.push({ start: s, end: e, vStart: v });
        v += e - s;
    });
    const total = Math.max(v, 1);
    const activeMs = merged.reduce((sum, [s, e]) => sum + (e - s), 0);

    const toV = (t: number) => {
        for (let i = 0; i < segments.length; i++) {
            const seg = segments[i];
            if (t <= seg.end) return t < seg.start ? seg.vStart : seg.vStart + (t - seg.start);
        }
        return total;
    };
    const fromV = (x: number) => {
        for (let i = segments.length - 1; i >= 0; i--) {
            const seg = segments[i];
            if (x >= seg.vStart) return seg.start + Math.min(x - seg.vStart, seg.end - seg.start);
        }
        return segments[0]?.start ?? 0;
    };
    return { toV, fromV, total, breaks, activeMs };
}

function RowIcon({ row }: { row: Row }) {
    const cls = 'size-3.5 shrink-0 text-muted-foreground';
    if (row.kind === 'user') return <User className={cls} />;
    if (row.kind === 'system') return <CircleAlert className={cn(cls, row.error && 'text-destructive')} />;
    if (row.kind === 'model')
        return row.item.kind === 'thinking' ? <Brain className={cls} /> : <MessageSquare className={cls} />;
    const Icon = TOOL_CATEGORY[(row.item as ToolItem).category].icon;
    return <Icon className={cls} />;
}

function Stat({ label, value }: { label: string; value: React.ReactNode }) {
    return (
        <div className="grid gap-0.5">
            <span className="text-xs text-muted-foreground">{label}</span>
            <span className="text-sm font-medium tabular-nums">{value}</span>
        </div>
    );
}

type Filter = 'all' | 'tools' | 'model' | 'errors';

export function Waterfall({
    items,
    onOpenInConversation,
}: {
    items: TranscriptItem[];
    onOpenInConversation: (itemId: string) => void;
}) {
    const allRows = React.useMemo(() => buildRows(items), [items]);
    const scale = React.useMemo(() => buildScale(allRows), [allRows]);
    const [filter, setFilter] = React.useState<Filter>('all');
    const [selectedId, setSelectedId] = React.useState<string | null>(null);

    const rows = React.useMemo(() => {
        switch (filter) {
            case 'tools':
                return allRows.filter((r) => r.kind === 'tool');
            case 'model':
                return allRows.filter((r) => r.kind === 'model' || r.kind === 'user');
            case 'errors':
                return allRows.filter((r) => r.error);
            default:
                return allRows;
        }
    }, [allRows, filter]);
    const virtual = useVirtualRows(rows.length, 32);

    if (allRows.length === 0) {
        return (
            <EmptyState title="Nothing to plot" description="No timestamped steps were recorded for this session." />
        );
    }

    // Loops rather than Math.min(...rows): spreading tens of thousands of rows overflows the call stack.
    let sessionStart = Infinity;
    let sessionEnd = -Infinity;
    for (const r of allRows) {
        sessionStart = Math.min(sessionStart, r.start);
        sessionEnd = Math.max(sessionEnd, r.end);
    }
    const tools = allRows.filter((r) => r.kind === 'tool');
    const toolErrors = tools.filter((r) => r.error).length;
    const nestedTools = tools.filter((r) => r.depth > 0).length;
    // A sub-agent call's bar spans its children, so only leaf calls count towards time in tools.
    const toolMs = tools.reduce((s, r) => s + ((r.item as ToolItem).children?.length ? 0 : r.end - r.start), 0);
    const modelSteps = allRows.filter((r) => r.kind === 'model').length;
    const usedCategories = [...new Set(tools.map((r) => (r.item as ToolItem).category))] as ToolCategory[];

    const ticks = Array.from({ length: 6 }, (_, i) => (scale.total * i) / 5);
    const pct = (t: number) => (scale.toV(t) / scale.total) * 100;
    const selected = allRows.find((r) => r.item.id === selectedId) ?? null;

    return (
        <div className="grid gap-4">
            <div className="grid grid-cols-2 gap-4 rounded-lg border bg-card px-4 py-3 sm:grid-cols-5">
                <Stat label="Wall time" value={formatDuration(sessionEnd - sessionStart) || '0s'} />
                <Stat label="Active time" value={formatDuration(scale.activeMs) || '0s'} />
                <Stat label="Model steps" value={modelSteps} />
                <Stat
                    label="Tool calls"
                    value={
                        <>
                            {tools.length}
                            {nestedTools > 0 && (
                                <span className="font-normal text-muted-foreground">
                                    {' '}
                                    · {nestedTools} in sub-agents
                                </span>
                            )}
                            {toolErrors > 0 && <span className="text-destructive"> · {toolErrors} failed</span>}
                        </>
                    }
                />
                <Stat label="Time in tools" value={formatDuration(toolMs) || '0s'} />
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3">
                <Tabs value={filter} onValueChange={(v) => setFilter(v as Filter)}>
                    <TabsList className="h-8">
                        <TabsTrigger value="all" className="text-xs">
                            All
                        </TabsTrigger>
                        <TabsTrigger value="tools" className="text-xs">
                            Tools
                        </TabsTrigger>
                        <TabsTrigger value="model" className="text-xs">
                            Messages
                        </TabsTrigger>
                        <TabsTrigger value="errors" className="text-xs" disabled={!allRows.some((r) => r.error)}>
                            Errors
                        </TabsTrigger>
                    </TabsList>
                </Tabs>
                <ChartLegend
                    items={[
                        { label: 'Model', color: MODEL_COLOR },
                        ...usedCategories.map((c) => ({
                            label: TOOL_CATEGORY[c].label,
                            color: TOOL_CATEGORY[c].color,
                        })),
                        ...(toolErrors > 0 ? [{ label: 'Failed', color: 'var(--destructive)' }] : []),
                    ]}
                />
            </div>

            <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_380px]">
                <div className="overflow-hidden rounded-lg border bg-card">
                    {/* Axis */}
                    <div className="flex border-b text-xs text-muted-foreground">
                        <div className="w-64 shrink-0 border-r px-3 py-2 font-medium">Step</div>
                        <div className="relative h-8 flex-1">
                            {ticks.map((v, i) => (
                                <span
                                    key={v}
                                    className={cn(
                                        'absolute top-1/2 -translate-y-1/2 font-mono text-[11px] whitespace-nowrap tabular-nums',
                                        i === 0
                                            ? 'translate-x-1'
                                            : i === ticks.length - 1
                                              ? '-translate-x-full pr-2'
                                              : '-translate-x-1/2',
                                    )}
                                    style={{ left: `${(v / scale.total) * 100}%` }}
                                >
                                    +{formatDuration(scale.fromV(v) - sessionStart) || '0s'}
                                </span>
                            ))}
                        </div>
                    </div>

                    {/* Rows (windowed: only those in view are rendered) */}
                    <div ref={virtual.ref} className="relative max-h-[640px] overflow-y-auto">
                        <div className="pointer-events-none absolute inset-y-0 right-0 left-64">
                            {ticks.slice(1, -1).map((v) => (
                                <div
                                    key={v}
                                    className="absolute inset-y-0 w-px bg-border/60"
                                    style={{ left: `${(v / scale.total) * 100}%` }}
                                />
                            ))}
                            {scale.breaks.map((b) => (
                                <div
                                    key={b.vAt}
                                    className="absolute inset-y-0 w-2 -translate-x-1/2 bg-[repeating-linear-gradient(135deg,var(--border)_0_2px,transparent_2px_5px)]"
                                    style={{ left: `${(b.vAt / scale.total) * 100}%` }}
                                    title={`${formatDuration(b.ms)} idle`}
                                />
                            ))}
                        </div>
                        {rows.length === 0 ? (
                            <p className="px-3 py-8 text-center text-sm text-muted-foreground">No steps match.</p>
                        ) : (
                            <div style={{ paddingTop: virtual.padTop, paddingBottom: virtual.padBottom }}>
                                {rows.slice(virtual.start, virtual.end).map((row) => {
                                    const left = pct(row.start);
                                    const width = Math.max(pct(row.end) - left, 0);
                                    const instant = row.end - row.start < 250;
                                    const isSel = row.item.id === selectedId;
                                    const dur = row.end - row.start;
                                    return (
                                        <button
                                            key={row.item.id}
                                            type="button"
                                            onClick={() => setSelectedId(isSel ? null : row.item.id)}
                                            className={cn(
                                                'relative flex h-8 w-full cursor-pointer items-center text-left transition-colors hover:bg-muted/40',
                                                isSel && 'bg-muted/60 hover:bg-muted/60',
                                            )}
                                        >
                                            <div
                                                className="flex w-64 shrink-0 items-center gap-2 overflow-hidden border-r px-3"
                                                style={row.depth > 0 ? { paddingLeft: 12 + row.depth * 14 } : undefined}
                                            >
                                                <RowIcon row={row} />
                                                <span
                                                    className={cn(
                                                        'shrink-0 text-xs',
                                                        row.kind === 'tool' && 'font-mono',
                                                        row.error && 'text-destructive',
                                                    )}
                                                >
                                                    {row.label}
                                                </span>
                                                {row.detail && (
                                                    <span className="min-w-0 truncate text-xs text-muted-foreground">
                                                        {row.detail.replace(/\s+/g, ' ')}
                                                    </span>
                                                )}
                                            </div>
                                            <div className="relative h-full flex-1">
                                                {instant ? (
                                                    <span
                                                        className="absolute top-1/2 size-2 -translate-x-1/2 -translate-y-1/2 rotate-45 rounded-[1px]"
                                                        style={{ left: `${left}%`, backgroundColor: row.color }}
                                                    />
                                                ) : (
                                                    <span
                                                        className="absolute top-1/2 h-3 min-w-[3px] -translate-y-1/2 rounded-[3px]"
                                                        style={{
                                                            left: `${left}%`,
                                                            width: `${width}%`,
                                                            backgroundColor: row.color,
                                                        }}
                                                    />
                                                )}
                                                {!instant && (
                                                    <span
                                                        className={cn(
                                                            'absolute top-1/2 -translate-y-1/2 px-1.5 font-mono text-[11px] whitespace-nowrap text-muted-foreground tabular-nums',
                                                            left + width > 80 && '-translate-x-full',
                                                        )}
                                                        style={{ left: `${left + width > 80 ? left : left + width}%` }}
                                                    >
                                                        {formatDuration(dur)}
                                                    </span>
                                                )}
                                            </div>
                                        </button>
                                    );
                                })}
                            </div>
                        )}
                    </div>
                </div>

                {/* Detail */}
                <div className="xl:sticky xl:top-6 xl:self-start">
                    {selected ? (
                        <div className="overflow-hidden rounded-lg border bg-card">
                            <div className="flex items-start justify-between gap-3 border-b px-4 py-3">
                                <div className="grid min-w-0 gap-1">
                                    <div className="flex items-center gap-2">
                                        <RowIcon row={selected} />
                                        <span
                                            className={cn(
                                                'truncate text-sm font-medium',
                                                selected.kind === 'tool' && 'font-mono',
                                            )}
                                        >
                                            {selected.label}
                                        </span>
                                        {selected.error && <Badge variant="destructive">Failed</Badge>}
                                    </div>
                                    <span className="text-xs text-muted-foreground tabular-nums">
                                        {formatClock(selected.item.at)}
                                        {selected.end > selected.start &&
                                            ` · ${formatDuration(selected.end - selected.start)}`}
                                        {` · +${formatDuration(selected.start - sessionStart) || '0s'}`}
                                    </span>
                                </div>
                                <Button
                                    variant="outline"
                                    size="sm"
                                    className="shrink-0"
                                    onClick={() => onOpenInConversation(selected.item.id)}
                                >
                                    View in chat
                                </Button>
                            </div>
                            <div className="max-h-[560px] overflow-y-auto">
                                {selected.item.kind === 'tool' ? (
                                    <ToolRow key={selected.item.id} item={selected.item} defaultOpen />
                                ) : selected.item.kind === 'assistant' ? (
                                    <Markdown text={selected.item.text} className="p-4" />
                                ) : (
                                    <p className="p-4 text-sm leading-relaxed whitespace-pre-wrap text-muted-foreground">
                                        {selected.detail || 'No content.'}
                                    </p>
                                )}
                            </div>
                        </div>
                    ) : (
                        <div className="rounded-lg border border-dashed px-4 py-10 text-center text-sm text-muted-foreground">
                            Select a step to inspect its input, output and timing.
                        </div>
                    )}
                </div>
            </div>
        </div>
    );
}
