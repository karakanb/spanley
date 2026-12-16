import * as React from 'react';

/**
 * Windowing for long lists of fixed-height rows inside a scroll container: only the rows in view (plus overscan)
 * are rendered, so sessions with tens of thousands of steps stay responsive.
 */
export function useVirtualRows(count: number, rowHeight: number, overscan = 12) {
    // A callback ref, so the listener attaches whenever the container mounts (it can appear after loading).
    const [el, ref] = React.useState<HTMLDivElement | null>(null);
    const [viewport, setViewport] = React.useState({ top: 0, height: 640 });

    React.useEffect(() => {
        if (!el) return;
        const update = () => setViewport({ top: el.scrollTop, height: el.clientHeight || 640 });
        update();
        el.addEventListener('scroll', update, { passive: true });
        const ro = new ResizeObserver(update);
        ro.observe(el);
        return () => {
            el.removeEventListener('scroll', update);
            ro.disconnect();
        };
    }, [el]);

    const start = Math.max(0, Math.floor(viewport.top / rowHeight) - overscan);
    const end = Math.min(count, Math.ceil((viewport.top + viewport.height) / rowHeight) + overscan);
    const scrollToIndex = React.useCallback(
        (index: number) => {
            if (!el) return;
            const y = index * rowHeight;
            if (y < el.scrollTop || y + rowHeight > el.scrollTop + el.clientHeight)
                el.scrollTop = Math.max(0, y - el.clientHeight / 2);
        },
        [el, rowHeight],
    );
    return { ref, start, end, padTop: start * rowHeight, padBottom: (count - end) * rowHeight, scrollToIndex };
}
