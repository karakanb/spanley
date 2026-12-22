import { describe, expect, it } from 'vitest';
import { type AnalyticsQuery, change, formatChange, sessionsHref, toLocalWeek, toParams } from './analytics';

const query: AnalyticsQuery = {
    days: 30,
    from: '',
    to: '',
    team: '3,none',
    user: '',
    agent: '',
    model: 'gpt-5.3-codex',
    project: '',
    branch: '',
    device: '',
    tool: '',
    metric: 'cost',
    group: 'team',
    interval: 'day',
    by: 'team',
    sort: 'cost',
    dir: 'desc',
    rows: 'user',
    cols: 'model',
};

describe('analytics links', () => {
    it('drops empty values and applies changes', () => {
        const params = toParams(query, { model: '', days: 0, from: '2026-12-01' });
        expect(params).toMatchObject({ team: '3,none', from: '2026-12-01', metric: 'cost' });
        expect(params).not.toHaveProperty('model');
        expect(params).not.toHaveProperty('days');
    });

    it('carries filters and the period over to the sessions list', () => {
        const period = { from: '2026-12-01', to: '2026-12-23', previous_from: '', previous_to: '' };
        const url = new URL(sessionsHref(query, period, { user: '7' }), 'http://localhost');
        expect(Object.fromEntries(url.searchParams)).toEqual({
            team_id: '3,none',
            user_id: '7',
            model: 'gpt-5.3-codex',
            from: '2026-12-01',
        });
    });
});

describe('analytics numbers', () => {
    it('compares only when there is a previous value', () => {
        expect(change(5, 0)).toBeNull();
        expect(formatChange(change(150, 100)!)).toBe('+50%');
        expect(formatChange(change(95, 100)!)).toBe('-5.0%');
    });

    it('moves hours into the viewer time zone across the week boundary', () => {
        // Sunday 23:00 UTC is Monday 02:00 in Istanbul, and Monday 02:00 UTC is Sunday 21:00 in New York.
        expect(toLocalWeek([{ weekday: 7, hour: 23, sessions: 4 }], -180)[0][2]).toBe(4);
        expect(toLocalWeek([{ weekday: 1, hour: 2, sessions: 3 }], 300)[6][21]).toBe(3);
    });
});
