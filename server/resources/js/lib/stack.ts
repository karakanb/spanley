/** Space between stacked segments, in pixels, so neighboring colors never touch. */
const GAP = 2;

export interface Segment {
    top: number;
    height: number;
    /** The free end of the bar, which gets rounded corners. */
    last: boolean;
}

/**
 * Lays one stacked bar out on whole pixels, so edges stay sharp and colors don't blend where they meet.
 * Values too small to fill a pixel after the gap get no segment; the tooltip still lists them.
 */
export function stackSegments(values: number[], pixelsPerUnit: number, baseline: number): (Segment | null)[] {
    const segments: (Segment | null)[] = values.map(() => null);
    const base = Math.round(baseline);
    let bottom = base;
    let sum = 0;
    let last = -1;
    values.forEach((value, i) => {
        if (!(value > 0)) return;
        sum += value;
        const top = Math.round(baseline - sum * pixelsPerUnit);
        const height = bottom - top - (last < 0 ? 0 : GAP);
        if (height < 1) return;
        segments[i] = { top, height, last: false };
        bottom = top;
        last = i;
    });
    if (last >= 0) segments[last]!.last = true;
    else if (sum > 0) segments[values.indexOf(Math.max(...values))] = { top: base - 1, height: 1, last: true };
    return segments;
}

/** A rectangle with rounded top corners, square at the bottom. */
export function barPath(x: number, y: number, width: number, height: number, radius: number): string {
    const r = Math.min(radius, height, width / 2);
    return `M${x},${y + height}V${y + r}Q${x},${y} ${x + r},${y}H${x + width - r}Q${x + width},${y} ${x + width},${y + r}V${y + height}Z`;
}
