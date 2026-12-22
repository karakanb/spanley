import { CompactSelect, dimensionOptions } from '@/components/analytics/controls';
import { EmptyState } from '@/components/EmptyState';
import { Card, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import {
    type AnalyticsQuery,
    type Dimension,
    DIMENSION_LABELS,
    groupLabel,
    type Matrix,
    METRICS,
    OTHER_KEY,
} from '@/lib/analytics';

export function MatrixCard({
    matrix,
    query,
    onView,
    onDrill,
}: {
    matrix: Matrix;
    query: AnalyticsQuery;
    onView: (patch: Partial<AnalyticsQuery>) => void;
    onDrill: (patch: Partial<AnalyticsQuery>) => void;
}) {
    const { rows: rowDim, cols: colDim, metric: metricId } = query;
    const metric = METRICS[metricId];
    // Leftovers are often the largest cells, so shading them would hide the differences between real groups.
    const isOther = (row: string, col: string) => row === OTHER_KEY || col === OTHER_KEY;
    const max = Math.max(
        0,
        ...matrix.rows.flatMap((r) => Object.entries(r.values).map(([col, v]) => (isOther(r.key, col) ? 0 : v))),
    );

    return (
        <Card className="gap-0 pb-0">
            <CardHeader className="border-b pb-6">
                <CardTitle>
                    {metric.label} by {DIMENSION_LABELS[rowDim].toLowerCase()} and{' '}
                    {DIMENSION_LABELS[colDim].toLowerCase()}
                </CardTitle>
                <CardDescription>Uses the metric chosen above. Select a cell to filter to both.</CardDescription>
                <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-2">
                    <CompactSelect<Dimension>
                        label="Rows"
                        value={rowDim}
                        options={dimensionOptions(colDim)}
                        onChange={(rows) => onView({ rows })}
                    />
                    <CompactSelect<Dimension>
                        label="Columns"
                        value={colDim}
                        options={dimensionOptions(rowDim)}
                        onChange={(cols) => onView({ cols })}
                    />
                </div>
            </CardHeader>
            {matrix.rows.length === 0 ? (
                <EmptyState className="py-16" title="No usage in this period" />
            ) : (
                <Table className="text-[13px]">
                    <TableHeader>
                        <TableRow className="hover:bg-transparent">
                            <TableHead>{DIMENSION_LABELS[rowDim]}</TableHead>
                            {matrix.columns.map((c) => (
                                <TableHead key={c.key} className="max-w-40 truncate text-right" title={c.label}>
                                    {groupLabel(colDim, c)}
                                </TableHead>
                            ))}
                            <TableHead className="text-right text-foreground">Total</TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {matrix.rows.map((row) => (
                            <TableRow key={row.key} className="hover:bg-transparent">
                                <TableCell className="max-w-56 truncate py-2 font-medium" title={row.detail}>
                                    {groupLabel(rowDim, row)}
                                </TableCell>
                                {matrix.columns.map((c) => {
                                    const value = row.values[c.key] ?? 0;
                                    if (value === 0) {
                                        return (
                                            <TableCell key={c.key} className="py-2 text-right text-muted-foreground">
                                                —
                                            </TableCell>
                                        );
                                    }
                                    const text = metric.format(value);
                                    const canFilter = !isOther(row.key, c.key);
                                    const strength = canFilter ? Math.round((value / max) * 45) + 5 : 0;
                                    return (
                                        <TableCell
                                            key={c.key}
                                            className="p-0 text-right tabular-nums"
                                            style={{
                                                backgroundColor: `color-mix(in oklab, var(--chart-1) ${strength}%, transparent)`,
                                            }}
                                        >
                                            {canFilter ? (
                                                <button
                                                    type="button"
                                                    aria-label={`${groupLabel(rowDim, row)}, ${groupLabel(colDim, c)}: ${text}`}
                                                    onClick={() => onDrill({ [rowDim]: row.key, [colDim]: c.key })}
                                                    className="w-full cursor-pointer px-3 py-2 text-right hover:underline"
                                                >
                                                    {text}
                                                </button>
                                            ) : (
                                                <span className="block px-3 py-2">{text}</span>
                                            )}
                                        </TableCell>
                                    );
                                })}
                                <TableCell className="py-2 text-right font-medium tabular-nums">
                                    {metric.format(row.total)}
                                </TableCell>
                            </TableRow>
                        ))}
                    </TableBody>
                </Table>
            )}
        </Card>
    );
}
