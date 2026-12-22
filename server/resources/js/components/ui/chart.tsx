import * as React from 'react';
import { cn } from '@/lib/utils';

/** Shared recharts styling so every chart reads as one system. */
export const chartTheme = {
    grid: 'oklch(1 0 0 / 7%)',
    axis: 'oklch(0.708 0 0)',
    cursor: 'oklch(1 0 0 / 5%)',
    tick: { fontSize: 11, fill: 'oklch(0.708 0 0)' },
} as const;

export const axisProps = {
    tickLine: false,
    axisLine: false,
    tick: chartTheme.tick,
    tickMargin: 8,
} as const;

export function ChartContainer({ className, ...props }: React.ComponentProps<'div'>) {
    return (
        <div
            data-slot="chart"
            className={cn(
                'w-full text-xs [&_.recharts-surface]:outline-hidden [&_.recharts-wrapper]:outline-hidden [&_.recharts-layer]:outline-hidden',
                className,
            )}
            {...props}
        />
    );
}

interface TooltipEntry {
    name?: string | number;
    value?: number | string | (number | string)[];
    color?: string;
    dataKey?: string | number | ((obj: unknown) => unknown);
    payload?: Record<string, unknown>;
}

/** Content for recharts <Tooltip content={...} />. Values stay in text ink; color marks carry identity. */
export function ChartTooltipContent({
    active,
    payload,
    label,
    labelFormatter,
    valueFormatter = (v) => (typeof v === 'number' ? v.toLocaleString() : String(v)),
    hideZero = false,
    total,
}: {
    active?: boolean;
    payload?: readonly TooltipEntry[];
    label?: string | number;
    labelFormatter?: (label: string) => React.ReactNode;
    valueFormatter?: (value: number | string, name: string) => React.ReactNode;
    /** Leave out series with nothing at this point, for charts with many series. */
    hideZero?: boolean;
    /** Reads the point's total, shown under the series. */
    total?: (point: Record<string, unknown>) => number;
}) {
    if (!active || !payload || payload.length === 0) return null;
    const items = hideZero ? payload.filter((item) => Number(item.value) !== 0) : payload;
    const point = payload[0].payload;
    const title = label === undefined ? null : labelFormatter ? labelFormatter(String(label)) : String(label);
    return (
        <div className="min-w-36 rounded-lg border bg-popover px-2.5 py-2 text-xs shadow-xl">
            {title !== null && <div className="mb-1.5 font-medium text-foreground">{title}</div>}
            <div className="grid gap-1">
                {items.map((item, i) => {
                    const raw = Array.isArray(item.value) ? item.value[0] : item.value;
                    const name = String(item.name ?? item.dataKey ?? '');
                    const fill = (item.payload?.fill as string | undefined) ?? item.color;
                    return (
                        <div key={`${name}-${i}`} className="flex items-center gap-2">
                            <span className="size-2 shrink-0 rounded-[2px]" style={{ backgroundColor: fill }} />
                            <span className="text-muted-foreground">{name}</span>
                            <span className="ml-auto pl-3 font-mono font-medium text-foreground tabular-nums">
                                {raw === undefined ? '—' : valueFormatter(raw, name)}
                            </span>
                        </div>
                    );
                })}
            </div>
            {total && point && (
                <div className="mt-1.5 flex justify-between border-t pt-1.5 text-muted-foreground">
                    Total
                    <span className="pl-3 font-mono font-medium text-foreground tabular-nums">
                        {valueFormatter(total(point), 'Total')}
                    </span>
                </div>
            )}
        </div>
    );
}

export function ChartLegend({ items, className }: { items: { label: string; color: string }[]; className?: string }) {
    return (
        <div className={cn('flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground', className)}>
            {items.map((item) => (
                <span key={item.label} className="inline-flex items-center gap-1.5">
                    <span className="size-2 rounded-[2px]" style={{ backgroundColor: item.color }} />
                    {item.label}
                </span>
            ))}
        </div>
    );
}
