import { describe, expect, it } from 'vitest';
import type { TraceEvent } from '@/types';
import { antigravityAdapter, cleanUserInput } from './antigravity';
import type { SystemItem, ToolItem, TranscriptItem } from './types';

let nextId = 1;

function ev(payload: Record<string, unknown>, extra: Partial<TraceEvent> = {}): TraceEvent {
    const id = nextId++;
    return {
        id,
        sequence: id,
        event_key: `off:${id}`,
        event_type: 'system',
        role: null,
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
        source_offset: 0,
        occurred_at: typeof payload.created_at === 'string' ? payload.created_at : '2026-01-01T00:00:00Z',
        resolved_payload: payload,
        ...extra,
    };
}

const arg = (v: unknown) => JSON.stringify(v);

function user(content: string, step: number) {
    return ev({
        type: 'USER_INPUT',
        source: 'USER_EXPLICIT',
        status: 'DONE',
        content,
        created_at: '2026-01-01T10:00:00Z',
        step_index: step,
    });
}

function planner(step: number, at: string, extra: Record<string, unknown>) {
    return ev({
        type: 'PLANNER_RESPONSE',
        model: 'gemini-test',
        source: 'MODEL',
        status: 'DONE',
        created_at: at,
        step_index: step,
        input_tokens: 100,
        output_tokens: 20,
        cache_read_tokens: 500,
        ...extra,
    });
}

function result(
    step: number,
    created: string,
    completed: string | null,
    body: string,
    extra: Record<string, unknown> = {},
) {
    const header = `Created At: ${created}\n` + (completed ? `Completed At: ${completed}\n` : '');
    return ev({
        type: 'GENERIC',
        source: 'MODEL',
        status: completed ? 'DONE' : 'RUNNING',
        content: header + body,
        created_at: new Date(created).toISOString().replace('.000', ''),
        step_index: step,
        ...extra,
    });
}

function systemMessage(step: number, inner: string) {
    return ev({
        type: 'SYSTEM_MESSAGE',
        source: 'SYSTEM',
        status: 'DONE',
        content: `The following is a <SYSTEM_MESSAGE> not actually sent by the user. It is provided by the system as important information to pay attention to.\n\n<SYSTEM_MESSAGE>\n${inner}\n</SYSTEM_MESSAGE>`,
        created_at: '2026-01-01T10:05:00Z',
        step_index: step,
    });
}

const tools = (items: TranscriptItem[]) => items.filter((i): i is ToolItem => i.kind === 'tool');
const systems = (items: TranscriptItem[]) => items.filter((i): i is SystemItem => i.kind === 'system');

describe('cleanUserInput', () => {
    it('keeps only the human request', () => {
        const content =
            '<USER_REQUEST>\n<system_instruction>\nYou are working inside SomeApp.\n</system_instruction>\n\n<system_instruction>\nMore harness text.\n</system_instruction>\n\nfix the failing test\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: 2026-01-01T10:00:00+00:00.\n</ADDITIONAL_METADATA>\n<USER_SETTINGS_CHANGE>\nThe user changed setting `Model Selection` from None to Model A. No need to comment.\n</USER_SETTINGS_CHANGE>';
        expect(cleanUserInput(content)).toBe('fix the failing test');
    });

    it('handles a truncated request without a closing tag', () => {
        expect(cleanUserInput('<USER_REQUEST>\nhello there\n<truncated 20 bytes>\n<ADDITIONAL_METADATA>\nx')).toBe(
            'hello there\n<truncated 20 bytes>',
        );
    });
});

describe('antigravityAdapter', () => {
    it('builds a conversation with paired tool calls, thinking, text and usage once per response', () => {
        const items = antigravityAdapter([
            user(
                '<USER_REQUEST>\nlist the files\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nmeta\n</ADDITIONAL_METADATA>',
                0,
            ),
            planner(1, '2026-01-01T10:00:01Z', {
                thinking: 'Need to look at the workspace.\n\n',
                tool_calls: [
                    {
                        name: 'run_command',
                        args: {
                            CommandLine: arg('ls -la'),
                            toolSummary: arg('List workspace'),
                            WaitMsBeforeAsync: '5000',
                        },
                    },
                    { name: 'read_file', args: { Path: arg('/repo/README.md'), StartLine: '1', EndLine: '40' } },
                    { name: 'search_web', args: { query: arg('vitest docs'), domain: arg('vitest.dev') } },
                ],
            }),
            result(
                2,
                '2026-01-01T13:00:02+03:00',
                '2026-01-01T13:00:04+03:00',
                'Command exited with code 0.\n\nCommand output:\nREADME.md\n',
                {
                    exit_code: 0,
                },
            ),
            result(3, '2026-01-01T13:00:02+03:00', '2026-01-01T13:00:03+03:00', 'Showing lines 1-40 of 40\n1: # Title'),
            result(4, '2026-01-01T13:00:03+03:00', '2026-01-01T13:00:05+03:00', 'The search returned 3 results.'),
            planner(5, '2026-01-01T10:00:06Z', { content: 'Here are the **files**.' }),
        ]);

        expect(items.map((i) => i.kind)).toEqual(['user', 'thinking', 'tool', 'tool', 'tool', 'assistant']);
        expect(items[0]).toMatchObject({ kind: 'user', text: 'list the files' });
        expect(items[1]).toMatchObject({ kind: 'thinking', text: 'Need to look at the workspace.' });

        const [run, read, web] = tools(items);
        expect(run).toMatchObject({
            name: 'run_command',
            category: 'shell',
            input: { CommandLine: 'ls -la', WaitMsBeforeAsync: 5000 },
            summary: 'List workspace',
            output: 'Command exited with code 0.\n\nCommand output:\nREADME.md',
            at: '2026-01-01T10:00:02.000Z',
            endedAt: '2026-01-01T10:00:04.000Z',
            model: 'gemini-test',
            usage: { input: 100, output: 20, cacheRead: 500 },
        });
        expect(run.isError).toBeUndefined();
        expect(read).toMatchObject({
            category: 'read',
            summary: '/repo/README.md:1-40',
            output: 'Showing lines 1-40 of 40\n1: # Title',
        });
        expect(read.usage).toBeUndefined();
        expect(web).toMatchObject({ category: 'web', summary: 'vitest docs (vitest.dev)' });
        expect(items[5]).toMatchObject({ kind: 'assistant', text: 'Here are the **files**.', usage: { input: 100 } });
    });

    it('attaches usage to the text when a response has both text and tool calls', () => {
        const items = antigravityAdapter([
            planner(1, '2026-01-01T10:00:01Z', {
                content: 'Checking.',
                tool_calls: [{ name: 'run_command', args: { CommandLine: arg('pwd') } }],
            }),
        ]);
        expect(items[0]).toMatchObject({ kind: 'assistant', usage: { output: 20 } });
        const [t] = tools(items);
        expect(t.usage).toBeUndefined();
        expect(t.summary).toBe('pwd');
        expect(t.output).toBeUndefined();
    });

    it('marks failing results as errors', () => {
        const items = antigravityAdapter([
            planner(1, '2026-01-01T10:00:01Z', {
                tool_calls: [
                    { name: 'run_command', args: { CommandLine: arg('false') } },
                    { name: 'read_file', args: { Path: arg('/missing') } },
                    { name: 'run_command', args: { CommandLine: arg('exit 2') } },
                ],
            }),
            result(
                2,
                '2026-01-01T10:00:02Z',
                '2026-01-01T10:00:03Z',
                'Command exited with code 1.\n\nCommand output:\nboom',
                { exit_code: 1 },
            ),
            result(
                3,
                '2026-01-01T10:00:02Z',
                '2026-01-01T10:00:03Z',
                'Encountered error in step execution: file does not exist',
                {
                    error: 'file does not exist',
                    status: 'ERROR',
                },
            ),
            // Repeated header and no exit_code field: still parsed from the text.
            result(
                4,
                '2026-01-01T10:00:02Z',
                '2026-01-01T10:00:03Z',
                'Created At: 2026-01-01T10:00:02Z\nCompleted At: 2026-01-01T10:00:03Z\nCommand exited with code 2.\n',
            ),
        ]);
        const [a, b, c] = tools(items);
        expect(a).toMatchObject({ isError: true, output: 'Command exited with code 1.\n\nCommand output:\nboom' });
        expect(b).toMatchObject({ isError: true, output: 'Encountered error in step execution: file does not exist' });
        expect(c).toMatchObject({ isError: true, output: 'Command exited with code 2.' });
    });

    it('pairs by step_index and tolerates missing and extra results', () => {
        const items = antigravityAdapter([
            planner(1, '2026-01-01T10:00:01Z', {
                tool_calls: [
                    { name: 'read_file', args: { Path: arg('/a') } },
                    { name: 'read_file', args: { Path: arg('/b') } },
                ],
            }),
            // Result for the second call only.
            result(3, '2026-01-01T10:00:02Z', '2026-01-01T10:00:02Z', 'B'),
            planner(4, '2026-01-01T10:00:03Z', { tool_calls: [{ name: 'read_file', args: { Path: arg('/c') } }] }),
            result(5, '2026-01-01T10:00:04Z', '2026-01-01T10:00:04Z', 'C'),
            // Nothing pending any more: dropped unless it failed.
            result(6, '2026-01-01T10:00:05Z', '2026-01-01T10:00:05Z', 'stray'),
            result(7, '2026-01-01T10:00:05Z', '2026-01-01T10:00:05Z', 'Encountered error in step execution: nope', {
                error: 'nope',
            }),
        ]);
        const [a, b, c] = tools(items);
        expect(a.output).toBeUndefined();
        expect(b.output).toBe('B');
        expect(c.output).toBe('C');
        expect(systems(items)).toEqual([
            expect.objectContaining({ label: 'Tool error', text: 'nope', level: 'warning' }),
        ]);
        const ats = items.map((i) => i.at);
        expect([...ats].sort()).toEqual(ats);
    });

    it('decodes truncated JSON-encoded args', () => {
        const items = antigravityAdapter([
            planner(1, '2026-01-01T10:00:01Z', {
                truncated_fields: ['tool_calls'],
                tool_calls: [
                    { name: 'run_command', args: { CommandLine: '"echo \\"hi\\" && ls\n<truncated 6 bytes>' } },
                ],
            }),
        ]);
        expect(tools(items)[0].input).toEqual({ CommandLine: 'echo "hi" && ls\n<truncated 6 bytes>' });
    });

    it('completes background tasks from the system message and drops reminders', () => {
        const taskId = 'conv-1/task-2';
        const items = antigravityAdapter([
            planner(1, '2026-01-01T10:00:01Z', {
                tool_calls: [
                    { name: 'run_command', args: { CommandLine: arg('make build'), toolSummary: arg('Build') } },
                ],
            }),
            result(
                2,
                '2026-01-01T10:00:02Z',
                null,
                `Tool is running as a background task with task id: ${taskId}\nTask Description: make build\nLog output:\nbuilding\nYOU MUST TAKE ONE OF THE FOLLOWING TWO ACTIONS: A) ... B) ...\n DO NOTHING ELSE.`,
            ),
            systemMessage(3, 'Reminder: work efficiently.'),
            systemMessage(
                4,
                `[Message] timestamp=2026-01-01T10:00:30Z sender=${taskId} priority=MESSAGE_PRIORITY_HIGH content=Background command is still running after 300s: make build`,
            ),
            systemMessage(
                5,
                `[Message] timestamp=2026-01-01T10:01:00Z sender=${taskId} priority=MESSAGE_PRIORITY_HIGH content=Task id "${taskId}" finished with result:\nDuration: 58s\nCommand exited with code 0.\n\nCommand output:\ndone`,
            ),
        ]);
        expect(items).toHaveLength(1);
        expect(items[0]).toMatchObject({
            kind: 'tool',
            summary: 'Build',
            output: 'Duration: 58s\nCommand exited with code 0.\n\nCommand output:\ndone',
            at: '2026-01-01T10:00:02.000Z',
            endedAt: '2026-01-01T10:01:00.000Z',
        });
    });

    it('surfaces subagent reports, scheduled prompts, notices and API errors', () => {
        const items = antigravityAdapter([
            planner(1, '2026-01-01T10:00:01Z', {
                tool_calls: [
                    { name: 'invoke_subagent', args: { Role: arg('Docs Researcher'), Prompt: arg('Read the docs') } },
                ],
            }),
            result(
                2,
                '2026-01-01T10:00:02Z',
                '2026-01-01T10:00:03Z',
                'Created the following subagent:\n{\n  "conversationId": "sub-1"\n}',
            ),
            systemMessage(
                3,
                '[Message] timestamp=2026-01-01T10:02:00Z sender=sub-1 priority=MESSAGE_PRIORITY_HIGH content=# Report\nAll good.',
            ),
            systemMessage(
                4,
                '[Message] timestamp=2026-01-01T10:03:00Z sender=conv/task-9 priority=MESSAGE_PRIORITY_HIGH content=Check the CI again.',
            ),
            systemMessage(
                5,
                '[Message] timestamp=2026-01-01T10:04:00Z sender=system priority=MESSAGE_PRIORITY_LOW content=[Notice] Tasks were stopped.',
            ),
            planner(6, '2026-01-01T10:05:00Z', {
                status: 'ERROR',
                error: 'stream reading error: timeout',
                thinking: 'hmm',
            }),
            ev({
                type: 'ERROR_MESSAGE',
                source: 'SYSTEM',
                error: 'API error (attempt 1): stream reading error: timeout',
                created_at: '2026-01-01T10:06:00Z',
                step_index: 7,
            }),
        ]);
        expect(tools(items)[0]).toMatchObject({ category: 'task', summary: 'Docs Researcher' });
        expect(systems(items).map((s) => [s.label, s.level, s.text])).toEqual([
            ['Report from Docs Researcher', 'info', '# Report\nAll good.'],
            ['Scheduled prompt', 'info', 'Check the CI again.'],
            ['Notice', 'warning', 'Tasks were stopped.'],
            ['API error', 'error', 'API error (attempt 1): stream reading error: timeout'],
        ]);
        expect(systems(items)[0].at).toBe('2026-01-01T10:02:00.000Z');
    });

    it('labels the task a subagent session starts with', () => {
        const items = antigravityAdapter([
            systemMessage(
                0,
                '[Message] timestamp=2026-01-01T10:00:00Z sender=parent-1 priority=MESSAGE_PRIORITY_HIGH content=Inventory the code.',
            ),
        ]);
        expect(items[0]).toMatchObject({
            kind: 'system',
            label: 'Message from parent agent',
            text: 'Inventory the code.',
        });
    });

    it('falls back to event columns for truncated payloads and never throws on junk', () => {
        const items = antigravityAdapter([
            ev(
                { _truncated: true, original_bytes: 999999, preview: '<USER_REQUEST>\nbig prompt' },
                {
                    event_type: 'user_message',
                    content_preview: '<USER_REQUEST>\nbig prompt',
                },
            ),
            ev({ _truncated: true, preview: '' }, { event_type: 'tool_use', tool_name: 'write_file' }),
            ev(
                {
                    _truncated: true,
                    preview: 'Created At: 2026-01-01T10:00:05Z\nCompleted At: 2026-01-01T10:00:06Z\nCreated file.',
                },
                {
                    event_type: 'system',
                    content_preview:
                        'Created At: 2026-01-01T10:00:05Z\nCompleted At: 2026-01-01T10:00:06Z\nCreated file.',
                },
            ),
            ev({ type: 'SOMETHING_NEW', foo: 1 }),
            ev({ type: 'PLANNER_RESPONSE', tool_calls: [null, 'bare_name', { args: 'oops' }] }),
            { ...ev({}), resolved_payload: 'not json' },
        ]);
        expect(items[0]).toMatchObject({ kind: 'user', text: 'big prompt' });
        expect(items[1]).toMatchObject({
            kind: 'tool',
            name: 'write_file',
            output: 'Created file.',
            category: 'write',
        });
        expect(tools(items).map((t) => t.name)).toEqual(['write_file', 'tool', 'bare_name', 'tool']);
    });

    it('reports a non-initial settings change', () => {
        const items = antigravityAdapter([
            user(
                '<USER_REQUEST>\nkeep going\n</USER_REQUEST>\n<USER_SETTINGS_CHANGE>\nThe user changed setting `Model Selection` from Model A to Model B. No need to comment.\n</USER_SETTINGS_CHANGE>',
                0,
            ),
        ]);
        expect(items.map((i) => i.kind)).toEqual(['user', 'system']);
        expect(items[1]).toMatchObject({ label: 'Settings changed', text: 'Model Selection: Model A → Model B' });
    });
});
