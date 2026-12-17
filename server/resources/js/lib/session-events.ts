import * as React from 'react';
import type { TraceEvent } from '@/types';

interface EventsPage {
    events: TraceEvent[];
    next_after: number | null;
    total: number;
    /** On the first page: where every later page starts, so they can load side by side. */
    page_starts?: number[];
}

export interface SessionEventsState {
    events: TraceEvent[];
    /** Event count recorded on the session; loading continues past it if more arrive. */
    total: number;
    done: boolean;
    error: string | null;
    retry: () => void;
}

async function getJSON<T>(url: string, signal?: AbortSignal): Promise<T> {
    const res = await fetch(url, {
        headers: { Accept: 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
        credentials: 'same-origin',
        signal,
    });
    if (!res.ok) throw new Error(`${res.status} ${res.statusText}`.trim());
    return (await res.json()) as T;
}

/** Pages loaded at once. */
const PAGE_CONCURRENCY = 4;
/** While loading, the page re-renders with what has arrived at most this often (each render rebuilds the transcript). */
const PUBLISH_EVERY_MS = 800;

/**
 * Loads every event of a session. The first page says where the others start, so they load a few at a time
 * side by side and are put back in order. What has arrived in order is shown at intervals, so the transcript
 * renders progressively without being rebuilt for every page.
 */
export function useSessionEvents(sessionId: number, expectedTotal: number): SessionEventsState {
    const [attempt, setAttempt] = React.useState(0);
    const [state, setState] = React.useState<Omit<SessionEventsState, 'retry'>>({
        events: [],
        total: expectedTotal,
        done: false,
        error: null,
    });

    React.useEffect(() => {
        const controller = new AbortController();
        const base = `/sessions/${sessionId}/events`;
        setState({ events: [], total: expectedTotal, done: false, error: null });

        let pages: (TraceEvent[] | undefined)[] = [];
        let ready = 0; // pages[0..ready) have arrived
        const loaded: TraceEvent[] = [];
        let total = expectedTotal;
        let lastPublish = 0;
        let timer: ReturnType<typeof setTimeout> | undefined;

        const publish = (done: boolean) => {
            if (controller.signal.aborted) return;
            clearTimeout(timer);
            timer = undefined;
            lastPublish = performance.now();
            setState({ events: loaded.slice(), total: Math.max(total, loaded.length), done, error: null });
        };
        const schedule = () => {
            if (timer !== undefined) return;
            const wait = Math.max(0, PUBLISH_EVERY_MS - (performance.now() - lastPublish));
            timer = setTimeout(() => publish(false), wait);
        };
        const advance = () => {
            let grew = false;
            while (ready < pages.length && pages[ready]) {
                for (const event of pages[ready] as TraceEvent[]) loaded.push(event);
                pages[ready] = undefined;
                ready++;
                grew = true;
            }
            return grew;
        };

        (async () => {
            const first = await getJSON<EventsPage>(`${base}?after=0`, controller.signal);
            total = first.total;
            const starts = first.page_starts ?? [];
            pages = Array.from({ length: Math.max(1, starts.length) });
            pages[0] = first.events;
            advance();
            publish(starts.length <= 1 && first.next_after === null);

            if (starts.length > 1) {
                // Every page but the last is bounded by the next one's start.
                const fetchPage = async (i: number) => {
                    const until = i + 1 < starts.length ? `&until=${starts[i + 1]}` : '';
                    const page = await getJSON<EventsPage>(`${base}?after=${starts[i]}${until}`, controller.signal);
                    total = Math.max(total, page.total);
                    const events = page.events;
                    // An edited event can split a planned range across multiple responses.
                    for (let after = page.next_after; after !== null;) {
                        const more: EventsPage = await getJSON<EventsPage>(
                            `${base}?after=${after}${until}`,
                            controller.signal,
                        );
                        events.push(...more.events);
                        after = more.next_after;
                    }
                    pages[i] = events;
                    if (advance()) schedule();
                };
                let next = 1;
                const worker = async () => {
                    while (next < starts.length) await fetchPage(next++);
                };
                await Promise.all(Array.from({ length: Math.min(PAGE_CONCURRENCY, starts.length - 1) }, worker));
                publish(true);
            } else if (first.next_after !== null) {
                // Events that arrived after the page starts were counted: follow the cursor.
                for (let after: number | null = first.next_after; after !== null;) {
                    const page: EventsPage = await getJSON<EventsPage>(`${base}?after=${after}`, controller.signal);
                    loaded.push(...page.events);
                    total = Math.max(total, page.total);
                    after = page.next_after;
                    if (after === null) publish(true);
                    else schedule();
                }
            }
        })().catch((err: unknown) => {
            clearTimeout(timer);
            if (controller.signal.aborted) return;
            controller.abort();
            setState((s) => ({ ...s, error: err instanceof Error ? err.message : String(err) }));
        });

        return () => {
            clearTimeout(timer);
            controller.abort();
        };
    }, [sessionId, expectedTotal, attempt]);

    const retry = React.useCallback(() => setAttempt((n) => n + 1), []);
    return { ...state, retry };
}

const fullEvents = new Map<string, Promise<TraceEvent>>();

/** Fetches one event with its complete, unclipped payload (deduplicated while in flight). */
export function fetchFullEvent(sessionId: number, eventId: number): Promise<TraceEvent> {
    const key = `${sessionId}:${eventId}`;
    let p = fullEvents.get(key);
    if (!p) {
        p = getJSON<TraceEvent>(`/sessions/${sessionId}/events/${eventId}`);
        const release = () => fullEvents.delete(key);
        void p.then(release, release);
        fullEvents.set(key, p);
    }
    return p;
}

/** Matches the server's suffix on strings shortened for display (spanley.ClipMarker). */
const CLIP_RE = /\n\n\[spanley: clipped (\d+) of (\d+) bytes\]/;

export function clipInfo(text: string | undefined): { shown: number; total: number; text: string } | null {
    if (!text) return null;
    const m = CLIP_RE.exec(text);
    if (!m) return null;
    return { shown: Number(m[1]), total: Number(m[2]), text: text.replace(new RegExp(CLIP_RE.source, 'g'), '\n…') };
}

/** Where the transcript came from, so nested components can fetch full payloads on demand. */
export const SessionSourceContext = React.createContext<{ sessionId: number; agentType: string } | null>(null);
