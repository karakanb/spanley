import {
    Bar,
    BarChart,
    type BarShapeProps,
    CartesianGrid,
    Line,
    LineChart,
    ResponsiveContainer,
    Tooltip,
    XAxis,
    YAxis,
} from 'recharts';
import { CompactSelect, dimensionOptions } from '@/components/analytics/controls';
import { StackedBar } from '@/components/analytics/StackedBar';
import { EmptyState } from '@/components/EmptyState';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { axisProps, ChartContainer, chartTheme, ChartTooltipContent } from '@/components/ui/chart';
import {
    type AnalyticsQuery,
    type Dimension,
    DIMENSION_LABELS,
    formatBucket,
    formatDay,
    groupLabel,
    type Interval,
    type Metric,
    METRICS,
    OTHER_KEY,
    seriesColor,
    type Trend,
} from '@/lib/analytics';
import { SERIES_COLORS } from '@/lib/utils';

type Point = Trend['points'][number];

const INTERVALS: { value: Interval; label: string }[] = [
    { value: 'day', label: 'Day' },
    { value: 'week', label: 'Week' },
    { value: 'month', label: 'Month' },
];

export function TrendCard({
    trend,
    query,
    onView,
    onFilter,
}: {
    trend: Trend;
    query: AnalyticsQuery;
    onView: (patch: Partial<AnalyticsQuery>) => void;
    onFilter: (dimension: Dimension, key: string) => void;
}) {
    const metric = METRICS[query.metric];
    const group = query.group === 'total' ? null : query.group;
    const series = group
        ? trend.series.map((g, i) => ({
              key: g.key,
              name: groupLabel(group, g),
              color: seriesColor(group, g, i),
              read: (p: Point) => p.values[g.key] ?? 0,
          }))
        : [{ key: 'total', name: metric.label, color: SERIES_COLORS[0], read: (p: Point) => p.total }];

    const frame = (
        <>
            <CartesianGrid stroke={chartTheme.grid} vertical={false} />
            <XAxis
                dataKey="day"
                {...axisProps}
                tickFormatter={(v: string) => (query.interval === 'month' ? formatBucket(v, 'month') : formatDay(v))}
                minTickGap={24}
            />
            <YAxis {...axisProps} width={52} tickFormatter={metric.axis} />
            <Tooltip
                cursor={{ fill: chartTheme.cursor, stroke: chartTheme.grid }}
                content={
                    <ChartTooltipContent
                        labelFormatter={(v) => formatBucket(v, query.interval)}
                        valueFormatter={(v) => metric.format(Number(v))}
                        hideZero={!!group}
                        total={group ? (p) => (p as unknown as Point).total : undefined}
                    />
                }
            />
        </>
    );
    const margin = { top: 4, right: 4, left: 0, bottom: 0 };

    return (
        <Card>
            <CardHeader>
                <CardTitle>{metric.label} over time</CardTitle>
                <CardDescription>
                    {group ? `By ${DIMENSION_LABELS[group].toLowerCase()}, largest groups first` : 'All usage combined'}
                </CardDescription>
                <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-2">
                    <CompactSelect<Metric>
                        label="Metric"
                        value={query.metric}
                        options={(Object.keys(METRICS) as Metric[]).map((m) => ({ value: m, label: METRICS[m].label }))}
                        onChange={(value) => onView({ metric: value })}
                    />
                    <CompactSelect<Dimension | 'total'>
                        label="Split by"
                        value={query.group}
                        options={[{ value: 'total', label: 'Nothing' }, ...dimensionOptions()]}
                        onChange={(value) => onView({ group: value })}
                    />
                    <CompactSelect<Interval>
                        label="Per"
                        value={query.interval}
                        options={INTERVALS}
                        onChange={(value) => onView({ interval: value })}
                    />
                </div>
            </CardHeader>
            <CardContent className="grid gap-4">
                {trend.points.some((p) => p.total > 0) ? (
                    <>
                        <ChartContainer className="h-72">
                            <ResponsiveContainer width="100%" height="100%">
                                {trend.additive ? (
                                    <BarChart data={trend.points} margin={margin}>
                                        {frame}
                                        {series.map((s, i) => (
                                            <Bar
                                                key={s.key}
                                                dataKey={s.read}
                                                name={s.name}
                                                stackId="trend"
                                                fill={s.color}
                                                maxBarSize={24}
                                                shape={(props: BarShapeProps) => (
                                                    <StackedBar
                                                        {...props}
                                                        series={i}
                                                        read={series.map((o) => o.read)}
                                                    />
                                                )}
                                                isAnimationActive={false}
                                            />
                                        ))}
                                    </BarChart>
                                ) : (
                                    <LineChart data={trend.points} margin={margin}>
                                        {frame}
                                        {series.map((s) => (
                                            <Line
                                                key={s.key}
                                                dataKey={s.read}
                                                name={s.name}
                                                stroke={s.color}
                                                strokeWidth={2}
                                                dot={trend.points.length === 1}
                                                isAnimationActive={false}
                                            />
                                        ))}
                                    </LineChart>
                                )}
                            </ResponsiveContainer>
                        </ChartContainer>
                        {group && (
                            <div className="flex flex-wrap items-center gap-x-1 gap-y-1 text-xs text-muted-foreground">
                                {series.map((s) => (
                                    <button
                                        key={s.key}
                                        type="button"
                                        disabled={s.key === OTHER_KEY}
                                        title={s.key === OTHER_KEY ? undefined : `Filter to ${s.name}`}
                                        onClick={() => onFilter(group, s.key)}
                                        className="inline-flex max-w-56 cursor-pointer items-center gap-1.5 rounded px-1.5 py-1 hover:bg-accent hover:text-foreground disabled:pointer-events-none"
                                    >
                                        <span
                                            className="size-2 shrink-0 rounded-[2px]"
                                            style={{ backgroundColor: s.color }}
                                        />
                                        <span className="truncate">{s.name}</span>
                                    </button>
                                ))}
                            </div>
                        )}
                        {!trend.additive && group && query.metric !== 'cache_rate' && (
                            <p className="text-xs text-muted-foreground">
                                One session or member can count in several groups, so these lines can add up to more
                                than the total.
                            </p>
                        )}
                    </>
                ) : (
                    <EmptyState className="h-72" title={`No ${metric.label.toLowerCase()} in this period`} />
                )}
            </CardContent>
        </Card>
    );
}
