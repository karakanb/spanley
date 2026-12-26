import type { BarShapeProps } from 'recharts';
import { barPath, stackSegments } from '@/lib/stack';

/** One series' part of a stacked bar. Recharts gives each part its own box; the layout needs the whole stack. */
export function StackedBar<P>({
    x,
    y,
    width,
    height,
    fill,
    payload,
    series,
    read,
}: BarShapeProps & {
    /** This part's position in the stack, counted from the bottom. */
    series: number;
    /** Reads every part's value, from the bottom up. */
    read: ((point: P) => number)[];
}) {
    const values = read.map((r) => r(payload as P));
    if (!(values[series] > 0) || !(height > 0)) return null;
    const scale = height / values[series];
    const below = values.slice(0, series).reduce((a, b) => a + b, 0);
    const segment = stackSegments(values, scale, y + height + below * scale)[series];
    if (!segment) return null;
    const left = Math.round(x);
    return (
        <path
            d={barPath(left, segment.top, Math.round(x + width) - left, segment.height, segment.last ? 3 : 0)}
            fill={fill}
        />
    );
}
