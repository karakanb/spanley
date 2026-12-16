import { describe, expect, it } from 'vitest';
import type { TraceEvent } from '@/types';
import { opencodeAdapter } from './opencode';
import type { ToolItem, TranscriptItem } from './types';

let nextId = 1;
function ev(data: Record<string, unknown>, extra: Partial<TraceEvent> = {}): TraceEvent {
    const id = nextId++;
    return {
        id,
        sequence: id,
        event_key: `oc:msg_${id}`,
        event_type: data.role === 'user' ? 'user_message' : data.role === 'assistant' ? 'assistant_message' : 'raw',
        role: (data.role as string) ?? null,
        model: null,
        tool_name: null,
        content_preview: null,
        input_tokens: 0,
        output_tokens: 0,
        cache_read_tokens: 0,
        cache_write_tokens: 0,
        raw_bytes: 0,
        storage_driver: 'database',
        storage_key: null,
        source_offset: id,
        occurred_at: '2026-01-01T00:00:00.000Z',
        resolved_payload: data,
        ...extra,
    };
}

const T0 = Date.parse('2026-01-01T10:00:00.000Z');
const ms = (s: number) => T0 + s * 1000;
const iso = (s: number) => new Date(ms(s)).toISOString();

const user = (s: number, extra: Record<string, unknown> = {}) =>
    ev({
        role: 'user',
        time: { created: ms(s) },
        agent: 'build',
        model: { modelID: 'm1', providerID: 'p' },
        summary: { diffs: [] },
        ...extra,
    });
const step = (
    s: number,
    parentID: string,
    finish: string,
    input: number,
    output: number,
    extra: Record<string, unknown> = {},
) =>
    ev({
        role: 'assistant',
        time: { created: ms(s), completed: ms(s + 1) },
        modelID: 'm1',
        providerID: 'p',
        parentID,
        finish,
        cost: 0,
        mode: 'build',
        path: { cwd: '/w', root: '/w' },
        tokens: { input, output, reasoning: 0, cache: { read: 5, write: 0 } },
        ...extra,
    });

const kinds = (items: TranscriptItem[]) => items.map((i) => i.kind);

describe('opencodeAdapter (metadata-only rows, as collected today)', () => {
    it('emits a placeholder prompt per user message and merges content-less steps of one turn', () => {
        const u1 = user(0);
        const u1id = u1.event_key.slice(3);
        const items = opencodeAdapter([
            u1,
            step(1, u1id, 'tool-calls', 100, 10),
            step(3, u1id, 'tool-calls', 200, 20),
            step(5, u1id, 'stop', 300, 30),
        ]);
        expect(kinds(items)).toEqual(['user', 'assistant']);
        expect(items[0]).toMatchObject({ text: '(prompt text not captured)', at: iso(0) });
        expect(items[1]).toMatchObject({
            at: iso(1),
            model: 'm1',
            usage: { input: 600, output: 60, cacheRead: 15 },
        });
        expect((items[1] as { text: string }).text).toContain('3 model steps, 2 with tool calls');
    });

    it('starts a new group per turn and restores creation order', () => {
        const u1 = user(0);
        const u2 = user(10);
        // Rows arrive in time_updated order, so the first turn's step can come after the second prompt.
        const items = opencodeAdapter([
            u1,
            u2,
            step(11, u2.event_key.slice(3), 'stop', 1, 1),
            step(1, u1.event_key.slice(3), 'stop', 2, 2),
        ]);
        expect(kinds(items)).toEqual(['user', 'assistant', 'user', 'assistant']);
        expect(items[1]).toMatchObject({ usage: { input: 2, output: 2 } });
        expect(items[3]).toMatchObject({ usage: { input: 1, output: 1 } });
    });

    it('maps message errors to system items', () => {
        const u = user(0);
        const items = opencodeAdapter([
            u,
            step(1, u.event_key.slice(3), '', 0, 0, {
                tokens: { input: 0, output: 0, reasoning: 0, cache: { read: 0, write: 0 } },
                error: { name: 'APIError', data: { message: 'Invalid API key', statusCode: 401, isRetryable: false } },
            }),
            step(2, u.event_key.slice(3), '', 0, 0, {
                error: { name: 'MessageAbortedError', data: { message: 'Aborted' } },
            }),
        ]);
        expect(kinds(items)).toEqual(['user', 'system', 'system']);
        expect(items[1]).toMatchObject({
            label: 'API error',
            level: 'error',
            text: 'HTTP 401: Invalid API key',
            at: iso(2),
        });
        expect(items[2]).toMatchObject({ label: 'Interrupted', level: 'warning' });
    });

    it('uses content_preview when the collector provides text', () => {
        const u = user(0);
        const items = opencodeAdapter([
            { ...u, content_preview: 'fix the bug' },
            { ...step(1, u.event_key.slice(3), 'stop', 10, 5), content_preview: 'Fixed.' },
        ]);
        expect(items[0]).toMatchObject({ kind: 'user', text: 'fix the bug' });
        expect(items[1]).toMatchObject({
            kind: 'assistant',
            text: 'Fixed.',
            usage: { input: 10, output: 5, cacheRead: 5 },
        });
    });

    it('never throws on odd shapes', () => {
        expect(() =>
            opencodeAdapter([
                ev({}),
                ev({ raw: 'x' }),
                { ...ev({}), resolved_payload: 'nope' },
                ev({ role: 'assistant' }),
            ]),
        ).not.toThrow();
    });
});

describe('opencodeAdapter (with parts, if the collector sends them)', () => {
    it('maps inline text / reasoning / tool parts, pairs tool results and attaches usage once', () => {
        const u = user(0, {
            parts: [
                { id: 'p0', type: 'text', text: 'run the tests' },
                { id: 'p0s', type: 'text', text: 'injected', synthetic: true },
            ],
        });
        const a = step(1, u.event_key.slice(3), 'tool-calls', 100, 10, {
            parts: [
                { id: 'p1', type: 'step-start' },
                { id: 'p2', type: 'reasoning', text: 'Need to run vitest', time: { start: ms(1) } },
                { id: 'p3', type: 'text', text: 'Running tests.', time: { start: ms(2) } },
                {
                    id: 'p4',
                    type: 'tool',
                    tool: 'bash',
                    callID: 'call_1',
                    state: {
                        status: 'completed',
                        input: { command: 'npm test', description: 'Run tests' },
                        output: 'ok',
                        title: 'npm test',
                        time: { start: ms(2), end: ms(4) },
                    },
                },
                {
                    id: 'p5',
                    type: 'tool',
                    tool: 'read',
                    callID: 'call_2',
                    state: {
                        status: 'error',
                        input: { filePath: '/w/missing.ts' },
                        error: 'File not found',
                        time: { start: ms(2), end: ms(3) },
                    },
                },
                { id: 'p6', type: 'step-finish', tokens: { input: 100, output: 10 } },
            ],
        });
        const items = opencodeAdapter([u, a]);
        expect(kinds(items)).toEqual(['user', 'thinking', 'assistant', 'tool', 'tool']);
        expect(items[0]).toMatchObject({ text: 'run the tests' });
        expect(items[2]).toMatchObject({ text: 'Running tests.', usage: { input: 100, output: 10, cacheRead: 5 } });
        const [bash, read] = items.filter((i): i is ToolItem => i.kind === 'tool');
        expect(bash).toMatchObject({
            name: 'bash',
            category: 'shell',
            callId: 'call_1',
            summary: 'npm test',
            output: 'ok',
            endedAt: iso(4),
        });
        expect(bash.usage).toBeUndefined();
        expect(read).toMatchObject({
            name: 'read',
            category: 'read',
            isError: true,
            output: 'File not found',
            summary: '/w/missing.ts',
        });
    });

    it('merges repeated standalone tool part rows (running → completed) into one item', () => {
        const u = user(0, { parts: [{ id: 'p0', type: 'text', text: 'go' }] });
        const a = step(1, u.event_key.slice(3), 'tool-calls', 50, 5);
        const mid = a.event_key.slice(3);
        const running = ev({
            id: 'pt',
            messageID: mid,
            type: 'tool',
            tool: 'grep',
            callID: 'c',
            state: { status: 'running', input: { pattern: 'TODO' }, time: { start: ms(2) } },
        });
        const done = ev({
            id: 'pt',
            messageID: mid,
            type: 'tool',
            tool: 'grep',
            callID: 'c',
            state: {
                status: 'completed',
                input: { pattern: 'TODO' },
                output: '3 matches',
                time: { start: ms(2), end: ms(3) },
            },
        });
        const items = opencodeAdapter([u, a, running, done]);
        expect(kinds(items)).toEqual(['user', 'tool']);
        expect(items[1]).toMatchObject({
            name: 'grep',
            category: 'search',
            summary: 'TODO',
            output: '3 matches',
            endedAt: iso(3),
            usage: { input: 50, output: 5 },
        });
    });
});

describe('opencodeAdapter (v2 session_message rows)', () => {
    const v2 = (type: 'user_message' | 'assistant_message', data: Record<string, unknown>) =>
        ev(data, { event_type: type, role: type === 'user_message' ? 'user' : 'assistant' });

    it('takes the role from the row type and maps inline content, tools and errors', () => {
        const items = opencodeAdapter([
            v2('user_message', { text: 'list the vue pages', time: { created: 1787302164000 } }),
            v2('assistant_message', {
                agent: 'build',
                model: { providerID: 'opencode', id: 'big-model' },
                finish: 'tool-calls',
                tokens: { input: 100, output: 20, cache: { read: 0, write: 0 } },
                time: { created: 1787302164298, completed: 1787302171669 },
                content: [
                    { type: 'reasoning', text: 'Globbing for pages.', time: { created: 1787302165000 } },
                    {
                        type: 'tool',
                        id: 'call_1',
                        name: 'glob',
                        state: {
                            status: 'completed',
                            input: { pattern: 'app/pages/*.vue' },
                            content: [{ type: 'text', text: 'app/pages/index.vue' }],
                        },
                        time: { created: 1787302171249, completed: 1787302171285 },
                    },
                    {
                        type: 'tool',
                        id: 'call_2',
                        name: 'task',
                        state: { status: 'error', input: { description: 'explore' }, error: 'Tool execution aborted' },
                        time: { created: 1787302171300, completed: 1787302171400 },
                    },
                    { type: 'text', text: 'Found one page.' },
                ],
            }),
        ]);
        expect(items.map((i) => i.kind)).toEqual(['user', 'thinking', 'tool', 'tool', 'assistant']);
        expect(items[0]).toMatchObject({ text: 'list the vue pages' });
        const [glob, task] = items.filter((i): i is ToolItem => i.kind === 'tool');
        expect(glob).toMatchObject({
            name: 'glob',
            callId: 'call_1',
            output: 'app/pages/index.vue',
            model: 'big-model',
        });
        expect(glob.endedAt).toBe(new Date(1787302171285).toISOString());
        expect(task).toMatchObject({ name: 'task', isError: true, output: 'Tool execution aborted' });
    });
});
