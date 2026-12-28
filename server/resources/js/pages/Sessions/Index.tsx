import { Link, router } from '@inertiajs/react';
import { ChevronDown, Download, Search, Terminal, X } from 'lucide-react';
import * as React from 'react';
import { AgentLogo } from '@/components/AgentBadge';
import { DataTableColumnHeader, type SortDir } from '@/components/data-table/column-header';
import { DataTableDateRangeFilter } from '@/components/data-table/date-range-filter';
import { DataTableFacetedFilter, type FacetOption } from '@/components/data-table/faceted-filter';
import { DataTablePagination } from '@/components/data-table/pagination';
import { DataTableViewOptions, useColumnVisibility } from '@/components/data-table/view-options';
import { EmptyState } from '@/components/EmptyState';
import { formatDuration } from '@/components/transcript/meta';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';
import {
    DropdownMenu,
    DropdownMenuContent,
    DropdownMenuItem,
    DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import AppLayout from '@/layouts/AppLayout';
import {
    AGENT_META,
    OUTCOME_LABEL,
    sessionTitle,
    cn,
    formatBytes,
    formatCost,
    formatNumber,
    formatRelativeTime,
    getAgentMeta,
} from '@/lib/utils';
import type { Device, OrganizationMember, Team, TraceSession } from '@/types';

interface Filters {
    search: string;
    agent: string;
    device_id: string;
    user_id: string;
    team_id: string;
    project: string;
    branch: string;
    model: string;
    tool: string;
    storage: string;
    from: string;
    to: string;
    sort: string;
    dir: string;
}

interface SessionsIndexProps {
    sessions: TraceSession[];
    pagination: { page: number; per_page: number; total: number; total_pages: number };
    filters: Filters;
    devices: Device[];
    members: OrganizationMember[];
    projects: { project_name: string }[];
    teams: Team[];
    models?: { model_name: string }[];
}

type ListKey = 'agent' | 'project' | 'team_id' | 'user_id' | 'device_id' | 'branch' | 'model' | 'tool' | 'storage';
type QueryPatch = Record<string, string | number | string[]>;

interface Column {
    id: string;
    label: string;
    sortKey?: string;
    align?: 'right';
    defaultHidden?: boolean;
    required?: boolean;
    className?: string;
    cell: (s: TraceSession) => React.ReactNode;
}

// The identifying column stays pinned while wide tables scroll sideways; it needs an opaque background.
const STICKY_HEAD = 'sticky left-0 z-10 bg-[oklch(0.188_0_0)] shadow-[inset_-1px_0_0_var(--border)]';
const STICKY_CELL =
    'sticky left-0 z-10 bg-card shadow-[inset_-1px_0_0_var(--border)] group-hover:bg-[oklch(0.194_0_0)]';

const Muted = ({ children }: { children: React.ReactNode }) => (
    <span className="text-muted-foreground">{children}</span>
);
const Dash = () => <Muted>—</Muted>;

const toList = (v: string | number | null | undefined) =>
    String(v ?? '')
        .split(',')
        .map((x) => x.trim())
        .filter((x) => x && x !== '0' && x !== 'all');

function sessionDuration(s: TraceSession): number | null {
    const ms = new Date(s.last_activity_at).getTime() - new Date(s.started_at).getTime();
    return Number.isFinite(ms) && ms > 0 ? ms : null;
}

const COLUMNS: Column[] = [
    {
        id: 'session',
        label: 'Session',
        sortKey: 'title',
        required: true,
        className: 'max-w-[26rem] min-w-56',
        cell: (s) => (
            <>
                <Link
                    href={`/sessions/${s.id}`}
                    onClick={(e) => e.stopPropagation()}
                    className="block truncate font-medium hover:underline"
                    title={sessionTitle(s, 500)}
                >
                    {sessionTitle(s)}
                </Link>
                {s.summary && (
                    <span className="block truncate text-xs text-muted-foreground" title={s.summary}>
                        {s.summary}
                    </span>
                )}
            </>
        ),
    },
    {
        id: 'outcome',
        label: 'Outcome',
        defaultHidden: true,
        cell: (s) => (s.summary_outcome ? <Muted>{OUTCOME_LABEL[s.summary_outcome]}</Muted> : <Dash />),
    },
    {
        id: 'agent',
        label: 'Agent',
        sortKey: 'agent',
        cell: (s) => (
            <span className="inline-flex items-center gap-2">
                <AgentLogo agentType={s.agent_type} />
                {getAgentMeta(s.agent_type).shortLabel}
            </span>
        ),
    },
    {
        id: 'project',
        label: 'Project',
        sortKey: 'project',
        className: 'max-w-48',
        cell: (s) => (s.project_name ? <span className="block truncate">{s.project_name}</span> : <Dash />),
    },
    {
        id: 'branch',
        label: 'Branch',
        sortKey: 'branch',
        className: 'max-w-52',
        cell: (s) =>
            s.git_branch ? (
                <span className="block truncate font-mono text-xs text-muted-foreground" title={s.git_branch}>
                    {s.git_branch}
                </span>
            ) : (
                <Dash />
            ),
    },
    {
        id: 'model',
        label: 'Model',
        sortKey: 'model',
        className: 'max-w-44',
        cell: (s) =>
            s.model_name ? (
                <span className="block truncate font-mono text-xs text-muted-foreground">{s.model_name}</span>
            ) : (
                <Dash />
            ),
    },
    {
        id: 'contributor',
        label: 'Contributor',
        className: 'max-w-44',
        cell: (s) => (s.user ? <span className="block truncate">{s.user.name}</span> : <Muted>Unlinked</Muted>),
    },
    {
        id: 'device',
        label: 'Device',
        defaultHidden: true,
        className: 'max-w-48',
        cell: (s) =>
            s.device ? <span className="block truncate text-muted-foreground">{s.device.hostname}</span> : <Dash />,
    },
    {
        id: 'events',
        label: 'Events',
        sortKey: 'events',
        align: 'right',
        cell: (s) => formatNumber(s.event_count),
    },
    {
        id: 'tools',
        label: 'Tool calls',
        sortKey: 'tools',
        align: 'right',
        cell: (s) => formatNumber(s.tool_call_count),
    },
    {
        id: 'turns',
        label: 'Turns',
        sortKey: 'turns',
        align: 'right',
        defaultHidden: true,
        cell: (s) => formatNumber(s.turn_count),
    },
    {
        id: 'tokens',
        label: 'Tokens',
        sortKey: 'tokens',
        align: 'right',
        cell: (s) => formatNumber(s.input_tokens + s.output_tokens + s.cache_read_tokens + s.cache_write_tokens),
    },
    {
        id: 'cost',
        label: 'Cost',
        sortKey: 'cost',
        align: 'right',
        cell: (s) => formatCost(s.estimated_cost_usd),
    },
    {
        id: 'duration',
        label: 'Duration',
        sortKey: 'duration',
        align: 'right',
        defaultHidden: true,
        cell: (s) => {
            const ms = sessionDuration(s);
            return ms === null ? <Dash /> : formatDuration(ms);
        },
    },
    {
        id: 'size',
        label: 'Size',
        sortKey: 'size',
        align: 'right',
        defaultHidden: true,
        cell: (s) => formatBytes(s.raw_bytes),
    },
    {
        id: 'storage',
        label: 'Storage',
        defaultHidden: true,
        cell: (s) => <Muted>{s.storage_driver === 's3' ? 'S3' : 'Database'}</Muted>,
    },
    {
        id: 'started',
        label: 'Started',
        sortKey: 'started',
        align: 'right',
        defaultHidden: true,
        cell: (s) => <Muted>{new Date(s.started_at).toLocaleString()}</Muted>,
    },
    {
        id: 'last_activity',
        label: 'Last active',
        sortKey: 'last_activity',
        align: 'right',
        cell: (s) => (
            <span className="text-muted-foreground" title={new Date(s.last_activity_at).toLocaleString()}>
                {formatRelativeTime(s.last_activity_at)}
            </span>
        ),
    },
    {
        id: 'session_id',
        label: 'Session ID',
        defaultHidden: true,
        className: 'max-w-56',
        cell: (s) => (
            <span className="block truncate font-mono text-xs text-muted-foreground">{s.external_session_id}</span>
        ),
    },
    {
        id: 'source',
        label: 'Source path',
        defaultHidden: true,
        className: 'max-w-72',
        cell: (s) => (
            <span className="block truncate font-mono text-xs text-muted-foreground" title={s.source_path}>
                {s.source_path}
            </span>
        ),
    },
];

export default function SessionsIndex({
    sessions,
    pagination,
    filters,
    devices,
    members,
    projects,
    teams,
    models = [],
}: SessionsIndexProps) {
    const [search, setSearch] = React.useState(filters.search || '');
    const columns = useColumnVisibility('spanley.sessions.columns', COLUMNS);
    const visibleColumns = COLUMNS.filter((c) => columns.isVisible(c.id));

    const sort = filters.sort || 'last_activity';
    const dir: SortDir = filters.dir === 'asc' ? 'asc' : 'desc';

    const current = {
        search: filters.search || '',
        agent: toList(filters.agent),
        project: toList(filters.project),
        team_id: toList(filters.team_id),
        user_id: toList(filters.user_id),
        device_id: toList(filters.device_id),
        branch: toList(filters.branch),
        model: toList(filters.model),
        tool: toList(filters.tool),
        storage: toList(filters.storage),
        from: filters.from || '',
        to: filters.to || '',
    };

    const buildQuery = (patch: QueryPatch, keepPage = false) => {
        const next: QueryPatch = {
            ...current,
            sort: filters.sort || '',
            dir: filters.dir || '',
            per_page: pagination.per_page,
            page: keepPage ? pagination.page : 1,
            ...patch,
        };
        const clean: Record<string, string> = {};
        for (const [k, v] of Object.entries(next)) {
            const value = Array.isArray(v) ? v.join(',') : String(v);
            if (value === '' || (k === 'page' && value === '1') || (k === 'per_page' && value === '25')) continue;
            clean[k] = value;
        }
        return clean;
    };

    const navigate = (patch: QueryPatch, keepPage = false) => {
        router.get('/sessions', buildQuery(patch, keepPage), {
            preserveState: true,
            preserveScroll: true,
            replace: true,
        });
    };

    // Debounced live search; the latest navigate is read through a ref so the effect only reruns on input.
    const navigateRef = React.useRef(navigate);
    navigateRef.current = navigate;
    const appliedSearch = filters.search || '';
    React.useEffect(() => {
        if (search === appliedSearch) return;
        const t = window.setTimeout(() => navigateRef.current({ search }), 300);
        return () => window.clearTimeout(t);
    }, [search, appliedSearch]);

    const exportUrl = (format: 'csv' | 'json') => {
        const params = new URLSearchParams(buildQuery({ format }));
        params.delete('page');
        params.delete('per_page');
        return `/sessions/export?${params.toString()}`;
    };

    const facets: { key: ListKey; title: string; options: FacetOption[] }[] = [
        {
            key: 'agent',
            title: 'Agent',
            options: Object.values(AGENT_META).map((a) => ({
                value: a.id,
                label: a.label,
                icon: <AgentLogo agentType={a.id} />,
            })),
        },
        {
            key: 'project',
            title: 'Project',
            options: [
                ...projects.map((p) => ({ value: p.project_name, label: p.project_name })),
                { value: 'none', label: 'No project' },
            ],
        },
        {
            key: 'team_id',
            title: 'Team',
            options: teams.length
                ? [...teams.map((t) => ({ value: String(t.id), label: t.name })), { value: 'none', label: 'No team' }]
                : current.team_id.map((v) => ({ value: v, label: v === 'none' ? 'No team' : 'Deleted team' })),
        },
        {
            key: 'user_id',
            title: 'Contributor',
            options: [
                ...members
                    .filter((m) => m.user)
                    .map((m) => ({
                        value: String(m.user_id),
                        label: m.user?.name ?? `User ${m.user_id}`,
                        hint: m.user?.email,
                    })),
                { value: 'none', label: 'Unlinked' },
            ],
        },
        { key: 'model', title: 'Model', options: models.map((m) => ({ value: m.model_name, label: m.model_name })) },
        {
            key: 'device_id',
            title: 'Device',
            options: devices.map((d) => ({ value: String(d.id), label: d.name, hint: d.hostname })),
        },
        {
            key: 'storage',
            title: 'Storage',
            options: [
                { value: 'database', label: 'Database' },
                { value: 's3', label: 'S3' },
            ],
        },
        // Set by links from analytics; search covers branches, and tools are too many to list.
        {
            key: 'branch',
            title: 'Branch',
            options: current.branch.map((v) => ({ value: v, label: v === 'none' ? 'No branch' : v })),
        },
        {
            key: 'tool',
            title: 'Tool',
            options: current.tool.map((v) => ({ value: v, label: v === 'none' ? 'No tool' : v })),
        },
    ];

    const activeFilterCount =
        facets.reduce((n, f) => n + current[f.key].length, 0) +
        (current.from || current.to ? 1 : 0) +
        (current.search ? 1 : 0);

    const resetFilters = () => {
        setSearch('');
        navigate({
            search: '',
            agent: [],
            project: [],
            team_id: [],
            user_id: [],
            device_id: [],
            branch: [],
            model: [],
            tool: [],
            storage: [],
            from: '',
            to: '',
        });
    };

    return (
        <AppLayout
            title="Sessions"
            subtitle="Coding agent sessions collected across your organization."
            fullWidth
            actions={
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
                            <a href={exportUrl('csv')}>Export as CSV</a>
                        </DropdownMenuItem>
                        <DropdownMenuItem asChild>
                            <a href={exportUrl('json')}>Export as JSON</a>
                        </DropdownMenuItem>
                    </DropdownMenuContent>
                </DropdownMenu>
            }
        >
            <div className="mb-3 flex items-start gap-2">
                <div className="flex flex-1 flex-wrap items-center gap-2">
                    <div className="relative w-full sm:w-64">
                        <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
                        <Input
                            value={search}
                            onChange={(e) => setSearch(e.target.value)}
                            placeholder="Search sessions…"
                            className="h-8 pl-8"
                            aria-label="Search title, repo, branch, model, path or session ID"
                        />
                    </div>
                    {facets
                        .filter((f) => f.options.length > 0)
                        .map((f) => (
                            <DataTableFacetedFilter
                                key={f.key}
                                title={f.title}
                                options={f.options}
                                selected={current[f.key]}
                                onChange={(values) => navigate({ [f.key]: values })}
                            />
                        ))}
                    <DataTableDateRangeFilter
                        title="Last active"
                        from={current.from}
                        to={current.to}
                        onChange={(r) => navigate({ from: r.from, to: r.to })}
                    />
                    {activeFilterCount > 0 && (
                        <Button variant="ghost" size="sm" className="h-8 px-2" onClick={resetFilters}>
                            Reset
                            <X />
                        </Button>
                    )}
                </div>
                <div className="shrink-0">
                    <DataTableViewOptions
                        columns={COLUMNS.map((c) => ({ id: c.id, label: c.label, required: c.required }))}
                        isVisible={columns.isVisible}
                        setColumn={columns.setColumn}
                        reset={columns.reset}
                    />
                </div>
            </div>

            <Card className="gap-0 overflow-hidden py-0">
                {sessions.length === 0 ? (
                    <EmptyState
                        icon={Terminal}
                        title="No sessions found"
                        description={
                            activeFilterCount > 0
                                ? 'No sessions match these filters.'
                                : 'Sessions appear here once a device starts syncing traces.'
                        }
                        action={
                            activeFilterCount > 0 ? (
                                <Button variant="outline" size="sm" onClick={resetFilters}>
                                    Reset filters
                                </Button>
                            ) : undefined
                        }
                    />
                ) : (
                    <Table className="text-[13px]">
                        <TableHeader className="bg-muted/30">
                            <TableRow className="hover:bg-transparent">
                                {visibleColumns.map((c) => (
                                    <TableHead
                                        key={c.id}
                                        className={cn(
                                            'h-9 first:pl-4 last:pr-4',
                                            c.align === 'right' && 'text-right',
                                            c.required && STICKY_HEAD,
                                        )}
                                    >
                                        <DataTableColumnHeader
                                            title={c.label}
                                            sortKey={c.sortKey}
                                            activeSort={sort}
                                            activeDir={dir}
                                            align={c.align === 'right' ? 'right' : 'left'}
                                            onSort={(key, d) => navigate({ sort: key, dir: d })}
                                        />
                                    </TableHead>
                                ))}
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {sessions.map((s) => (
                                <TableRow
                                    key={s.id}
                                    className="group cursor-pointer"
                                    onClick={(e) => {
                                        if (e.metaKey || e.ctrlKey) window.open(`/sessions/${s.id}`, '_blank');
                                        else router.visit(`/sessions/${s.id}`);
                                    }}
                                >
                                    {visibleColumns.map((c) => (
                                        <TableCell
                                            key={c.id}
                                            className={cn(
                                                'h-9 py-0 first:pl-4 last:pr-4',
                                                s.summary && 'h-12',
                                                c.align === 'right' && 'text-right tabular-nums',
                                                c.required && STICKY_CELL,
                                            )}
                                        >
                                            {/* Table cells ignore max-width, so width limits live on a wrapper. */}
                                            {c.className ? (
                                                <div className={cn('truncate', c.className)}>{c.cell(s)}</div>
                                            ) : (
                                                c.cell(s)
                                            )}
                                        </TableCell>
                                    ))}
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                )}
                {pagination.total > 0 && (
                    <div className="border-t">
                        <DataTablePagination
                            page={pagination.page}
                            perPage={pagination.per_page}
                            total={pagination.total}
                            totalPages={pagination.total_pages}
                            onPage={(p) => navigate({ page: p }, true)}
                            onPerPage={(n) => navigate({ per_page: n })}
                        />
                    </div>
                )}
            </Card>
        </AppLayout>
    );
}
