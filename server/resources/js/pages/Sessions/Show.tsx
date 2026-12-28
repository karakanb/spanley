import { router } from '@inertiajs/react';
import { ChevronDown, CircleAlert, Download, Loader2, Search, Trash2 } from 'lucide-react';
import * as React from 'react';
import { AgentBadge } from '@/components/AgentBadge';
import { CopyButton } from '@/components/CopyButton';
import { EmptyState } from '@/components/EmptyState';
import { Conversation } from '@/components/transcript/Conversation';
import { formatDuration, TOOL_CATEGORY } from '@/components/transcript/meta';
import { Waterfall } from '@/components/transcript/Waterfall';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Card, CardAction, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import {
    Dialog,
    DialogContent,
    DialogDescription,
    DialogFooter,
    DialogHeader,
    DialogTitle,
} from '@/components/ui/dialog';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Label } from '@/components/ui/label';
import { Input } from '@/components/ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Skeleton } from '@/components/ui/skeleton';
import { Switch } from '@/components/ui/switch';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import AppLayout from '@/layouts/AppLayout';
import { fetchFullEvent, SessionSourceContext, useSessionEvents } from '@/lib/session-events';
import { buildTranscript, flattenTools, type ToolItem } from '@/lib/transcript';
import { useVirtualRows } from '@/lib/use-virtual-rows';
import {
    OUTCOME_LABEL,
    sessionTitle,
    cn,
    formatBytes,
    formatCost,
    formatNumber,
    formatRelativeTime,
    getAgentMeta,
} from '@/lib/utils';
import type { TraceEvent, TraceSession } from '@/types';

interface SessionShowProps {
    session: TraceSession;
    typeCounts: { event_type: string; count: number }[];
    s3Bucket: string;
    canSummarize: boolean;
}

type View = 'conversation' | 'timeline' | 'events';

const EVENT_TYPE_LABELS: Record<string, string> = {
    user_message: 'User',
    assistant_message: 'Assistant',
    tool_use: 'Tool call',
    tool_result: 'Tool result',
    thinking: 'Reasoning',
    system: 'System',
    token_usage: 'Token usage',
    raw: 'Other',
};

const eventLabel = (type: string) => EVENT_TYPE_LABELS[type] ?? type;

const formatDateTime = (iso: string | null | undefined) => (iso ? new Date(iso).toLocaleString() : '—');

function MetaRow({ label, children }: { label: string; children: React.ReactNode }) {
    return (
        <div className="grid grid-cols-[96px_minmax(0,1fr)] items-baseline gap-3 py-2 text-sm">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="min-w-0">{children}</dd>
        </div>
    );
}

function Mono({ value, copy = false }: { value: string | null | undefined; copy?: boolean }) {
    if (!value) return <span className="text-muted-foreground">—</span>;
    return (
        <span className="flex min-w-0 items-center gap-1">
            <span className="truncate font-mono text-xs" title={value}>
                {value}
            </span>
            {copy && <CopyButton value={value} className="size-6 shrink-0" />}
        </span>
    );
}

function Figure({ label, value, hint }: { label: string; value: React.ReactNode; hint?: React.ReactNode }) {
    return (
        <div className="grid gap-0.5">
            <span className="text-xs text-muted-foreground">{label}</span>
            <span className="text-base font-semibold tracking-tight tabular-nums">{value}</span>
            {hint && <span className="text-xs text-muted-foreground tabular-nums">{hint}</span>}
        </div>
    );
}

function EventDetail({ sessionId, event }: { sessionId: number; event: TraceEvent }) {
    const [full, setFull] = React.useState<{ id: number; payload?: unknown; error?: string } | null>(null);
    const needsFetch = !!(event.payload_omitted || event.payload_clipped);
    React.useEffect(() => {
        if (!needsFetch) return;
        let live = true;
        fetchFullEvent(sessionId, event.id).then(
            (e) => live && setFull({ id: event.id, payload: e.resolved_payload }),
            (err: unknown) =>
                live && setFull({ id: event.id, error: err instanceof Error ? err.message : String(err) }),
        );
        return () => {
            live = false;
        };
    }, [sessionId, event.id, needsFetch]);
    const loaded = full?.id === event.id ? full : null;
    const payload = needsFetch ? loaded?.payload : event.resolved_payload;
    const json = needsFetch && !loaded ? '' : JSON.stringify(payload ?? null, null, 2);

    return (
        <div className="overflow-hidden rounded-lg border bg-card">
            <div className="grid gap-1.5 border-b px-4 py-3">
                <div className="flex items-center gap-2">
                    <Badge variant="muted">{eventLabel(event.event_type)}</Badge>
                    {event.tool_name && <span className="font-mono text-xs font-medium">{event.tool_name}</span>}
                    <span className="ml-auto font-mono text-xs text-muted-foreground">#{event.sequence}</span>
                </div>
                <div className="flex flex-wrap gap-x-3 gap-y-0.5 font-mono text-xs text-muted-foreground">
                    <span>{new Date(event.occurred_at).toLocaleString()}</span>
                    <span>{formatBytes(event.raw_bytes)}</span>
                    <span>{event.storage_driver}</span>
                    <span className="truncate">key {event.event_key}</span>
                </div>
            </div>
            <div className="relative">
                {loaded?.error ? (
                    <p className="p-4 text-sm text-destructive">Couldn&apos;t load this event: {loaded.error}</p>
                ) : json === '' ? (
                    <p className="flex items-center gap-2 p-4 text-sm text-muted-foreground">
                        <Loader2 className="size-4 animate-spin" />
                        Loading full payload…
                    </p>
                ) : (
                    <>
                        <pre className="max-h-[70vh] overflow-auto p-4 font-mono text-xs leading-relaxed">{json}</pre>
                        <CopyButton value={json} className="absolute top-1.5 right-1.5 size-7" />
                    </>
                )}
            </div>
        </div>
    );
}

function RawEvents({
    sessionId,
    events,
    typeCounts,
}: {
    sessionId: number;
    events: TraceEvent[];
    typeCounts: { event_type: string; count: number }[];
}) {
    const [type, setType] = React.useState('all');
    const [query, setQuery] = React.useState('');
    const [selectedId, setSelectedId] = React.useState<number | null>(null);
    // Line numbers restart in every source file (sub-agents have their own), so time orders them best.
    const ordered = React.useMemo(() => {
        // Parse each timestamp once rather than twice per comparison.
        const keyed = events.map((e) => ({ e, t: Date.parse(e.occurred_at) }));
        keyed.sort((a, b) => a.t - b.t || a.e.sequence - b.e.sequence || a.e.id - b.e.id);
        return keyed.map((k) => k.e);
    }, [events]);
    const shown = React.useMemo(() => {
        const q = query.trim().toLowerCase();
        return ordered.filter(
            (e) =>
                (type === 'all' || e.event_type === type) &&
                (!q ||
                    e.tool_name?.toLowerCase().includes(q) ||
                    e.content_preview?.toLowerCase().includes(q) ||
                    e.event_key.toLowerCase().includes(q)),
        );
    }, [ordered, type, query]);
    const virtual = useVirtualRows(shown.length, 36);
    const selected = shown.find((e) => e.id === selectedId) ?? null;

    return (
        <div className="grid items-start gap-4 xl:grid-cols-[minmax(0,1fr)_minmax(0,520px)]">
            <Card className="gap-0 overflow-hidden py-0">
                <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2.5">
                    <div className="relative min-w-48 flex-1">
                        <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
                        <Input
                            value={query}
                            onChange={(e) => setQuery(e.target.value)}
                            placeholder="Search tool, preview or key…"
                            className="h-8 pl-8"
                        />
                    </div>
                    <Select value={type} onValueChange={setType}>
                        <SelectTrigger size="sm" className="h-8 w-48">
                            <SelectValue />
                        </SelectTrigger>
                        <SelectContent align="end">
                            <SelectItem value="all">All types</SelectItem>
                            {typeCounts.map((t) => (
                                <SelectItem key={t.event_type} value={t.event_type}>
                                    <span>{eventLabel(t.event_type)}</span>
                                    <span className="ml-auto pl-3 text-muted-foreground tabular-nums">
                                        {formatNumber(t.count)}
                                    </span>
                                </SelectItem>
                            ))}
                        </SelectContent>
                    </Select>
                    <span className="text-xs text-muted-foreground tabular-nums">
                        {formatNumber(shown.length)} of {formatNumber(events.length)}
                    </span>
                </div>
                {shown.length === 0 ? (
                    <EmptyState title="No events match" />
                ) : (
                    <div ref={virtual.ref} className="h-[70vh] overflow-y-auto">
                        <ol style={{ paddingTop: virtual.padTop, paddingBottom: virtual.padBottom }}>
                            {shown.slice(virtual.start, virtual.end).map((ev) => (
                                <li key={ev.id}>
                                    <button
                                        type="button"
                                        onClick={() => setSelectedId(ev.id === selectedId ? null : ev.id)}
                                        className={cn(
                                            'flex h-9 w-full cursor-pointer items-center gap-3 border-b px-3 text-left text-sm hover:bg-muted/40',
                                            ev.id === selectedId && 'bg-muted/60 hover:bg-muted/60',
                                        )}
                                    >
                                        <span className="w-14 shrink-0 font-mono text-xs text-muted-foreground tabular-nums">
                                            #{ev.sequence}
                                        </span>
                                        <Badge variant="muted" className="shrink-0">
                                            {eventLabel(ev.event_type)}
                                        </Badge>
                                        {ev.tool_name && (
                                            <span className="shrink-0 font-mono text-xs font-medium">
                                                {ev.tool_name}
                                            </span>
                                        )}
                                        <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">
                                            {ev.content_preview?.replace(/\s+/g, ' ')}
                                        </span>
                                        <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
                                            {new Date(ev.occurred_at).toLocaleTimeString()}
                                        </span>
                                    </button>
                                </li>
                            ))}
                        </ol>
                    </div>
                )}
            </Card>
            <div className="xl:sticky xl:top-6">
                {selected ? (
                    <EventDetail sessionId={sessionId} event={selected} />
                ) : (
                    <div className="rounded-lg border border-dashed px-4 py-10 text-center text-sm text-muted-foreground">
                        Select an event to inspect its full payload.
                    </div>
                )}
            </div>
        </div>
    );
}

function LoadProgress({
    loaded,
    total,
    error,
    onRetry,
}: {
    loaded: number;
    total: number;
    error: string | null;
    onRetry: () => void;
}) {
    if (error)
        return (
            <Alert variant="destructive" className="mb-4">
                <CircleAlert />
                <AlertDescription className="flex flex-wrap items-center gap-3">
                    Loading stopped after {formatNumber(loaded)} of {formatNumber(total)} events: {error}
                    <Button variant="outline" size="sm" onClick={onRetry}>
                        Retry
                    </Button>
                </AlertDescription>
            </Alert>
        );
    const pct = total > 0 ? Math.min(100, (loaded / total) * 100) : 0;
    return (
        <div className="mb-4 grid gap-1.5" role="status">
            <div className="flex items-center gap-2 text-xs text-muted-foreground">
                <Loader2 className="size-3.5 animate-spin" />
                Loading events · {formatNumber(loaded)} of {formatNumber(total)}
            </div>
            <div className="h-1 overflow-hidden rounded-full bg-muted">
                <div className="h-full rounded-full bg-primary/70 transition-[width]" style={{ width: `${pct}%` }} />
            </div>
        </div>
    );
}

function SummaryCard({ session, canSummarize }: { session: TraceSession; canSummarize: boolean }) {
    const [writing, setWriting] = React.useState(false);
    if (!session.summary && !canSummarize) return null;

    const write = () =>
        router.post(
            `/sessions/${session.id}/summary`,
            {},
            { preserveScroll: true, onStart: () => setWriting(true), onFinish: () => setWriting(false) },
        );

    return (
        <Card className="mb-6 gap-3 py-5">
            <CardHeader className="px-5">
                <CardTitle className="flex items-center gap-2 text-sm">
                    Summary
                    {session.summary_outcome && (
                        <Badge variant={session.summary_outcome === 'completed' ? 'success' : 'muted'}>
                            {OUTCOME_LABEL[session.summary_outcome]}
                        </Badge>
                    )}
                </CardTitle>
                {canSummarize && (
                    <CardAction>
                        <Button variant="outline" size="sm" onClick={write} disabled={writing}>
                            {writing ? 'Writing…' : session.summary ? 'Rewrite' : 'Summarize'}
                        </Button>
                    </CardAction>
                )}
            </CardHeader>
            <CardContent className="grid gap-2 px-5">
                <p className={session.summary ? 'max-w-3xl text-sm leading-relaxed' : 'text-sm text-muted-foreground'}>
                    {session.summary ?? 'No summary yet.'}
                </p>
                {session.summarized_at && (
                    <p className="text-xs text-muted-foreground">
                        Written by AI ({session.summary_model}) {formatRelativeTime(session.summarized_at)}. It can be
                        wrong.
                    </p>
                )}
            </CardContent>
        </Card>
    );
}

export default function SessionShow({ session, typeCounts, s3Bucket, canSummarize }: SessionShowProps) {
    const loader = useSessionEvents(session.id, session.event_count);
    // Rebuilding the transcript as chunks stream in is deferred so the page stays responsive meanwhile.
    const events = React.useDeferredValue(loader.events);
    const [view, setView] = React.useState<View>(() => {
        const hash = typeof window !== 'undefined' ? window.location.hash.slice(1) : '';
        return hash === 'timeline' || hash === 'events' ? hash : 'conversation';
    });
    const [showThinking, setShowThinking] = React.useState(true);
    const [focusId, setFocusId] = React.useState<string | null>(null);
    const [confirmDelete, setConfirmDelete] = React.useState(false);

    const transcript = React.useMemo(() => buildTranscript(session.agent_type, events), [session.agent_type, events]);
    const tools = React.useMemo(() => flattenTools(transcript).map((t) => t.item), [transcript]);
    const hasThinking = transcript.some((i) => i.kind === 'thinking');
    const messageCount = transcript.filter((i) => i.kind === 'user' || i.kind === 'assistant').length;

    const toolStats = React.useMemo(() => {
        const map = new Map<string, { name: string; count: number; errors: number; category: ToolItem['category'] }>();
        for (const t of tools) {
            const s = map.get(t.name) ?? { name: t.name, count: 0, errors: 0, category: t.category };
            s.count += 1;
            if (t.isError) s.errors += 1;
            map.set(t.name, s);
        }
        return [...map.values()].sort((a, b) => b.count - a.count);
    }, [tools]);

    const changeView = (v: string) => {
        setView(v as View);
        if (v !== 'conversation') setFocusId(null);
        window.history.replaceState(null, '', v === 'conversation' ? window.location.pathname : `#${v}`);
    };

    const openInConversation = (id: string) => {
        setFocusId(id);
        setView('conversation');
        window.history.replaceState(null, '', window.location.pathname);
    };

    const deleteSession = () => {
        router.delete(`/sessions/${session.id}`, { onFinish: () => setConfirmDelete(false) });
    };

    const source = React.useMemo(
        () => ({ sessionId: session.id, agentType: session.agent_type }),
        [session.id, session.agent_type],
    );
    const agent = getAgentMeta(session.agent_type);
    const title = sessionTitle(session);
    const wallMs = new Date(session.last_activity_at).getTime() - new Date(session.started_at).getTime();

    const details = (
        <div className="grid grid-cols-[minmax(0,1fr)] gap-4">
            <Card className="gap-4 py-5">
                <CardContent className="grid grid-cols-2 gap-x-4 gap-y-4 px-5">
                    <Figure
                        label="Tokens"
                        value={formatNumber(session.input_tokens + session.output_tokens)}
                        hint={`${formatNumber(session.input_tokens)} in · ${formatNumber(session.output_tokens)} out`}
                    />
                    <Figure
                        label="Est. cost"
                        value={formatCost(session.estimated_cost_usd)}
                        hint={`${formatNumber(session.cache_read_tokens)} cache read`}
                    />
                    <Figure
                        label="Messages"
                        value={formatNumber(messageCount)}
                        hint={`${formatNumber(session.turn_count)} turns`}
                    />
                    <Figure
                        label="Tool calls"
                        value={formatNumber(tools.length)}
                        hint={
                            tools.some((t) => t.isError)
                                ? `${tools.filter((t) => t.isError).length} failed`
                                : `${formatNumber(session.event_count)} events`
                        }
                    />
                </CardContent>
            </Card>

            <Card className="gap-2 py-5">
                <CardHeader className="px-5">
                    <CardTitle className="text-sm">Details</CardTitle>
                </CardHeader>
                <CardContent className="px-5">
                    <dl className="divide-y">
                        <MetaRow label="Agent">
                            <span className="flex flex-wrap items-center gap-2">
                                <AgentBadge agentType={session.agent_type} />
                                {session.agent_version && (
                                    <span className="font-mono text-xs text-muted-foreground">
                                        v{session.agent_version}
                                    </span>
                                )}
                            </span>
                        </MetaRow>
                        <MetaRow label="Model">
                            <Mono value={session.model_name} />
                        </MetaRow>
                        <MetaRow label="Contributor">
                            {session.user ? (
                                <span className="block truncate" title={session.user.email}>
                                    {session.user.name}
                                </span>
                            ) : (
                                <span className="text-muted-foreground">Unlinked device</span>
                            )}
                        </MetaRow>
                        <MetaRow label="Device">
                            {session.device ? (
                                <span className="block truncate" title={`${session.device.os}/${session.device.arch}`}>
                                    {session.device.name}
                                </span>
                            ) : (
                                <span className="text-muted-foreground">—</span>
                            )}
                        </MetaRow>
                        <MetaRow label="Repository">
                            <Mono value={session.git_repo || session.project_name} />
                        </MetaRow>
                        <MetaRow label="Branch">
                            <Mono value={session.git_branch} />
                        </MetaRow>
                        <MetaRow label="Started">
                            <span className="tabular-nums">{formatDateTime(session.started_at)}</span>
                        </MetaRow>
                        <MetaRow label="Duration">
                            <span className="tabular-nums">{wallMs > 0 ? formatDuration(wallMs) : '—'}</span>
                        </MetaRow>
                        <MetaRow label="Session ID">
                            <Mono value={session.external_session_id} copy />
                        </MetaRow>
                        <MetaRow label="Directory">
                            <Mono value={session.working_directory} copy />
                        </MetaRow>
                        <MetaRow label="Source">
                            <Mono value={session.source_path} copy />
                        </MetaRow>
                        <MetaRow label="Storage">
                            <span className="truncate text-muted-foreground">
                                {session.storage_driver === 's3' ? `S3 · ${s3Bucket || 'private disk'}` : 'PostgreSQL'}{' '}
                                · {formatBytes(session.raw_bytes)}
                            </span>
                        </MetaRow>
                    </dl>
                </CardContent>
            </Card>

            {toolStats.length > 0 && (
                <Card className="gap-3 py-5">
                    <CardHeader className="px-5">
                        <CardTitle className="text-sm">Tools used</CardTitle>
                    </CardHeader>
                    <CardContent className="grid grid-cols-[minmax(0,1fr)] gap-2.5 px-5">
                        {toolStats.slice(0, 10).map((t) => {
                            const Icon = TOOL_CATEGORY[t.category].icon;
                            return (
                                <div key={t.name} className="flex min-w-0 flex-col gap-1">
                                    <div className="flex items-center gap-2 text-xs">
                                        <Icon className="size-3.5 shrink-0 text-muted-foreground" />
                                        <span className="min-w-0 truncate font-mono" title={t.name}>
                                            {t.name}
                                        </span>
                                        <span className="ml-auto shrink-0 text-muted-foreground tabular-nums">
                                            {t.count}
                                            {t.errors > 0 && (
                                                <span className="text-destructive"> · {t.errors} failed</span>
                                            )}
                                        </span>
                                    </div>
                                    <div className="h-1 overflow-hidden rounded-full bg-muted">
                                        <div
                                            className="h-full rounded-full"
                                            style={{
                                                width: `${(t.count / toolStats[0].count) * 100}%`,
                                                backgroundColor: TOOL_CATEGORY[t.category].color,
                                            }}
                                        />
                                    </div>
                                </div>
                            );
                        })}
                    </CardContent>
                </Card>
            )}
        </div>
    );

    return (
        <AppLayout
            title={title}
            subtitle={`${agent.label} · ${formatRelativeTime(session.last_activity_at)} · ${session.user?.name ?? 'Unlinked device'}${session.project_name ? ` · ${session.project_name}` : ''}`}
            back={{ href: '/sessions', label: 'Sessions' }}
            actions={
                <>
                    <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                            <Button variant="outline" size="sm">
                                <Download />
                                Export
                                <ChevronDown className="text-muted-foreground" />
                            </Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                            <DropdownMenuItem asChild>
                                <a href={`/sessions/${session.id}/export?format=json`}>JSON</a>
                            </DropdownMenuItem>
                            <DropdownMenuItem asChild>
                                <a href={`/sessions/${session.id}/export?format=jsonl`}>JSONL</a>
                            </DropdownMenuItem>
                            <DropdownMenuItem asChild>
                                <a href={`/sessions/${session.id}/export?format=md`}>Markdown</a>
                            </DropdownMenuItem>
                        </DropdownMenuContent>
                    </DropdownMenu>
                    <Button variant="outline" size="sm" onClick={() => setConfirmDelete(true)}>
                        <Trash2 />
                        Delete
                    </Button>
                </>
            }
        >
            {!loader.done && (
                <LoadProgress
                    loaded={loader.events.length}
                    total={loader.total}
                    error={loader.error}
                    onRetry={loader.retry}
                />
            )}

            <SummaryCard session={session} canSummarize={canSummarize} />

            <SessionSourceContext.Provider value={source}>
                <Tabs value={view} onValueChange={changeView} className="gap-4">
                    <div className="flex flex-wrap items-center justify-between gap-3">
                        <TabsList>
                            <TabsTrigger value="conversation">Conversation</TabsTrigger>
                            <TabsTrigger value="timeline">
                                Timeline
                                <span className="text-muted-foreground tabular-nums">{tools.length}</span>
                            </TabsTrigger>
                            <TabsTrigger value="events">
                                Raw events
                                <span className="text-muted-foreground tabular-nums">
                                    {formatNumber(Math.max(loader.total, events.length))}
                                </span>
                            </TabsTrigger>
                        </TabsList>
                        {view === 'conversation' && hasThinking && (
                            <Label htmlFor="show-thinking" className="font-normal text-muted-foreground">
                                <Switch id="show-thinking" checked={showThinking} onCheckedChange={setShowThinking} />
                                Show thinking
                            </Label>
                        )}
                    </div>

                    <TabsContent value="timeline">
                        {events.length === 0 && !loader.done ? (
                            <Skeleton className="h-96 w-full" />
                        ) : (
                            <Waterfall items={transcript} onOpenInConversation={openInConversation} />
                        )}
                    </TabsContent>

                    <TabsContent value="conversation">
                        <div className="grid items-start gap-6 xl:grid-cols-[minmax(0,1fr)_320px]">
                            {events.length === 0 && !loader.done ? (
                                <div className="mx-auto grid w-full max-w-3xl gap-4">
                                    <Skeleton className="ml-auto h-16 w-2/3" />
                                    <Skeleton className="h-28 w-full" />
                                    <Skeleton className="h-40 w-full" />
                                </div>
                            ) : (
                                <Conversation
                                    items={transcript}
                                    agentType={session.agent_type}
                                    author={session.user?.name ?? 'User'}
                                    showThinking={showThinking}
                                    focusId={focusId}
                                />
                            )}
                            <aside className="min-w-0 xl:sticky xl:top-6 xl:self-start">{details}</aside>
                        </div>
                    </TabsContent>

                    <TabsContent value="events">
                        <RawEvents sessionId={session.id} events={events} typeCounts={typeCounts} />
                    </TabsContent>
                </Tabs>
            </SessionSourceContext.Provider>

            <Dialog open={confirmDelete} onOpenChange={setConfirmDelete}>
                <DialogContent>
                    <DialogHeader>
                        <DialogTitle>Delete session</DialogTitle>
                        <DialogDescription>
                            This permanently removes the session and its {formatNumber(session.event_count)} trace
                            events. This can&apos;t be undone.
                        </DialogDescription>
                    </DialogHeader>
                    <DialogFooter>
                        <Button variant="outline" onClick={() => setConfirmDelete(false)}>
                            Cancel
                        </Button>
                        <Button variant="destructive" onClick={deleteSession}>
                            Delete session
                        </Button>
                    </DialogFooter>
                </DialogContent>
            </Dialog>
        </AppLayout>
    );
}
