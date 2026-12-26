import { Download } from 'lucide-react';
import { AgentLogo } from '@/components/AgentBadge';
import { DataTableColumnHeader } from '@/components/data-table/column-header';
import { EmptyState } from '@/components/EmptyState';
import { Button } from '@/components/ui/button';
import { Card, CardAction, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import {
    type AnalyticsQuery,
    type BreakdownRow,
    change,
    type Dimension,
    DIMENSION_LABELS,
    DIMENSIONS,
    formatChange,
    formatPercent,
    groupLabel,
    toParams,
} from '@/lib/analytics';
import { cn, formatCost, formatNumber, getAgentMeta, SERIES_COLORS } from '@/lib/utils';

interface Column {
    sort: string;
    label: string;
    muted?: boolean;
    cell: (row: BreakdownRow, totalCost: number) => React.ReactNode;
}

const COLUMNS: Column[] = [
    { sort: 'sessions', label: 'Sessions', cell: (r) => formatNumber(r.sessions) },
    { sort: 'members', label: 'Members', cell: (r) => formatNumber(r.members) },
    { sort: 'tool_calls', label: 'Tool calls', cell: (r) => formatNumber(r.tool_calls) },
    { sort: 'tokens', label: 'Tokens', cell: (r) => formatNumber(r.tokens) },
    { sort: 'cache_rate', label: 'Cache hits', muted: true, cell: (r) => formatPercent(r.cache_rate) },
    { sort: 'session_cost', label: 'Per session', muted: true, cell: (r) => formatCost(r.session_cost) },
    { sort: 'cost', label: 'Spend', cell: (r) => formatCost(r.cost_usd) },
];

const MONO: Dimension[] = ['model', 'project', 'branch', 'tool'];

function SpendChange({ row }: { row: BreakdownRow }) {
    if (row.previous_cost_usd <= 0 && row.cost_usd <= 0) return <span className="text-muted-foreground">—</span>;
    const delta = row.cost_usd - row.previous_cost_usd;
    const ratio = change(row.cost_usd, row.previous_cost_usd);
    return (
        <span title={`${formatCost(row.previous_cost_usd)} in the previous period`}>
            {delta < 0 ? '-' : '+'}
            {formatCost(Math.abs(delta))}
            <span className="ml-1.5 inline-block w-14 text-xs text-muted-foreground">
                {ratio === null ? 'new' : formatChange(ratio)}
            </span>
        </span>
    );
}

export function BreakdownCard({
    rows,
    groups,
    totalCost,
    comparable,
    query,
    onView,
    onFilter,
}: {
    rows: BreakdownRow[];
    groups: number;
    totalCost: number;
    comparable: boolean;
    query: AnalyticsQuery;
    onView: (patch: Partial<AnalyticsQuery>) => void;
    onFilter: (dimension: Dimension, key: string) => void;
}) {
    const by = query.by;
    const columns = COLUMNS.filter((c) => c.sort !== 'members' || by !== 'user');
    const onSort = (sort: string, dir: 'asc' | 'desc') => onView({ sort, dir });
    const header = (label: string, sort: string) => (
        <DataTableColumnHeader
            title={label}
            sortKey={sort}
            activeSort={query.sort}
            activeDir={query.dir}
            onSort={onSort}
            align="right"
        />
    );

    return (
        <Card className="gap-0 pb-0">
            <CardHeader className="border-b pb-6">
                <CardTitle>Breakdown</CardTitle>
                <CardDescription>
                    Select a row to filter the page to it.
                    {by === 'tool' && ' Tokens and spend are for the responses that called each tool.'}
                </CardDescription>
                <CardAction>
                    <Button variant="outline" size="sm" asChild>
                        <a href={`/analytics/export?${new URLSearchParams(toParams(query)).toString()}`}>
                            <Download />
                            Export CSV
                        </a>
                    </Button>
                </CardAction>
                <Tabs
                    value={by}
                    onValueChange={(v) => onView({ by: v as Dimension })}
                    className="col-span-full mt-2 overflow-x-auto"
                >
                    <TabsList className="h-8">
                        {DIMENSIONS.map((d) => (
                            <TabsTrigger key={d} value={d} className="px-2.5 text-xs">
                                {DIMENSION_LABELS[d]}
                            </TabsTrigger>
                        ))}
                    </TabsList>
                </Tabs>
            </CardHeader>
            {rows.length === 0 ? (
                <EmptyState className="py-16" title="No usage in this period" />
            ) : (
                <Table className="text-[13px]">
                    <TableHeader>
                        <TableRow className="hover:bg-transparent">
                            <TableHead>{DIMENSION_LABELS[by]}</TableHead>
                            {columns.map((c) => (
                                <TableHead key={c.sort} className="text-right">
                                    {header(c.label, c.sort)}
                                </TableHead>
                            ))}
                            <TableHead className="w-36">Share of spend</TableHead>
                            {comparable && <TableHead className="text-right">{header('Change', 'change')}</TableHead>}
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {rows.map((row) => {
                            const share = totalCost > 0 ? row.cost_usd / totalCost : 0;
                            const name = groupLabel(by, row);
                            return (
                                <TableRow
                                    key={row.key}
                                    className="cursor-pointer"
                                    onClick={() => onFilter(by, row.key)}
                                >
                                    <TableCell className="max-w-72 py-2.5">
                                        <button
                                            type="button"
                                            aria-label={`Filter to ${name}`}
                                            className="flex max-w-full cursor-pointer items-center gap-2 text-left"
                                        >
                                            {by === 'agent' && <AgentLogo agentType={row.key} />}
                                            <span className="min-w-0">
                                                <span
                                                    className={cn(
                                                        'block truncate',
                                                        row.key === 'none' && 'text-muted-foreground',
                                                        row.key !== 'none' && MONO.includes(by)
                                                            ? 'font-mono text-xs'
                                                            : 'font-medium',
                                                    )}
                                                    title={name}
                                                >
                                                    {name}
                                                </span>
                                                {row.detail && (
                                                    <span className="block truncate text-xs text-muted-foreground">
                                                        {row.detail}
                                                    </span>
                                                )}
                                            </span>
                                        </button>
                                    </TableCell>
                                    {columns.map((c) => (
                                        <TableCell
                                            key={c.sort}
                                            className={cn(
                                                'py-2.5 text-right tabular-nums',
                                                c.muted && 'text-muted-foreground',
                                            )}
                                        >
                                            {c.cell(row, totalCost)}
                                        </TableCell>
                                    ))}
                                    <TableCell className="py-2.5">
                                        <div className="flex items-center gap-2">
                                            <div className="h-1.5 w-16 overflow-hidden rounded-full bg-muted">
                                                <div
                                                    className="h-full rounded-full"
                                                    style={{
                                                        width: `${share * 100}%`,
                                                        backgroundColor:
                                                            by === 'agent'
                                                                ? getAgentMeta(row.key).color
                                                                : SERIES_COLORS[0],
                                                    }}
                                                />
                                            </div>
                                            <span className="text-xs text-muted-foreground tabular-nums">
                                                {formatPercent(share)}
                                            </span>
                                        </div>
                                    </TableCell>
                                    {comparable && (
                                        <TableCell className="py-2.5 text-right tabular-nums">
                                            <SpendChange row={row} />
                                        </TableCell>
                                    )}
                                </TableRow>
                            );
                        })}
                    </TableBody>
                </Table>
            )}
            {groups > rows.length && (
                <p className="border-t px-6 py-3 text-xs text-muted-foreground">
                    Showing {rows.length} of {groups.toLocaleString()}. Export CSV for the full list.
                </p>
            )}
        </Card>
    );
}
