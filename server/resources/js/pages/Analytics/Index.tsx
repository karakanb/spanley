import { router } from '@inertiajs/react';
import { Coins, Cpu, Database, HardDrive, Terminal, Wrench } from 'lucide-react';
import * as React from 'react';
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { AgentBadge } from '@/components/AgentBadge';
import { EmptyState } from '@/components/EmptyState';
import { StatCard } from '@/components/StatCard';
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { axisProps, ChartContainer, ChartLegend, chartTheme, ChartTooltipContent } from '@/components/ui/chart';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import AppLayout from '@/layouts/AppLayout';
import { formatAxisCost, formatAxisNumber, formatBytes, formatCost, formatNumber, SERIES_COLORS } from '@/lib/utils';

interface AnalyticsProps {
    days: number;
    timeline: {
        day: string;
        sessions: number;
        events: number;
        tool_calls: number;
        input_tokens: number;
        output_tokens: number;
        cache_tokens: number;
        cost_usd: number;
    }[];
    agents: {
        agent_type: string;
        sessions: number;
        events: number;
        tool_calls: number;
        tokens: number;
        cost_usd: number;
        raw_bytes: number;
    }[];
    models: {
        model_name: string;
        sessions: number;
        tokens: number;
        cost_usd: number;
    }[];
    contributors: {
        user_id: number;
        name: string;
        email: string;
        sessions: number;
        events: number;
        tool_calls: number;
        tokens: number;
        cost_usd: number;
    }[];
    topTools: { tool_name: string; calls: number }[];
    topRepos: {
        project_name: string;
        git_repo: string;
        sessions: number;
        events: number;
        tokens: number;
        cost_usd: number;
    }[];
    storageStats: {
        storage_driver: string;
        event_count: number;
        raw_bytes: number;
    }[];
}

type ActivityMetric = 'sessions' | 'tool_calls' | 'cost_usd';

const ACTIVITY_METRICS: Record<
    ActivityMetric,
    { label: string; format: (v: number) => string; axis: (v: number) => string }
> = {
    sessions: { label: 'Sessions', format: (v) => formatNumber(v), axis: formatAxisNumber },
    tool_calls: { label: 'Tool calls', format: (v) => formatNumber(v), axis: formatAxisNumber },
    cost_usd: { label: 'Spend', format: (v) => formatCost(v), axis: formatAxisCost },
};

const TOKEN_SERIES = [
    { key: 'input_tokens', label: 'Input', color: SERIES_COLORS[0] },
    { key: 'output_tokens', label: 'Output', color: SERIES_COLORS[1] },
    { key: 'cache_tokens', label: 'Cache', color: SERIES_COLORS[2] },
] as const;

const RANGES = [7, 30, 90];

const formatDay = (v: string) =>
    new Date(`${v}T00:00:00`).toLocaleDateString(undefined, {
        month: 'short',
        day: 'numeric',
    });

function RankedList({
    items,
}: {
    items: {
        key: string;
        label: React.ReactNode;
        value: number;
        display: React.ReactNode;
    }[];
}) {
    const max = Math.max(1, ...items.map((i) => i.value));
    return (
        <ul className="grid gap-4">
            {items.map((item) => (
                <li key={item.key} className="grid gap-2">
                    <div className="flex items-center justify-between gap-4 text-sm">
                        <span className="min-w-0 truncate">{item.label}</span>
                        <span className="shrink-0 text-muted-foreground tabular-nums">{item.display}</span>
                    </div>
                    <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                        <div
                            className="h-full rounded-full"
                            style={{
                                width: `${(item.value / max) * 100}%`,
                                backgroundColor: SERIES_COLORS[0],
                            }}
                        />
                    </div>
                </li>
            ))}
        </ul>
    );
}

export default function AnalyticsIndex({
    days,
    timeline,
    agents,
    models,
    contributors,
    topTools,
    topRepos,
    storageStats,
}: AnalyticsProps) {
    const [metric, setMetric] = React.useState<ActivityMetric>('sessions');

    const setRange = (nextDays: number) => {
        router.get('/analytics', { days: nextDays }, { preserveState: true, replace: true });
    };

    const totalCost = agents.reduce((acc, a) => acc + a.cost_usd, 0);
    const totalTokens = agents.reduce((acc, a) => acc + a.tokens, 0);
    const totalTools = agents.reduce((acc, a) => acc + a.tool_calls, 0);
    const totalSessions = agents.reduce((acc, a) => acc + a.sessions, 0);
    const totalEvents = agents.reduce((acc, a) => acc + a.events, 0);
    const totalInput = timeline.reduce((acc, t) => acc + t.input_tokens, 0);
    const totalOutput = timeline.reduce((acc, t) => acc + t.output_tokens, 0);
    const totalCache = timeline.reduce((acc, t) => acc + t.cache_tokens, 0);
    const perSession = (n: number) => (totalSessions > 0 ? n / totalSessions : 0);

    const activity = ACTIVITY_METRICS[metric];

    return (
        <AppLayout
            title="Analytics"
            subtitle={`Usage, tokens, and spend over the last ${days} days.`}
            actions={
                <Tabs value={String(days)} onValueChange={(v) => setRange(Number(v))}>
                    <TabsList className="h-8">
                        {RANGES.map((d) => (
                            <TabsTrigger key={d} value={String(d)} className="px-2.5 text-xs">
                                {d}d
                            </TabsTrigger>
                        ))}
                    </TabsList>
                </Tabs>
            }
        >
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                <StatCard
                    label="Sessions"
                    icon={Terminal}
                    value={formatNumber(totalSessions)}
                    hint={`${formatNumber(totalEvents)} events`}
                />
                <StatCard
                    label="Tokens"
                    icon={Cpu}
                    value={formatNumber(totalTokens)}
                    hint={`${formatNumber(totalInput)} in · ${formatNumber(totalOutput)} out · ${formatNumber(totalCache)} cached`}
                />
                <StatCard
                    label="Tool calls"
                    icon={Wrench}
                    value={formatNumber(totalTools)}
                    hint={`${perSession(totalTools).toFixed(1)} per session`}
                />
                <StatCard
                    label="Estimated spend"
                    icon={Coins}
                    value={formatCost(totalCost)}
                    hint={`${formatCost(perSession(totalCost))} per session`}
                />
            </div>

            <div className="mt-4 grid gap-4 lg:grid-cols-2">
                <Card>
                    <CardHeader>
                        <CardTitle>Daily activity</CardTitle>
                        <CardDescription>{activity.label} per day</CardDescription>
                        <CardAction>
                            <Tabs value={metric} onValueChange={(v) => setMetric(v as ActivityMetric)}>
                                <TabsList className="h-8">
                                    {(Object.keys(ACTIVITY_METRICS) as ActivityMetric[]).map((key) => (
                                        <TabsTrigger key={key} value={key} className="px-2.5 text-xs">
                                            {ACTIVITY_METRICS[key].label}
                                        </TabsTrigger>
                                    ))}
                                </TabsList>
                            </Tabs>
                        </CardAction>
                    </CardHeader>
                    <CardContent>
                        {timeline.length > 0 ? (
                            <ChartContainer className="h-64">
                                <ResponsiveContainer width="100%" height="100%">
                                    <BarChart data={timeline} margin={{ top: 4, right: 4, left: 0, bottom: 0 }}>
                                        <CartesianGrid stroke={chartTheme.grid} vertical={false} />
                                        <XAxis dataKey="day" {...axisProps} tickFormatter={formatDay} minTickGap={24} />
                                        <YAxis {...axisProps} width={52} tickFormatter={activity.axis} />
                                        <Tooltip
                                            cursor={{ fill: chartTheme.cursor }}
                                            content={
                                                <ChartTooltipContent
                                                    labelFormatter={formatDay}
                                                    valueFormatter={(v) => activity.format(Number(v))}
                                                />
                                            }
                                        />
                                        <Bar
                                            dataKey={metric}
                                            name={activity.label}
                                            fill={SERIES_COLORS[0]}
                                            radius={[4, 4, 0, 0]}
                                            maxBarSize={32}
                                        />
                                    </BarChart>
                                </ResponsiveContainer>
                            </ChartContainer>
                        ) : (
                            <EmptyState className="h-64" title="No activity in this range" />
                        )}
                    </CardContent>
                </Card>

                <Card>
                    <CardHeader>
                        <CardTitle>Token usage</CardTitle>
                        <CardDescription>Input, output, and cache tokens per day</CardDescription>
                    </CardHeader>
                    <CardContent className="grid gap-4">
                        {timeline.length > 0 ? (
                            <>
                                <ChartContainer className="h-64">
                                    <ResponsiveContainer width="100%" height="100%">
                                        <BarChart data={timeline} margin={{ top: 4, right: 4, left: 0, bottom: 0 }}>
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
                                                        labelFormatter={formatDay}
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
                                                    maxBarSize={32}
                                                    radius={i === TOKEN_SERIES.length - 1 ? [4, 4, 0, 0] : 0}
                                                />
                                            ))}
                                        </BarChart>
                                    </ResponsiveContainer>
                                </ChartContainer>
                                <ChartLegend
                                    items={TOKEN_SERIES.map((s) => ({
                                        label: s.label,
                                        color: s.color,
                                    }))}
                                />
                            </>
                        ) : (
                            <EmptyState className="h-64" title="No token usage in this range" />
                        )}
                    </CardContent>
                </Card>
            </div>

            <Card className="mt-4 gap-0 pb-0">
                <CardHeader className="border-b pb-6">
                    <CardTitle>Agents</CardTitle>
                    <CardDescription>Usage by coding agent</CardDescription>
                </CardHeader>
                {agents.length === 0 ? (
                    <EmptyState className="py-16" title="No agent activity yet" />
                ) : (
                    <Table>
                        <TableHeader>
                            <TableRow className="hover:bg-transparent">
                                <TableHead>Agent</TableHead>
                                <TableHead className="text-right">Sessions</TableHead>
                                <TableHead className="text-right">Events</TableHead>
                                <TableHead className="text-right">Tool calls</TableHead>
                                <TableHead className="text-right">Tokens</TableHead>
                                <TableHead className="text-right">Raw size</TableHead>
                                <TableHead className="text-right">Cost</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {agents.map((a) => (
                                <TableRow key={a.agent_type}>
                                    <TableCell>
                                        <AgentBadge agentType={a.agent_type} />
                                    </TableCell>
                                    <TableCell className="text-right tabular-nums">
                                        {formatNumber(a.sessions)}
                                    </TableCell>
                                    <TableCell className="text-right tabular-nums">{formatNumber(a.events)}</TableCell>
                                    <TableCell className="text-right tabular-nums">
                                        {formatNumber(a.tool_calls)}
                                    </TableCell>
                                    <TableCell className="text-right tabular-nums">{formatNumber(a.tokens)}</TableCell>
                                    <TableCell className="text-right text-muted-foreground tabular-nums">
                                        {formatBytes(a.raw_bytes)}
                                    </TableCell>
                                    <TableCell className="text-right tabular-nums">{formatCost(a.cost_usd)}</TableCell>
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                )}
            </Card>

            <div className="mt-4 grid gap-4 lg:grid-cols-2">
                <Card className="gap-0 pb-0">
                    <CardHeader className="border-b pb-6">
                        <CardTitle>Top contributors</CardTitle>
                        <CardDescription>Members with the most agent usage</CardDescription>
                    </CardHeader>
                    {contributors.length === 0 ? (
                        <EmptyState className="py-16" title="No contributors yet" />
                    ) : (
                        <Table>
                            <TableHeader>
                                <TableRow className="hover:bg-transparent">
                                    <TableHead>Member</TableHead>
                                    <TableHead className="text-right">Sessions</TableHead>
                                    <TableHead className="text-right">Tool calls</TableHead>
                                    <TableHead className="text-right">Tokens</TableHead>
                                    <TableHead className="text-right">Cost</TableHead>
                                </TableRow>
                            </TableHeader>
                            <TableBody>
                                {contributors.map((c) => (
                                    <TableRow key={c.user_id}>
                                        <TableCell className="max-w-56">
                                            <div className="truncate font-medium">{c.name}</div>
                                            <div className="truncate text-xs text-muted-foreground">{c.email}</div>
                                        </TableCell>
                                        <TableCell className="text-right tabular-nums">
                                            {formatNumber(c.sessions)}
                                        </TableCell>
                                        <TableCell className="text-right tabular-nums">
                                            {formatNumber(c.tool_calls)}
                                        </TableCell>
                                        <TableCell className="text-right tabular-nums">
                                            {formatNumber(c.tokens)}
                                        </TableCell>
                                        <TableCell className="text-right tabular-nums">
                                            {formatCost(c.cost_usd)}
                                        </TableCell>
                                    </TableRow>
                                ))}
                            </TableBody>
                        </Table>
                    )}
                </Card>

                <Card className="gap-0 pb-0">
                    <CardHeader className="border-b pb-6">
                        <CardTitle>Top repositories</CardTitle>
                        <CardDescription>Projects with the most agent sessions</CardDescription>
                    </CardHeader>
                    {topRepos.length === 0 ? (
                        <EmptyState className="py-16" title="No repositories yet" />
                    ) : (
                        <Table>
                            <TableHeader>
                                <TableRow className="hover:bg-transparent">
                                    <TableHead>Project</TableHead>
                                    <TableHead className="text-right">Sessions</TableHead>
                                    <TableHead className="text-right">Events</TableHead>
                                    <TableHead className="text-right">Tokens</TableHead>
                                    <TableHead className="text-right">Cost</TableHead>
                                </TableRow>
                            </TableHeader>
                            <TableBody>
                                {topRepos.map((r) => (
                                    <TableRow key={r.project_name}>
                                        <TableCell className="max-w-56">
                                            <div className="truncate font-mono text-xs">{r.project_name}</div>
                                            {r.git_repo && (
                                                <div className="truncate font-mono text-xs text-muted-foreground">
                                                    {r.git_repo}
                                                </div>
                                            )}
                                        </TableCell>
                                        <TableCell className="text-right tabular-nums">
                                            {formatNumber(r.sessions)}
                                        </TableCell>
                                        <TableCell className="text-right tabular-nums">
                                            {formatNumber(r.events)}
                                        </TableCell>
                                        <TableCell className="text-right tabular-nums">
                                            {formatNumber(r.tokens)}
                                        </TableCell>
                                        <TableCell className="text-right tabular-nums">
                                            {formatCost(r.cost_usd)}
                                        </TableCell>
                                    </TableRow>
                                ))}
                            </TableBody>
                        </Table>
                    )}
                </Card>
            </div>

            <div className="mt-4 grid gap-4 lg:grid-cols-3">
                <Card>
                    <CardHeader>
                        <CardTitle>Models</CardTitle>
                        <CardDescription>Tokens and spend by model</CardDescription>
                    </CardHeader>
                    <CardContent>
                        {models.length === 0 ? (
                            <EmptyState className="py-10" title="No model usage yet" />
                        ) : (
                            <RankedList
                                items={models.map((m) => ({
                                    key: m.model_name,
                                    label: <span className="font-mono text-xs">{m.model_name}</span>,
                                    value: m.tokens,
                                    display: (
                                        <>
                                            {formatNumber(m.tokens)}
                                            <span className="ml-2 text-xs">{formatCost(m.cost_usd)}</span>
                                        </>
                                    ),
                                }))}
                            />
                        )}
                    </CardContent>
                </Card>

                <Card>
                    <CardHeader>
                        <CardTitle>Tools</CardTitle>
                        <CardDescription>Most frequent tool calls</CardDescription>
                    </CardHeader>
                    <CardContent>
                        {topTools.length === 0 ? (
                            <EmptyState className="py-10" title="No tool calls yet" />
                        ) : (
                            <RankedList
                                items={topTools.map((t) => ({
                                    key: t.tool_name,
                                    label: <span className="font-mono text-xs">{t.tool_name}</span>,
                                    value: t.calls,
                                    display: formatNumber(t.calls),
                                }))}
                            />
                        )}
                    </CardContent>
                </Card>

                <Card className="gap-0 pb-2">
                    <CardHeader className="border-b pb-6">
                        <CardTitle>Storage</CardTitle>
                        <CardDescription>Raw trace data by storage backend</CardDescription>
                    </CardHeader>
                    {storageStats.length === 0 ? (
                        <EmptyState className="py-10" title="No stored events yet" />
                    ) : (
                        <ul className="divide-y">
                            {storageStats.map((st) => {
                                const Icon = st.storage_driver === 's3' ? HardDrive : Database;
                                return (
                                    <li
                                        key={st.storage_driver}
                                        className="flex items-center justify-between gap-4 px-6 py-3 text-sm"
                                    >
                                        <div className="flex min-w-0 items-center gap-3">
                                            <Icon className="size-4 shrink-0 text-muted-foreground" />
                                            <div className="min-w-0">
                                                <div className="truncate font-medium">
                                                    {st.storage_driver === 's3' ? 'S3 object storage' : 'PostgreSQL'}
                                                </div>
                                                <div className="text-xs text-muted-foreground tabular-nums">
                                                    {formatNumber(st.event_count)} events
                                                </div>
                                            </div>
                                        </div>
                                        <span className="shrink-0 tabular-nums">{formatBytes(st.raw_bytes)}</span>
                                    </li>
                                );
                            })}
                        </ul>
                    )}
                </Card>
            </div>
        </AppLayout>
    );
}
