import { AlertTriangle, Bot, Brain, ChevronRight, CircleAlert, Info, Loader2, XCircle } from 'lucide-react';
import * as React from 'react';
import { CopyButton } from '@/components/CopyButton';
import { EmptyState } from '@/components/EmptyState';
import { clipInfo, fetchFullEvent, SessionSourceContext } from '@/lib/session-events';
import {
    buildTranscript,
    containsItem,
    flattenTools,
    type AssistantItem,
    type SystemItem,
    type ThinkingItem,
    type ToolItem,
    type TranscriptItem,
    type UserItem,
} from '@/lib/transcript';
import { cn, formatBytes, formatNumber, getAgentMeta } from '@/lib/utils';
import { Markdown } from './Markdown';
import { durationMs, formatClock, formatDuration, formatInput, itemAnchor, TOOL_CATEGORY } from './meta';

type Block =
    | { type: 'user'; item: UserItem }
    | { type: 'assistant'; item: AssistantItem }
    | { type: 'activity'; items: (ToolItem | ThinkingItem)[] }
    | { type: 'system'; item: SystemItem };

/** Groups consecutive tool calls and reasoning into one "activity" block, like a work log between messages. */
function toBlocks(items: TranscriptItem[], showThinking: boolean): Block[] {
    const blocks: Block[] = [];
    for (const item of items) {
        if (item.kind === 'thinking' && !showThinking) continue;
        if (item.kind === 'tool' || item.kind === 'thinking') {
            const last = blocks[blocks.length - 1];
            if (last?.type === 'activity') last.items.push(item);
            else blocks.push({ type: 'activity', items: [item] });
        } else if (item.kind === 'user') blocks.push({ type: 'user', item });
        else if (item.kind === 'assistant') blocks.push({ type: 'assistant', item });
        else blocks.push({ type: 'system', item });
    }
    return blocks;
}

/**
 * Long strings arrive clipped to keep huge sessions loadable. This re-reads the item's own events with their full
 * payloads and rebuilds just that item, so the complete text is one click away.
 */
function useFullItem<T extends TranscriptItem>(item: T) {
    const source = React.useContext(SessionSourceContext);
    const [state, setState] = React.useState<{ full?: T; loading: boolean; error?: string }>({ loading: false });
    const load = React.useCallback(async () => {
        if (!source) return;
        setState({ loading: true });
        try {
            const ids = [item.eventId, item.kind === 'tool' ? item.resultEventId : undefined].filter(
                (id): id is number => id !== undefined,
            );
            const events = await Promise.all(ids.map((id) => fetchFullEvent(source.sessionId, id)));
            const rebuilt = buildTranscript(source.agentType, events);
            const flat = [...rebuilt, ...flattenTools(rebuilt).map((t) => t.item)];
            const match =
                flat.find((i) => i.id === item.id) ??
                (item.kind === 'tool' && item.callId
                    ? flat.find((i) => i.kind === 'tool' && i.callId === item.callId)
                    : undefined) ??
                flat.find((i) => i.kind === item.kind);
            setState({ loading: false, full: match as T | undefined, error: match ? undefined : 'Not found' });
        } catch (err) {
            setState({ loading: false, error: err instanceof Error ? err.message : String(err) });
        }
    }, [source, item]);
    return { ...state, load };
}

function ClippedNotice({
    total,
    loading,
    error,
    onLoad,
}: {
    total: number;
    loading: boolean;
    error?: string;
    onLoad: () => void;
}) {
    return (
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
            <span>Preview of a {formatBytes(total)} value.</span>
            <button
                type="button"
                onClick={onLoad}
                disabled={loading}
                className="inline-flex cursor-pointer items-center gap-1 font-medium text-foreground underline-offset-2 hover:underline disabled:cursor-default disabled:opacity-60"
            >
                {loading && <Loader2 className="size-3 animate-spin" />}
                Load full content
            </button>
            {error && <span className="text-destructive">Couldn&apos;t load: {error}</span>}
        </div>
    );
}

/** Text of an item with clip markers resolved: the full text once loaded, else the preview plus a notice. */
function useResolvedText<T extends UserItem | AssistantItem | ThinkingItem>(item: T) {
    const full = useFullItem(item);
    const text = full.full?.text ?? item.text;
    const clip = full.full ? null : clipInfo(text);
    const notice = clip ? (
        <ClippedNotice total={clip.total} loading={full.loading} error={full.error} onLoad={full.load} />
    ) : null;
    return { text: clip ? clip.text : text, notice };
}

function Clamp({ long, children }: { long: boolean; children: React.ReactNode }) {
    const [open, setOpen] = React.useState(false);
    return (
        <div>
            <div className={cn(!open && long && 'max-h-80 overflow-hidden mask-b-from-60%')}>{children}</div>
            {long && (
                <button
                    type="button"
                    onClick={() => setOpen((v) => !v)}
                    className="mt-1 cursor-pointer text-xs font-medium text-muted-foreground hover:text-foreground"
                >
                    {open ? 'Show less' : 'Show more'}
                </button>
            )}
        </div>
    );
}

const plainPreview = (text: string) =>
    text
        .replace(/[*_`#>]+/g, '')
        .replace(/\s+/g, ' ')
        .trim()
        .slice(0, 400);

function UserMessage({ item, author }: { item: UserItem; author: string }) {
    const { text, notice } = useResolvedText(item);
    return (
        <div id={itemAnchor(item.id)} className="flex scroll-mt-24 flex-col items-end gap-1.5">
            <div className="flex items-center gap-2 text-xs text-muted-foreground">
                <span className="font-medium text-foreground">{author}</span>
                <span>{formatClock(item.at)}</span>
            </div>
            <div className="grid max-w-[85%] min-w-0 gap-2 rounded-lg rounded-tr-sm bg-secondary px-4 py-3">
                <Clamp long={text.split('\n').length > 14 || text.length > 1500}>
                    <Markdown text={text} />
                </Clamp>
                {notice}
            </div>
        </div>
    );
}

function AssistantMessage({ item, agentLabel }: { item: AssistantItem; agentLabel: string }) {
    const tokens = (item.usage?.input ?? 0) + (item.usage?.output ?? 0);
    const { text, notice } = useResolvedText(item);
    return (
        <div id={itemAnchor(item.id)} className="group grid scroll-mt-24 gap-1.5">
            <div className="flex items-center gap-2 text-xs text-muted-foreground">
                <span className="font-medium text-foreground">{agentLabel}</span>
                {item.model && <span className="font-mono">{item.model}</span>}
                <span>{formatClock(item.at)}</span>
                {tokens > 0 && <span className="tabular-nums">{formatNumber(tokens)} tokens</span>}
                <CopyButton value={text} className="size-6 opacity-0 transition-opacity group-hover:opacity-100" />
            </div>
            <Markdown text={text} />
            {notice}
        </div>
    );
}

function ThinkingRow({ item, focused = false }: { item: ThinkingItem; focused?: boolean }) {
    const [open, setOpen] = React.useState(focused);
    React.useEffect(() => {
        if (focused) setOpen(true);
    }, [focused]);
    return (
        <div id={itemAnchor(item.id)} className={cn('scroll-mt-24', focused && 'bg-muted/40')}>
            <button
                type="button"
                onClick={() => setOpen((v) => !v)}
                className="flex w-full cursor-pointer items-center gap-2.5 px-3 py-2 text-left text-sm text-muted-foreground transition-colors hover:bg-muted/40"
            >
                <ChevronRight className={cn('size-3.5 shrink-0 transition-transform', open && 'rotate-90')} />
                <Brain className="size-4 shrink-0" />
                <span className="shrink-0">Thinking</span>
                {!open && <span className="min-w-0 truncate text-xs">{plainPreview(item.text)}</span>}
            </button>
            {open && <ThinkingBody item={item} />}
        </div>
    );
}

function ThinkingBody({ item }: { item: ThinkingItem }) {
    const { text, notice } = useResolvedText(item);
    return (
        <div className="mx-3 mb-3 ml-9 grid gap-2 border-l-2 pl-3">
            <div className="text-sm leading-relaxed whitespace-pre-wrap text-muted-foreground">{text}</div>
            {notice}
        </div>
    );
}

function CodePane({ label, text, tone }: { label: string; text: string; tone?: 'error' }) {
    return (
        <div className="grid gap-1.5">
            <div className="flex items-center justify-between">
                <span
                    className={cn('text-xs font-medium text-muted-foreground', tone === 'error' && 'text-destructive')}
                >
                    {label}
                </span>
                <CopyButton value={text} className="size-6" />
            </div>
            <pre
                className={cn(
                    'max-h-96 overflow-auto rounded-md border bg-background/60 p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap break-words',
                    tone === 'error' && 'border-destructive/30',
                )}
            >
                {text}
            </pre>
        </div>
    );
}

function countSteps(items: TranscriptItem[]): number {
    return items.reduce((n, i) => n + 1 + (i.kind === 'tool' && i.children ? countSteps(i.children) : 0), 0);
}

export function ToolRow({
    item,
    defaultOpen = false,
    focusId,
}: {
    item: ToolItem;
    defaultOpen?: boolean;
    focusId?: string | null;
}) {
    const focused = item.id === focusId;
    const holdsFocus = containsItem(item, focusId);
    const [open, setOpen] = React.useState(defaultOpen || holdsFocus);
    React.useEffect(() => {
        if (holdsFocus) setOpen(true);
    }, [holdsFocus]);
    const meta = TOOL_CATEGORY[item.category];
    const Icon = item.children?.length ? Bot : meta.icon;
    const ms = durationMs(item.at, item.endedAt);
    const pending = item.output === undefined && !item.children?.length;
    const subSteps = item.children?.length ? countSteps(item.children) : 0;
    return (
        <div id={itemAnchor(item.id)} className={cn('scroll-mt-24', focused && 'bg-muted/40')}>
            <button
                type="button"
                onClick={() => setOpen((v) => !v)}
                className="flex w-full cursor-pointer items-center gap-2.5 px-3 py-2 text-left text-sm transition-colors hover:bg-muted/40"
            >
                <ChevronRight
                    className={cn('size-3.5 shrink-0 text-muted-foreground transition-transform', open && 'rotate-90')}
                />
                <Icon className="size-4 shrink-0 text-muted-foreground" />
                <span className="shrink-0 font-mono text-xs font-medium">{item.name}</span>
                {item.summary && (
                    <span className="min-w-0 truncate font-mono text-xs text-muted-foreground" title={item.summary}>
                        {item.summary}
                    </span>
                )}
                <span className="ml-auto flex shrink-0 items-center gap-2 pl-2 text-xs text-muted-foreground tabular-nums">
                    {subSteps > 0 && (
                        <span className="rounded-sm border px-1.5 py-px">
                            sub-agent · {formatNumber(subSteps)} {subSteps === 1 ? 'step' : 'steps'}
                        </span>
                    )}
                    {ms !== null && <span>{formatDuration(ms)}</span>}
                    {item.isError ? (
                        <XCircle className="size-3.5 text-destructive" aria-label="Failed" />
                    ) : pending ? (
                        <Loader2 className="size-3.5" aria-label="No result recorded" />
                    ) : null}
                </span>
            </button>
            {open && <ToolDetail item={item} focusId={focusId} />}
        </div>
    );
}

function ToolDetail({ item, focusId }: { item: ToolItem; focusId?: string | null }) {
    const full = useFullItem(item);
    const shown = full.full ?? item;
    const input = formatInput(shown.input);
    const inputClip = full.full ? null : clipInfo(input);
    const outputClip = full.full ? null : clipInfo(shown.output);
    const clipTotal = Math.max(inputClip?.total ?? 0, outputClip?.total ?? 0);
    const source = React.useContext(SessionSourceContext);
    return (
        <div className="grid gap-3 px-3 pt-1 pb-3 pl-9">
            {clipTotal > 0 && (
                <ClippedNotice total={clipTotal} loading={full.loading} error={full.error} onLoad={full.load} />
            )}
            {input && <CodePane label="Input" text={inputClip ? inputClip.text : input} />}
            {item.children && item.children.length > 0 && (
                <div className="grid gap-2">
                    <span className="text-xs font-medium text-muted-foreground">Sub-agent transcript</span>
                    <div className="border-l-2 pl-4">
                        <Conversation
                            items={item.children}
                            agentType={source?.agentType ?? ''}
                            author="Parent agent"
                            showThinking
                            focusId={focusId}
                            nested
                        />
                    </div>
                </div>
            )}
            {shown.output !== undefined ? (
                <CodePane
                    label={shown.isError ? 'Error' : 'Output'}
                    text={(outputClip ? outputClip.text : shown.output) || '(empty)'}
                    tone={shown.isError ? 'error' : undefined}
                />
            ) : (
                !item.children?.length && (
                    <p className="text-xs text-muted-foreground">No result was recorded for this call.</p>
                )
            )}
        </div>
    );
}

function ActivityBlock({ items, focusId }: { items: (ToolItem | ThinkingItem)[]; focusId?: string | null }) {
    const tools = items.filter((i): i is ToolItem => i.kind === 'tool');
    const errors = tools.filter((t) => t.isError).length;
    return (
        <div className="overflow-hidden rounded-lg border bg-card">
            {items.length > 1 && (
                <div className="flex items-center justify-between border-b px-3 py-1.5 text-xs text-muted-foreground">
                    <span>
                        {formatNumber(tools.length)} tool {tools.length === 1 ? 'call' : 'calls'}
                        {errors > 0 && <span className="text-destructive"> · {errors} failed</span>}
                    </span>
                </div>
            )}
            <div className="divide-y">
                {items.map((i) =>
                    i.kind === 'tool' ? (
                        <ToolRow key={i.id} item={i} focusId={focusId} />
                    ) : (
                        <ThinkingRow key={i.id} item={i} focused={i.id === focusId} />
                    ),
                )}
            </div>
        </div>
    );
}

function SystemNotice({ item }: { item: SystemItem }) {
    const Icon = item.level === 'error' ? CircleAlert : item.level === 'warning' ? AlertTriangle : Info;
    return (
        <div
            id={itemAnchor(item.id)}
            className={cn(
                'flex scroll-mt-24 items-start gap-2.5 rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground',
                item.level === 'error' && 'border-destructive/30 text-destructive',
                item.level === 'warning' && 'border-warning/30',
            )}
        >
            <Icon className={cn('mt-px size-3.5 shrink-0', item.level === 'warning' && 'text-warning')} />
            <div className="min-w-0">
                <span className="font-medium">{item.label}</span>
                <span className="ml-2 opacity-70">{formatClock(item.at)}</span>
                {item.text && <div className="mt-1 line-clamp-4 whitespace-pre-wrap">{item.text}</div>}
            </div>
        </div>
    );
}

export function Conversation({
    items,
    agentType,
    author,
    showThinking,
    focusId,
    nested = false,
}: {
    items: TranscriptItem[];
    agentType: string;
    author: string;
    showThinking: boolean;
    focusId?: string | null;
    /** A sub-agent transcript rendered inside its parent tool call. */
    nested?: boolean;
}) {
    const blocks = React.useMemo(
        () => toBlocks(items, showThinking || items.some((i) => i.id === focusId && i.kind === 'thinking')),
        [items, showThinking, focusId],
    );

    React.useEffect(() => {
        if (!focusId || nested) return;
        const t = window.setTimeout(() => {
            document.getElementById(itemAnchor(focusId))?.scrollIntoView({ behavior: 'smooth', block: 'center' });
        }, 50);
        return () => window.clearTimeout(t);
    }, [focusId, nested]);
    const agentLabel = getAgentMeta(agentType).label;

    if (blocks.length === 0) {
        return nested ? (
            <p className="text-xs text-muted-foreground">No readable steps were recorded for this sub-agent.</p>
        ) : (
            <EmptyState title="No conversation recorded" description="This session has no readable messages yet." />
        );
    }

    return (
        <div
            className={cn(
                'grid w-full min-w-0 grid-cols-[minmax(0,1fr)] content-start',
                nested ? 'gap-4' : 'mx-auto max-w-3xl gap-6',
            )}
        >
            {blocks.map((b, i) => {
                const key = b.type === 'activity' ? `a-${b.items[0]?.id ?? i}` : b.item.id;
                let node: React.ReactNode;
                switch (b.type) {
                    case 'user':
                        node = <UserMessage item={b.item} author={nested ? 'Prompt' : author} />;
                        break;
                    case 'assistant':
                        node = <AssistantMessage item={b.item} agentLabel={nested ? 'Sub-agent' : agentLabel} />;
                        break;
                    case 'system':
                        node = <SystemNotice item={b.item} />;
                        break;
                    default:
                        node = <ActivityBlock items={b.items} focusId={focusId} />;
                }
                // Off-screen blocks skip layout and paint, which keeps sessions with thousands of steps smooth.
                return (
                    <div key={key} className={cn(!nested && 'transcript-block')}>
                        {node}
                    </div>
                );
            })}
        </div>
    );
}
