import { Deferred, Link, router } from '@inertiajs/react';
import { Coins, Cpu, Database, HardDrive, Terminal, Users, Wrench, X, Zap } from 'lucide-react';
import * as React from 'react';
import { Bar, BarChart, type BarShapeProps, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { AgentLogo } from '@/components/AgentBadge';
import { BreakdownCard } from '@/components/analytics/BreakdownCard';
import { MatrixCard } from '@/components/analytics/MatrixCard';
import { StackedBar } from '@/components/analytics/StackedBar';
import { StartsCard } from '@/components/analytics/StartsCard';
import { TrendCard } from '@/components/analytics/TrendCard';
import { DataTableDateRangeFilter } from '@/components/data-table/date-range-filter';
import { DataTableFacetedFilter } from '@/components/data-table/faceted-filter';
import { EmptyState } from '@/components/EmptyState';
import { StatCard } from '@/components/StatCard';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { axisProps, ChartContainer, ChartLegend, chartTheme, ChartTooltipContent } from '@/components/ui/chart';
import { Skeleton } from '@/components/ui/skeleton';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import AppLayout from '@/layouts/AppLayout';
import {
    type AnalyticsQuery,
    type BreakdownRow,
    change,
    type Dimension,
    DIMENSION_LABELS,
    DIMENSIONS,
    formatBucket,
    formatChange,
    formatDay,
    formatPercent,
    type Group,
    groupLabel,
    type HourCount,
    type Matrix,
    type Period,
    sessionsHref,
    toList,
    toParams,
    type Totals,
    type Trend,
} from '@/lib/analytics';
import {
    cleanSessionTitle,
    cn,
    formatAxisNumber,
    formatBytes,
    formatCost,
    formatNumber,
    formatRelativeTime,
    SERIES_COLORS,
} from '@/lib/utils';

interface AnalyticsProps {
    query: AnalyticsQuery;
    period: Period;
    options: Record<Dimension, Group[]>;
    summary: {
        current: Totals;
        previous: Totals | null;
        median_session_cost: number;
        p90_session_cost: number;
        org_members: number;
        unassigned_cost_usd: number;
    };
    trend: Trend;
    // The rest arrives just after the page renders.
    tokenMix?: {
        day: string;
        input_tokens: number;
        output_tokens: number;
        cache_read_tokens: number;
        cache_write_tokens: number;
    }[];
    breakdown: { rows: BreakdownRow[]; groups: number };
    matrix?: Matrix;
    starts?: HourCount[];
    topSessions?: {
        id: number;
        title: string;
        agent_type: string;
        project_name: string;
        user_name: string;
        hostname: string;
        tool_calls: number;
        tokens: number;
        cost_usd: number;
        last_activity_at: string;
    }[];
    storage?: { storage_driver: string; event_count: number; raw_bytes: number }[];
}

const TOKEN_SERIES = [
    { key: 'input_tokens', label: 'Input', color: SERIES_COLORS[0] },
    { key: 'output_tokens', label: 'Output', color: SERIES_COLORS[1] },
    { key: 'cache_read_tokens', label: 'Cache read', color: SERIES_COLORS[2] },
    { key: 'cache_write_tokens', label: 'Cache write', color: SERIES_COLORS[3] },
] as const;

const TOKEN_READ = TOKEN_SERIES.map((s) => (p: Record<(typeof s)['key'], number>) => p[s.key]);

const RANGES = [7, 30, 90];

/** Which reports each view setting affects, so changing one chart leaves the rest alone. */
const VIEW_PROPS: Partial<Record<keyof AnalyticsQuery, string[]>> = {
    metric: ['trend', 'matrix'],
    group: ['trend'],
    interval: ['trend', 'tokenMix'],
    by: ['breakdown'],
    sort: ['breakdown'],
    dir: ['breakdown'],
    rows: ['matrix'],
    cols: ['matrix'],
};

function Delta({ current, previous }: { current: number; previous: number | undefined }) {
    if (previous === undefined) return null;
    const ratio = change(current, previous);
    if (ratio === null) return <span>{current > 0 ? 'None in previous period' : 'No change'}</span>;
    return (
        <span>
            <span className="font-medium text-foreground tabular-nums">{formatChange(ratio)}</span> vs previous period
        </span>
    );
}

function Hint({ delta, detail }: { delta: React.ReactNode; detail: React.ReactNode }) {
    return (
        <span className="grid gap-0.5">
            {delta}
            <span>{detail}</span>
        </span>
    );
}

export default function AnalyticsIndex({
    query,
    period,
    options,
    summary,
    trend,
    tokenMix,
    breakdown,
    matrix,
    starts,
    topSessions = [],
    storage = [],
}: AnalyticsProps) {
    const [loading, setLoading] = React.useState(false);

    const visit = (patch: Partial<AnalyticsQuery>, props: { only?: string[]; except?: string[] }) => {
        router.get('/analytics', toParams(query, patch), {
            ...props,
            preserveState: true,
            preserveScroll: true,
            replace: true,
            onStart: () => setLoading(true),
            onFinish: () => setLoading(false),
        });
    };
    const applyFilter = (patch: Partial<AnalyticsQuery>) => visit(patch, { except: ['options'] });
    // Let the server pick an interval that suits the new range.
    const applyRange = (range: { days: number; from: string; to: string }) =>
        applyFilter({ ...range, interval: '' as AnalyticsQuery['interval'] });
    const applyView = (patch: Partial<AnalyticsQuery>) =>
        visit(patch, {
            only: [...new Set((Object.keys(patch) as (keyof AnalyticsQuery)[]).flatMap((k) => VIEW_PROPS[k] ?? []))],
        });
    const filterTo = (dimension: Dimension, key: string) => applyFilter({ [dimension]: key });

    const { current, previous } = summary;
    const activeFilters = DIMENSIONS.filter((d) => query[d]).length;
    const resetFilters = () => applyFilter(Object.fromEntries(DIMENSIONS.map((d) => [d, ''])));

    const range = `${formatDay(period.from)} – ${formatDay(period.to)}`;
    const compared = period.previous_from
        ? `compared with ${formatDay(period.previous_from)} – ${formatDay(period.previous_to)}`
        : 'no comparison, because older data is past your retention period';

    return (
        <AppLayout
            title="Analytics"
            subtitle={`${range}, ${compared}. Days are in UTC.`}
            fullWidth
            actions={
                <>
                    <Tabs
                        value={String(query.days)}
                        onValueChange={(v) => applyRange({ days: Number(v), from: '', to: '' })}
                    >
                        <TabsList className="h-8">
                            {RANGES.map((d) => (
                                <TabsTrigger key={d} value={String(d)} className="px-2.5 text-xs">
                                    {d}d
                                </TabsTrigger>
                            ))}
                        </TabsList>
                    </Tabs>
                    <DataTableDateRangeFilter
                        title="Custom"
                        presets={false}
                        from={query.from}
                        to={query.to}
                        onChange={(r) => applyRange({ days: 0, ...r })}
                    />
                </>
            }
        >
            <div className="mb-4 flex flex-wrap items-center gap-2">
                {DIMENSIONS.map((d) => (
                    <DataTableFacetedFilter
                        key={d}
                        title={DIMENSION_LABELS[d]}
                        options={options[d].map((o) => ({
                            value: o.key,
                            label: o.key === 'none' ? o.label : groupLabel(d, o),
                            hint: o.detail || undefined,
                            icon: d === 'agent' && o.key !== 'none' ? <AgentLogo agentType={o.key} /> : undefined,
                        }))}
                        selected={toList(query[d])}
                        onChange={(values) => applyFilter({ [d]: values.join(',') })}
                    />
                ))}
                {activeFilters > 0 && (
                    <Button variant="ghost" size="sm" className="h-8 px-2" onClick={resetFilters}>
                        Reset
                        <X />
                    </Button>
                )}
                <Button variant="outline" size="sm" className="ml-auto h-8" asChild>
                    <Link href={sessionsHref(query, period)}>
                        <Terminal />
                        View sessions
                    </Link>
                </Button>
            </div>

            <div className={cn('grid gap-4 transition-opacity', loading && 'opacity-60')} aria-busy={loading}>
                <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3 2xl:grid-cols-6">
                    <StatCard
                        label="Estimated spend"
                        icon={Coins}
                        value={formatCost(current.cost_usd)}
                        hint={
                            <Hint
                                delta={<Delta current={current.cost_usd} previous={previous?.cost_usd} />}
                                detail={
                                    summary.unassigned_cost_usd > 0
                                        ? `${formatCost(summary.unassigned_cost_usd)} not assigned to a member`
                                        : 'All assigned to members'
                                }
                            />
                        }
                    />
                    <StatCard
                        label="Sessions"
                        icon={Terminal}
                        value={formatNumber(current.sessions)}
                        hint={
                            <Hint
                                delta={<Delta current={current.sessions} previous={previous?.sessions} />}
                                detail={`Median ${formatCost(summary.median_session_cost)} · p90 ${formatCost(summary.p90_session_cost)}`}
                            />
                        }
                    />
                    <StatCard
                        label="Active members"
                        icon={Users}
                        value={formatNumber(current.members)}
                        hint={
                            <Hint
                                delta={<Delta current={current.members} previous={previous?.members} />}
                                detail={`${formatNumber(summary.org_members)} in the organization`}
                            />
                        }
                    />
                    <StatCard
                        label="Tokens"
                        icon={Cpu}
                        value={formatNumber(current.tokens)}
                        hint={
                            <Hint
                                delta={<Delta current={current.tokens} previous={previous?.tokens} />}
                                detail={`${formatNumber(current.input_tokens)} in · ${formatNumber(current.output_tokens)} out`}
                            />
                        }
                    />
                    <StatCard
                        label="Tool calls"
                        icon={Wrench}
                        value={formatNumber(current.tool_calls)}
                        hint={
                            <Hint
                                delta={<Delta current={current.tool_calls} previous={previous?.tool_calls} />}
                                detail={`${(current.sessions ? current.tool_calls / current.sessions : 0).toFixed(1)} per session`}
                            />
                        }
                    />
                    <StatCard
                        label="Cache hit rate"
                        icon={Zap}
                        value={formatPercent(current.cache_rate)}
                        hint={
                            <Hint
                                delta={
                                    previous && previous.cache_rate > 0 ? (
                                        <span>{formatPercent(previous.cache_rate)} in previous period</span>
                                    ) : null
                                }
                                detail="Input tokens served from cache"
                            />
                        }
                    />
                </div>

                <TrendCard trend={trend} query={query} onView={applyView} onFilter={filterTo} />

                <BreakdownCard
                    rows={breakdown.rows}
                    groups={breakdown.groups}
                    totalCost={current.cost_usd}
                    comparable={!!previous && previous.sessions > 0}
                    query={query}
                    onView={applyView}
                    onFilter={filterTo}
                />

                <Deferred data="matrix" fallback={<Skeleton className="h-96 rounded-xl" />}>
                    {matrix && <MatrixCard matrix={matrix} query={query} onView={applyView} onDrill={applyFilter} />}
                </Deferred>

                <Deferred data={['tokenMix', 'starts']} fallback={<Skeleton className="h-96 rounded-xl" />}>
                    <div className="grid gap-4 lg:grid-cols-2">
                        <Card>
                            <CardHeader>
                                <CardTitle>Token mix</CardTitle>
                                <CardDescription>Input, output, and cache tokens per {query.interval}</CardDescription>
                            </CardHeader>
                            <CardContent className="grid gap-4">
                                {current.tokens > 0 ? (
                                    <>
                                        <ChartContainer className="h-64">
                                            <ResponsiveContainer width="100%" height="100%">
                                                <BarChart
                                                    data={tokenMix}
                                                    margin={{ top: 4, right: 4, left: 0, bottom: 0 }}
                                                >
                                                    <CartesianGrid stroke={chartTheme.grid} vertical={false} />
                                                    <XAxis
                                                        dataKey="day"
                                                        {...axisProps}
                                                        tickFormatter={formatDay}
                                                        minTickGap={24}
                                                    />
                                                    <YAxis {...axisProps} width={52} tickFormatter={formatAxisNumber} />
                                                    <Tooltip
                                                        cursor={{ fill: chartTheme.cursor }}
                                                        content={
                                                            <ChartTooltipContent
                                                                labelFormatter={(v) => formatBucket(v, query.interval)}
                                                                valueFormatter={(v) => formatNumber(Number(v))}
                                                            />
                                                        }
                                                    />
                                                    {TOKEN_SERIES.map((s, i) => (
                                                        <Bar
                                                            key={s.key}
                                                            dataKey={s.key}
                                                            name={s.label}
                                                            stackId="tokens"
                                                            fill={s.color}
                                                            maxBarSize={24}
                                                            shape={(props: BarShapeProps) => (
                                                                <StackedBar {...props} series={i} read={TOKEN_READ} />
                                                            )}
                                                            isAnimationActive={false}
                                                        />
                                                    ))}
                                                </BarChart>
                                            </ResponsiveContainer>
                                        </ChartContainer>
                                        <ChartLegend
                                            items={TOKEN_SERIES.map((s) => ({ label: s.label, color: s.color }))}
                                        />
                                    </>
                                ) : (
                                    <EmptyState className="h-64" title="No token usage in this period" />
                                )}
                            </CardContent>
                        </Card>

                        <StartsCard starts={starts ?? []} />
                    </div>
                </Deferred>

                <Deferred data={['topSessions', 'storage']} fallback={<Skeleton className="h-96 rounded-xl" />}>
                    <Card className="gap-0 pb-0">
                        <CardHeader className="border-b pb-6">
                            <CardTitle>Costliest sessions</CardTitle>
                            <CardDescription>Spend within this period</CardDescription>
                        </CardHeader>
                        {topSessions.length === 0 ? (
                            <EmptyState className="py-16" title="No sessions in this period" />
                        ) : (
                            <Table className="text-[13px]">
                                <TableHeader>
                                    <TableRow className="hover:bg-transparent">
                                        <TableHead>Session</TableHead>
                                        <TableHead>Member</TableHead>
                                        <TableHead>Project</TableHead>
                                        <TableHead className="text-right">Tool calls</TableHead>
                                        <TableHead className="text-right">Tokens</TableHead>
                                        <TableHead className="text-right">Spend</TableHead>
                                        <TableHead className="text-right">Last active</TableHead>
                                    </TableRow>
                                </TableHeader>
                                <TableBody>
                                    {topSessions.map((s) => (
                                        <TableRow key={s.id}>
                                            <TableCell className="max-w-96 py-2.5">
                                                <Link
                                                    href={`/sessions/${s.id}`}
                                                    className="flex items-center gap-2 font-medium hover:underline"
                                                    title={cleanSessionTitle(s.title, 500)}
                                                >
                                                    <AgentLogo agentType={s.agent_type} />
                                                    <span className="truncate">{cleanSessionTitle(s.title)}</span>
                                                </Link>
                                            </TableCell>
                                            <TableCell className="max-w-48 truncate py-2.5">
                                                {s.user_name || (
                                                    <span className="text-muted-foreground">
                                                        Unassigned{s.hostname && ` · ${s.hostname}`}
                                                    </span>
                                                )}
                                            </TableCell>
                                            <TableCell className="max-w-48 truncate py-2.5 font-mono text-xs text-muted-foreground">
                                                {s.project_name || '—'}
                                            </TableCell>
                                            <TableCell className="py-2.5 text-right tabular-nums">
                                                {formatNumber(s.tool_calls)}
                                            </TableCell>
                                            <TableCell className="py-2.5 text-right tabular-nums">
                                                {formatNumber(s.tokens)}
                                            </TableCell>
                                            <TableCell className="py-2.5 text-right tabular-nums">
                                                {formatCost(s.cost_usd)}
                                            </TableCell>
                                            <TableCell className="py-2.5 text-right text-muted-foreground">
                                                {formatRelativeTime(s.last_activity_at)}
                                            </TableCell>
                                        </TableRow>
                                    ))}
                                </TableBody>
                            </Table>
                        )}
                    </Card>

                    {storage.length > 0 && (
                        <Card className="flex-row flex-wrap items-center gap-x-8 gap-y-3 px-6 py-4 text-sm">
                            <span className="font-semibold">Trace storage</span>
                            {storage.map((st) => {
                                const Icon = st.storage_driver === 's3' ? HardDrive : Database;
                                return (
                                    <span key={st.storage_driver} className="inline-flex items-center gap-2">
                                        <Icon className="size-4 text-muted-foreground" />
                                        {st.storage_driver === 's3' ? 'S3 object storage' : 'PostgreSQL'}
                                        <span className="text-muted-foreground tabular-nums">
                                            {formatBytes(st.raw_bytes)} · {formatNumber(st.event_count)} events
                                        </span>
                                    </span>
                                );
                            })}
                        </Card>
                    )}
                </Deferred>
            </div>
        </AppLayout>
    );
}
