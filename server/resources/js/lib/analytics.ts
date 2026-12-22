import { formatAxisCost, formatAxisNumber, formatCost, formatNumber, getAgentMeta, SERIES_COLORS } from '@/lib/utils';

export const DIMENSIONS = ['team', 'user', 'agent', 'model', 'project', 'branch', 'device', 'tool'] as const;
export type Dimension = (typeof DIMENSIONS)[number];
export type Metric = 'cost' | 'tokens' | 'sessions' | 'members' | 'tool_calls' | 'events' | 'cache_rate';
export type Interval = 'day' | 'week' | 'month';

export const DIMENSION_LABELS: Record<Dimension, string> = {
    team: 'Team',
    user: 'Member',
    agent: 'Agent',
    model: 'Model',
    project: 'Project',
    branch: 'Branch',
    device: 'Device',
    tool: 'Tool',
};

const percent = (v: number) => `${(v * 100).toFixed(1)}%`;

export const METRICS: Record<Metric, { label: string; format: (v: number) => string; axis: (v: number) => string }> = {
    cost: { label: 'Spend', format: formatCost, axis: formatAxisCost },
    tokens: { label: 'Tokens', format: formatNumber, axis: formatAxisNumber },
    sessions: { label: 'Sessions', format: formatNumber, axis: formatAxisNumber },
    members: { label: 'Active members', format: formatNumber, axis: formatAxisNumber },
    tool_calls: { label: 'Tool calls', format: formatNumber, axis: formatAxisNumber },
    events: { label: 'Events', format: formatNumber, axis: formatAxisNumber },
    cache_rate: { label: 'Cache hit rate', format: percent, axis: (v) => `${Math.round(v * 100)}%` },
};

export const formatPercent = percent;

export type AnalyticsQuery = Record<Dimension, string> & {
    days: number;
    from: string;
    to: string;
    metric: Metric;
    group: Dimension | 'total';
    interval: Interval;
    by: Dimension;
    sort: string;
    dir: 'asc' | 'desc';
    rows: Dimension;
    cols: Dimension;
};

export interface Period {
    from: string;
    to: string;
    previous_from: string;
    previous_to: string;
}

export interface Group {
    key: string;
    label: string;
    detail: string;
}

export interface Totals {
    sessions: number;
    members: number;
    events: number;
    tool_calls: number;
    input_tokens: number;
    output_tokens: number;
    cache_read_tokens: number;
    cache_write_tokens: number;
    tokens: number;
    cost_usd: number;
    cache_rate: number;
    session_cost: number;
}

export interface Trend {
    series: Group[];
    points: { day: string; total: number; values: Record<string, number> }[];
    additive: boolean;
}

export type BreakdownRow = Group & Totals & { previous_cost_usd: number };

export interface Matrix {
    columns: Group[];
    rows: (Group & { total: number; values: Record<string, number> })[];
    total: number;
}

export interface HourCount {
    weekday: number;
    hour: number;
    sessions: number;
}

/** The key the server gives everything outside a chart's largest groups. It can't be filtered on. */
export const OTHER_KEY = '__other__';

export const toList = (v: string) => v.split(',').filter((x) => x && x !== 'all');

/** URL parameters for a query, leaving out empty values so links stay short. */
export function toParams(query: AnalyticsQuery, patch: Partial<AnalyticsQuery> = {}): Record<string, string> {
    const next = { ...query, ...patch };
    const params: Record<string, string> = {};
    for (const [key, value] of Object.entries(next)) {
        if (value) params[key] = String(value);
    }
    return params;
}

/** The sessions list narrowed to what the analytics page is showing. */
export function sessionsHref(query: AnalyticsQuery, period: Period, patch: Partial<AnalyticsQuery> = {}): string {
    const q = { ...query, ...patch };
    const params = new URLSearchParams();
    const set = (key: string, value: string) => value && params.set(key, value);
    set('team_id', q.team);
    set('user_id', q.user);
    set('device_id', q.device);
    set('agent', q.agent);
    set('model', q.model);
    set('project', q.project);
    set('branch', q.branch);
    set('tool', q.tool);
    params.set('from', period.from);
    set('to', q.to);
    return `/sessions?${params.toString()}`;
}

/** What people call a group. Agents are named in the app, everything else by the server. */
export function groupLabel(dimension: Dimension, group: Group): string {
    return dimension === 'agent' ? getAgentMeta(group.key).label : group.label;
}

/** Agents keep their own color everywhere; other groups take the palette in order of size. */
export function seriesColor(dimension: Dimension, group: Group, index: number): string {
    if (group.key === OTHER_KEY) return 'oklch(0.45 0 0)';
    return dimension === 'agent' ? getAgentMeta(group.key).color : SERIES_COLORS[index % SERIES_COLORS.length];
}

/** Relative change, or null when there is nothing to compare with. */
export function change(current: number, previous: number): number | null {
    return previous > 0 ? (current - previous) / previous : null;
}

export function formatChange(ratio: number): string {
    const pct = ratio * 100;
    const digits = Math.abs(pct) < 10 ? 1 : 0;
    return `${pct > 0 ? '+' : ''}${pct.toFixed(digits)}%`;
}

/** Lays UTC hour counts out as weekday rows (Monday first) of 24 hours in the viewer's time zone. */
export function toLocalWeek(counts: HourCount[], offsetMinutes: number): number[][] {
    const grid = Array.from({ length: 7 }, () => Array.from({ length: 24 }, () => 0));
    const shift = Math.round(-offsetMinutes / 60);
    for (const { weekday, hour, sessions } of counts) {
        const slot = ((weekday - 1) * 24 + hour + shift + 168) % 168;
        grid[Math.floor(slot / 24)][slot % 24] += sessions;
    }
    return grid;
}

const day = (v: string, options: Intl.DateTimeFormatOptions) =>
    new Date(`${v}T00:00:00`).toLocaleDateString(undefined, options);

export const formatDay = (v: string) => day(v, { month: 'short', day: 'numeric' });

export function formatBucket(v: string, interval: Interval): string {
    if (interval === 'month') return day(v, { month: 'short', year: 'numeric' });
    return interval === 'week' ? `Week of ${formatDay(v)}` : formatDay(v);
}
