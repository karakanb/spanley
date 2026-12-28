import { Link } from '@inertiajs/react';
import { ArrowRight, Coins, Cpu, Laptop, Terminal } from 'lucide-react';
import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { AgentBadge, AgentLogo } from '@/components/AgentBadge';
import { CodeBlock, CopyButton } from '@/components/CopyButton';
import { EmptyState } from '@/components/EmptyState';
import { StatCard } from '@/components/StatCard';
import { Button } from '@/components/ui/button';
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { axisProps, ChartContainer, chartTheme, ChartTooltipContent } from '@/components/ui/chart';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import AppLayout from '@/layouts/AppLayout';
import {
    formatAxisNumber,
    formatBytes,
    formatCost,
    formatNumber,
    formatRelativeTime,
    getAgentMeta,
    sessionTitle,
} from '@/lib/utils';
import type { TraceSession } from '@/types';

interface DashboardProps {
    kpi: {
        total_sessions: number;
        total_events: number;
        total_tokens: number;
        input_tokens: number;
        output_tokens: number;
        cache_tokens: number;
        tool_calls: number;
        total_bytes: number;
        total_cost_usd: number;
    };
    activeDevices: number;
    onlineDevices: number;
    memberCount: number;
    dailyActivity: { day: string; sessions: number; events: number; tokens: number; cost_usd: number }[];
    agentBreakdown: { agent_type: string; sessions: number; events: number; tokens: number; cost_usd: number }[];
    topProjects: { project_name: string; sessions: number; events: number; tokens: number; cost_usd: number }[];
    recentSessions: TraceSession[];
    appUrl: string;
}

const formatDay = (v: string) =>
    new Date(`${v}T00:00:00`).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });

export default function Dashboard({
    kpi,
    activeDevices,
    onlineDevices,
    memberCount,
    dailyActivity,
    agentBreakdown,
    topProjects,
    recentSessions,
    appUrl,
}: DashboardProps) {
    const loginCmd = `spanley login --server ${appUrl}`;
    const totalAgentSessions = Math.max(
        1,
        agentBreakdown.reduce((sum, a) => sum + a.sessions, 0),
    );

    return (
        <AppLayout
            title="Overview"
            subtitle="Coding agent activity across your organization."
            actions={
                <>
                    <CopyButton value={loginCmd} label="Copy login command" variant="outline" />
                    <Button asChild size="sm">
                        <Link href="/devices">
                            <Laptop />
                            Connect device
                        </Link>
                    </Button>
                </>
            }
        >
            <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                <StatCard
                    label="Sessions"
                    icon={Terminal}
                    value={formatNumber(kpi.total_sessions)}
                    hint={`${formatNumber(kpi.total_events)} events · ${formatBytes(kpi.total_bytes)}`}
                />
                <StatCard
                    label="Tokens"
                    icon={Cpu}
                    value={formatNumber(kpi.total_tokens)}
                    hint={`${formatNumber(kpi.cache_tokens)} cached · ${formatNumber(kpi.tool_calls)} tool calls`}
                />
                <StatCard
                    label="Estimated spend"
                    icon={Coins}
                    value={formatCost(kpi.total_cost_usd)}
                    hint={`${formatNumber(kpi.input_tokens)} in · ${formatNumber(kpi.output_tokens)} out`}
                />
                <StatCard
                    label="Devices"
                    icon={Laptop}
                    value={activeDevices}
                    hint={
                        <span className="inline-flex items-center gap-1.5">
                            <span className="size-1.5 rounded-full bg-success" />
                            {onlineDevices} online · {memberCount} members
                        </span>
                    }
                />
            </div>

            <div className="mt-4 grid gap-4 lg:grid-cols-3">
                <Card className="lg:col-span-2">
                    <CardHeader>
                        <CardTitle>Trace events</CardTitle>
                        <CardDescription>Daily events ingested, last 14 days</CardDescription>
                        <CardAction>
                            <Button asChild variant="ghost" size="sm" className="text-muted-foreground">
                                <Link href="/analytics">
                                    Analytics
                                    <ArrowRight />
                                </Link>
                            </Button>
                        </CardAction>
                    </CardHeader>
                    <CardContent>
                        {dailyActivity.length > 0 ? (
                            <ChartContainer className="h-64">
                                <ResponsiveContainer width="100%" height="100%">
                                    <AreaChart data={dailyActivity} margin={{ top: 4, right: 4, left: 0, bottom: 0 }}>
                                        <defs>
                                            <linearGradient id="eventsFill" x1="0" y1="0" x2="0" y2="1">
                                                <stop offset="0%" stopColor="var(--chart-1)" stopOpacity={0.25} />
                                                <stop offset="100%" stopColor="var(--chart-1)" stopOpacity={0} />
                                            </linearGradient>
                                        </defs>
                                        <CartesianGrid stroke={chartTheme.grid} vertical={false} />
                                        <XAxis dataKey="day" {...axisProps} tickFormatter={formatDay} minTickGap={24} />
                                        <YAxis {...axisProps} width={44} tickFormatter={formatAxisNumber} />
                                        <Tooltip
                                            cursor={{ stroke: chartTheme.axis, strokeWidth: 1, strokeDasharray: '3 3' }}
                                            content={<ChartTooltipContent labelFormatter={formatDay} />}
                                        />
                                        <Area
                                            type="monotone"
                                            dataKey="events"
                                            name="Events"
                                            stroke="var(--chart-1)"
                                            strokeWidth={2}
                                            fill="url(#eventsFill)"
                                            activeDot={{ r: 4, strokeWidth: 2, stroke: 'var(--card)' }}
                                        />
                                    </AreaChart>
                                </ResponsiveContainer>
                            </ChartContainer>
                        ) : (
                            <EmptyState
                                className="h-64"
                                title="No activity yet"
                                description="Connect a device to start streaming traces."
                            />
                        )}
                    </CardContent>
                </Card>

                <Card>
                    <CardHeader>
                        <CardTitle>Agents</CardTitle>
                        <CardDescription>Share of sessions by agent</CardDescription>
                    </CardHeader>
                    <CardContent>
                        {agentBreakdown.length === 0 ? (
                            <EmptyState className="py-16" title="No traces yet" />
                        ) : (
                            <ul className="grid gap-4">
                                {agentBreakdown.map((item) => {
                                    const meta = getAgentMeta(item.agent_type);
                                    const pct = (item.sessions / totalAgentSessions) * 100;
                                    return (
                                        <li key={item.agent_type} className="grid gap-2">
                                            <div className="flex items-center justify-between text-sm">
                                                <span className="flex items-center gap-2">
                                                    <AgentLogo agentType={item.agent_type} />
                                                    {meta.label}
                                                </span>
                                                <span className="text-muted-foreground tabular-nums">
                                                    {formatNumber(item.sessions)}
                                                    <span className="ml-2 text-xs">{pct.toFixed(0)}%</span>
                                                </span>
                                            </div>
                                            <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
                                                <div
                                                    className="h-full rounded-full"
                                                    style={{ width: `${pct}%`, backgroundColor: meta.color }}
                                                />
                                            </div>
                                        </li>
                                    );
                                })}
                            </ul>
                        )}
                    </CardContent>
                </Card>
            </div>

            <div className="mt-4 grid gap-4 lg:grid-cols-3">
                <Card className="gap-0 pb-0 lg:col-span-2">
                    <CardHeader className="border-b pb-6">
                        <CardTitle>Recent sessions</CardTitle>
                        <CardDescription>Latest activity from connected devices</CardDescription>
                        <CardAction>
                            <Button asChild variant="outline" size="sm">
                                <Link href="/sessions">View all</Link>
                            </Button>
                        </CardAction>
                    </CardHeader>
                    {recentSessions.length === 0 ? (
                        <div className="p-6">
                            <EmptyState
                                icon={Terminal}
                                title="No sessions collected"
                                description="Run the login command on a workstation to begin streaming traces."
                                action={<CodeBlock code={loginCmd} className="text-left" />}
                            />
                        </div>
                    ) : (
                        <Table>
                            <TableHeader>
                                <TableRow className="hover:bg-transparent">
                                    <TableHead>Session</TableHead>
                                    <TableHead>Agent</TableHead>
                                    <TableHead>Contributor</TableHead>
                                    <TableHead className="text-right">Cost</TableHead>
                                    <TableHead className="text-right">Last active</TableHead>
                                </TableRow>
                            </TableHeader>
                            <TableBody>
                                {recentSessions.map((s) => (
                                    <TableRow key={s.id}>
                                        <TableCell className="max-w-72">
                                            <Link
                                                href={`/sessions/${s.id}`}
                                                className="block truncate font-medium hover:underline"
                                            >
                                                {sessionTitle(s)}
                                            </Link>
                                            <span className="block truncate text-xs text-muted-foreground">
                                                {s.project_name || 'No project'}
                                                {s.git_branch && ` · ${s.git_branch}`}
                                            </span>
                                        </TableCell>
                                        <TableCell>
                                            <AgentBadge agentType={s.agent_type} />
                                        </TableCell>
                                        <TableCell>
                                            <div className="text-sm">{s.user?.name || 'Unlinked'}</div>
                                            <div className="text-xs text-muted-foreground">
                                                {s.device?.hostname || '—'}
                                            </div>
                                        </TableCell>
                                        <TableCell className="text-right tabular-nums">
                                            {formatCost(s.estimated_cost_usd)}
                                        </TableCell>
                                        <TableCell className="text-right text-muted-foreground">
                                            {formatRelativeTime(s.last_activity_at)}
                                        </TableCell>
                                    </TableRow>
                                ))}
                            </TableBody>
                        </Table>
                    )}
                </Card>

                <Card className="gap-0 pb-2">
                    <CardHeader className="border-b pb-6">
                        <CardTitle>Top projects</CardTitle>
                        <CardDescription>By session count</CardDescription>
                    </CardHeader>
                    {topProjects.length === 0 ? (
                        <EmptyState className="py-16" title="No projects yet" />
                    ) : (
                        <ul className="divide-y">
                            {topProjects.slice(0, 6).map((p) => (
                                <li key={p.project_name}>
                                    <Link
                                        href={`/sessions?project=${encodeURIComponent(p.project_name)}`}
                                        className="flex items-center justify-between gap-4 px-6 py-3 text-sm transition-colors hover:bg-muted/40"
                                    >
                                        <span className="truncate font-mono text-xs">{p.project_name}</span>
                                        <span className="shrink-0 text-muted-foreground tabular-nums">
                                            {formatNumber(p.sessions)}
                                        </span>
                                    </Link>
                                </li>
                            ))}
                        </ul>
                    )}
                </Card>
            </div>
        </AppLayout>
    );
}
