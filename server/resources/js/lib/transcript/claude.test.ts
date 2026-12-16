import { describe, expect, it } from 'vitest';
import type { TraceEvent } from '@/types';
import { claudeCodeAdapter, claudeCoworkAdapter, cleanUserText, toolResultText } from './claude';
import type { AssistantItem, SystemItem, ToolItem, TranscriptItem } from './types';

let seq = 0;
function ev(payload: unknown, over: Partial<TraceEvent> = {}): TraceEvent {
    seq++;
    return {
        id: seq,
        sequence: seq,
        event_key: `off:${seq}`,
        event_type: 'raw',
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
        occurred_at: '2026-01-01T00:00:00.000Z',
        resolved_payload: payload,
        ...over,
    };
}

const ts = (s: number) => new Date(Date.UTC(2026, 0, 1, 10, 0, s)).toISOString();

function user(content: unknown, s: number, extra: Record<string, unknown> = {}) {
    return ev({ type: 'user', uuid: `u${seq + 1}`, timestamp: ts(s), message: { role: 'user', content }, ...extra });
}

function assistant(
    msgId: string,
    block: unknown,
    s: number,
    usage?: Record<string, number>,
    extra: Record<string, unknown> = {},
) {
    return ev({
        type: 'assistant',
        uuid: `a${seq + 1}`,
        timestamp: ts(s),
        requestId: `req_${msgId}`,
        message: { id: msgId, role: 'assistant', model: 'claude-test-1', content: [block], usage },
        ...extra,
    });
}

const kinds = (items: TranscriptItem[]) => items.map((i) => i.kind);

describe('claudeCodeAdapter', () => {
    it('keeps real prompts and cleans harness wrappers', () => {
        const items = claudeCodeAdapter([
            user('<local-command-caveat>Caveat: run locally.</local-command-caveat>', 1, { isMeta: true }),
            user(
                '<command-name>/model</command-name>\n<command-message>model</command-message>\n<command-args>opus</command-args>',
                2,
            ),
            user('<local-command-stdout>Set model to opus</local-command-stdout>', 3),
            user(
                '<system_instruction>\nYou are inside a wrapper app.\n</system_instruction>\n\nfix the failing test',
                4,
            ),
            user('<pasted_content id="x1">\nsome pasted notes\n</pasted_content>\nsummarize this', 5),
            user('<system-reminder>only a reminder</system-reminder>', 6),
            user([{ type: 'text', text: 'Base directory for this skill: /x' }], 7, { isMeta: true }),
            user([{ type: 'text', text: '[Request interrupted by user]' }], 8),
        ]);
        expect(items.map((i) => [i.kind, 'text' in i ? i.text : undefined])).toEqual([
            ['user', '/model opus'],
            ['system', 'Set model to opus'],
            ['user', 'fix the failing test'],
            ['user', 'some pasted notes\n\nsummarize this'],
            ['system', 'Request interrupted by user'],
        ]);
        expect((items[4] as SystemItem).level).toBe('warning');
    });

    it('emits assistant text and non-empty thinking, attaching usage once per message', () => {
        const usage = {
            input_tokens: 5,
            output_tokens: 120,
            cache_read_input_tokens: 1000,
            cache_creation_input_tokens: 50,
        };
        const items = claudeCodeAdapter([
            user('hello', 0),
            assistant('msg_1', { type: 'thinking', thinking: 'Let me think.', signature: 'sig' }, 1, usage),
            assistant('msg_1', { type: 'thinking', thinking: '', signature: 'sig' }, 2, usage),
            assistant('msg_1', { type: 'text', text: 'Hi **there**' }, 3, usage),
            assistant('msg_1', { type: 'text', text: 'Second block' }, 4, usage),
        ]);
        expect(kinds(items)).toEqual(['user', 'thinking', 'assistant', 'assistant']);
        const [a1, a2] = items.slice(2) as AssistantItem[];
        expect(a1.text).toBe('Hi **there**');
        expect(a1.model).toBe('claude-test-1');
        expect(a1.usage).toEqual({ input: 5, output: 120, cacheRead: 1000, cacheWrite: 50 });
        expect(a2.usage).toBeUndefined();
    });

    it('pairs tool calls with results by tool_use_id, including errors and parallel calls', () => {
        const usage = { input_tokens: 1, output_tokens: 40 };
        const items = claudeCodeAdapter([
            user('run things', 0),
            assistant(
                'msg_2',
                {
                    type: 'tool_use',
                    id: 'toolu_a',
                    name: 'Bash',
                    input: { command: 'make test\n# second line', description: 'Run tests' },
                },
                1,
                usage,
            ),
            assistant(
                'msg_2',
                { type: 'tool_use', id: 'toolu_b', name: 'Read', input: { file_path: '/repo/main.go' } },
                2,
                usage,
            ),
            assistant(
                'msg_2',
                { type: 'tool_use', id: 'toolu_c', name: 'Grep', input: { pattern: 'TODO', path: 'src' } },
                3,
                usage,
            ),
            ev({ type: 'attachment', timestamp: ts(4), attachment: { type: 'hook_success', stdout: '{}' } }),
            // Results arrive out of call order.
            user(
                [
                    {
                        type: 'tool_result',
                        tool_use_id: 'toolu_b',
                        content: '     1\tpackage main<system-reminder>be careful</system-reminder>',
                    },
                ],
                5,
                {
                    toolUseResult: { type: 'text', file: { filePath: '/repo/main.go' } },
                },
            ),
            user([{ type: 'tool_result', tool_use_id: 'toolu_a', content: 'Exit code 2\nFAIL', is_error: true }], 6, {
                toolUseResult: 'Error: Exit code 2\nFAIL',
            }),
            user(
                [
                    {
                        type: 'tool_result',
                        tool_use_id: 'toolu_c',
                        content: [{ type: 'text', text: 'src/a.ts:1: TODO' }],
                    },
                ],
                7,
            ),
        ]);
        expect(kinds(items)).toEqual(['user', 'tool', 'tool', 'tool']);
        const [bash, read, grep] = items.slice(1) as ToolItem[];
        expect(bash).toMatchObject({
            name: 'Bash',
            category: 'shell',
            callId: 'toolu_a',
            summary: 'make test',
            output: 'Exit code 2\nFAIL',
            isError: true,
        });
        expect(bash.endedAt).toBe(ts(6));
        expect(bash.usage).toEqual({ input: 1, output: 40 });
        expect(read).toMatchObject({ category: 'read', summary: '/repo/main.go', output: '     1\tpackage main' });
        expect(read.isError).toBeUndefined();
        expect(read.usage).toBeUndefined();
        expect(grep).toMatchObject({ category: 'search', summary: 'TODO in src', output: 'src/a.ts:1: TODO' });
        expect(grep.resultEventId).toBeGreaterThan(grep.eventId);
    });

    it('drops bookkeeping lines', () => {
        const items = claudeCodeAdapter([
            ev({ type: 'ai-title', aiTitle: 'A title', sessionId: 's' }),
            ev({ type: 'last-prompt', leafUuid: 'x' }),
            ev({ type: 'permission-mode', permissionMode: 'default' }),
            ev({ type: 'file-history-snapshot', snapshot: {} }),
            ev({ type: 'queue-operation', operation: 'enqueue', content: 'hi', timestamp: ts(1) }),
            ev(
                {
                    type: 'api-request-blob',
                    message: { role: 'user', content: [{ type: 'text', text: 'system prompt' }] },
                },
                { event_type: 'tool_use' },
            ),
            ev({ type: 'api-request', params: {}, timestamp: ts(1) }),
            ev({ type: 'attachment', timestamp: ts(1), attachment: { type: 'skill_listing', content: '...' } }),
            ev({ type: 'system', subtype: 'turn_duration', durationMs: 100, timestamp: ts(2) }),
            ev({
                type: 'system',
                subtype: 'stop_hook_summary',
                hookErrors: [],
                preventedContinuation: false,
                level: 'suggestion',
                timestamp: ts(2),
            }),
            ev({ type: 'cost-state', totalCostUSD: 1 }),
        ]);
        expect(items).toEqual([]);
    });

    it('surfaces mid-turn messages, hook failures, compaction and API errors', () => {
        const items = claudeCodeAdapter([
            ev({
                type: 'attachment',
                timestamp: ts(5),
                attachment: {
                    type: 'queued_command',
                    prompt: 'also check the docs',
                    commandMode: 'prompt',
                    origin: { kind: 'human' },
                },
            }),
            ev({
                type: 'attachment',
                timestamp: ts(6),
                attachment: {
                    type: 'hook_non_blocking_error',
                    hookName: 'PostToolUse:Bash',
                    stderr: 'lint failed',
                    exitCode: 1,
                },
            }),
            ev({
                type: 'system',
                subtype: 'compact_boundary',
                timestamp: ts(7),
                compactMetadata: { trigger: 'auto', preTokens: 150000 },
            }),
            user('This session is being continued from a previous conversation. Summary: ...', 8, {
                isCompactSummary: true,
            }),
            ev({
                type: 'system',
                subtype: 'api_error',
                level: 'error',
                timestamp: ts(9),
                error: { status: 529, error: { error: { message: 'Overloaded' } } },
                retryAttempt: 1,
                maxRetries: 10,
            }),
            assistant('msg_x', { type: 'text', text: 'API Error: 500 internal' }, 10, undefined, {
                isApiErrorMessage: true,
            }),
        ]);
        expect(items.map((i) => [i.kind, i.kind === 'system' ? i.label : i.kind === 'user' ? i.text : ''])).toEqual([
            ['user', 'also check the docs'],
            ['system', 'Hook failed'],
            ['system', 'Context compacted'],
            ['system', 'API error'],
            ['system', 'API error'],
        ]);
        expect((items[1] as SystemItem).text).toBe('PostToolUse:Bash · lint failed · exit code 1');
        expect((items[2] as SystemItem).text).toContain('auto compaction · 150,000 tokens before');
        expect((items[2] as SystemItem).text).toContain('continued from a previous conversation');
        expect((items[3] as SystemItem).text).toBe('HTTP 529 · Overloaded · retry 1/10');
        expect((items[4] as SystemItem).level).toBe('error');
    });

    it('orders items by payload timestamp and degrades on truncated payloads', () => {
        const items = claudeCodeAdapter([
            user('first', 1),
            assistant('m', { type: 'text', text: 'answer' }, 4),
            // Logged later, but typed earlier.
            ev({
                type: 'attachment',
                timestamp: ts(2),
                attachment: { type: 'queued_command', prompt: 'queued', commandMode: 'prompt' },
            }),
            ev(
                { _truncated: true, preview: '{"type":"assistant"' },
                { event_type: 'assistant_message', content_preview: 'partial reply', occurred_at: ts(5) },
            ),
            ev('not json', { event_type: 'user_message', content_preview: 'from preview', occurred_at: ts(6) }),
        ]);
        expect(items.map((i) => ('text' in i ? i.text : ''))).toEqual([
            'first',
            'queued',
            'answer',
            'partial reply',
            'from preview',
        ]);
    });

    it('never throws on odd shapes', () => {
        expect(() =>
            claudeCodeAdapter([
                ev(null),
                ev(42),
                ev({ type: 'assistant', message: { content: 'plain string' } }),
                ev({ type: 'user', message: { content: [null, 1, { type: 'tool_result' }] } }),
                ev({ type: 'system' }),
                ev({ type: 'attachment', attachment: 'x' }),
            ]),
        ).not.toThrow();
    });
});

describe('claudeCoworkAdapter (SDK stream shape)', () => {
    const sdk = (p: Record<string, unknown>, s: number) =>
        ev({ session_id: 's', uuid: `x${seq + 1}`, _audit_timestamp: ts(s), ...p });

    it('handles prompts, tool pairing, permissions, rate limits and results', () => {
        const items = claudeCoworkAdapter([
            sdk({ type: 'user', message: { role: 'user', content: 'find the report' }, parent_tool_use_id: null }, 0),
            sdk({ type: 'system', subtype: 'init', model: 'claude-test-1', tools: [] }, 1),
            sdk(
                {
                    type: 'assistant',
                    parent_tool_use_id: null,
                    message: {
                        id: 'm1',
                        model: 'claude-test-1',
                        role: 'assistant',
                        content: [
                            {
                                type: 'tool_use',
                                id: 't1',
                                name: 'mcp__drive__search',
                                input: { api_query: "name contains 'report'" },
                            },
                        ],
                        usage: { input_tokens: 3, output_tokens: 1 },
                    },
                },
                2,
            ),
            sdk(
                {
                    type: 'assistant',
                    parent_tool_use_id: null,
                    message: {
                        id: 'm1',
                        model: 'claude-test-1',
                        role: 'assistant',
                        content: [
                            { type: 'tool_use', id: 't2', name: 'WebFetch', input: { url: 'https://example.com' } },
                        ],
                        usage: { input_tokens: 3, output_tokens: 61 },
                    },
                },
                3,
            ),
            sdk({ type: 'rate_limit_event', rate_limit_info: { status: 'allowed', rateLimitType: 'five_hour' } }, 3),
            sdk({ type: 'system', subtype: 'permission_request', tool_name: 'mcp__drive__search', tool_input: {} }, 3),
            sdk(
                {
                    type: 'system',
                    subtype: 'permission_response',
                    tool_name: 'mcp__drive__search',
                    granted: true,
                    decision: 'once',
                },
                4,
            ),
            sdk(
                {
                    type: 'user',
                    parent_tool_use_id: null,
                    message: {
                        role: 'user',
                        content: [
                            {
                                type: 'tool_result',
                                tool_use_id: 't1',
                                content: [{ type: 'text', text: '{"files":[]}' }],
                            },
                        ],
                    },
                    tool_use_result: [{ type: 'text', text: '{"files":[]}' }],
                },
                5,
            ),
            sdk(
                {
                    type: 'user',
                    parent_tool_use_id: null,
                    message: {
                        role: 'user',
                        content: [
                            {
                                type: 'tool_result',
                                tool_use_id: 't2',
                                content: '<tool_use_error>Access blocked</tool_use_error>',
                                is_error: true,
                            },
                        ],
                    },
                    tool_use_result: 'Error: Access blocked',
                },
                6,
            ),
            sdk({ type: 'tool_use_summary', summary: 'Searched drive', preceding_tool_use_ids: ['t1', 't2'] }, 7),
            sdk(
                {
                    type: 'user',
                    isSynthetic: true,
                    parent_tool_use_id: null,
                    message: { role: 'user', content: [{ type: 'text', text: 'Skill body' }] },
                },
                7,
            ),
            sdk(
                {
                    type: 'assistant',
                    parent_tool_use_id: 't9',
                    message: { id: 'sub', role: 'assistant', content: [{ type: 'text', text: 'sub-agent chatter' }] },
                },
                7,
            ),
            sdk(
                { type: 'system', subtype: 'permission_response', tool_name: 'Bash', granted: false, decision: 'deny' },
                8,
            ),
            sdk(
                {
                    type: 'rate_limit_event',
                    rate_limit_info: { status: 'allowed_warning', rateLimitType: 'five_hour' },
                },
                8,
            ),
            sdk(
                {
                    type: 'assistant',
                    parent_tool_use_id: null,
                    message: {
                        id: 'm2',
                        model: 'claude-test-1',
                        role: 'assistant',
                        content: [{ type: 'text', text: 'Nothing found.' }],
                        usage: { input_tokens: 1, output_tokens: 1 },
                    },
                },
                9,
            ),
            sdk(
                {
                    type: 'result',
                    subtype: 'success',
                    is_error: false,
                    num_turns: 3,
                    duration_ms: 12500,
                    total_cost_usd: 0.1234,
                    result: 'Nothing found.',
                    permission_denials: [],
                },
                10,
            ),
        ]);
        expect(items.map((i) => (i.kind === 'system' ? `system:${i.label}` : i.kind))).toEqual([
            'user',
            'tool',
            'tool',
            'tool',
            'system:Permission denied',
            'system:Rate limit',
            'assistant',
            'system:Turn complete',
        ]);
        const [search, fetch] = items.slice(1, 3) as ToolItem[];
        expect(search).toMatchObject({ category: 'mcp', summary: "name contains 'report'", output: '{"files":[]}' });
        // Streamed partial counts: the largest seen is kept, on the first item only.
        expect(search.usage).toEqual({ input: 3, output: 61 });
        expect(fetch).toMatchObject({
            category: 'web',
            summary: 'https://example.com',
            output: 'Access blocked',
            isError: true,
        });
        expect(fetch.usage).toBeUndefined();
        // Sub-agent chatter whose launching call is not in the log nests under a synthetic Agent item.
        expect(items[3]).toMatchObject({ name: 'Agent', agentId: 't9', summary: 'Sub-agent t9' });
        expect((items[3] as ToolItem).children?.map((i) => ('text' in i ? i.text : ''))).toEqual(['sub-agent chatter']);
        expect((items[7] as SystemItem).text).toBe('3 turns · 12.5s · $0.12');
    });

    it('handles Claude-Code-like cowork lines the same way', () => {
        const items = claudeCoworkAdapter([
            user('what can you do?', 0, { permissionMode: 'default' }),
            assistant('m', { type: 'text', text: 'Lots.' }, 1, { input_tokens: 2, output_tokens: 3 }),
        ]);
        expect(kinds(items)).toEqual(['user', 'assistant']);
    });
});

describe('sub-agents', () => {
    const side = (agentId?: string) => ({ isSidechain: true, ...(agentId ? { agentId } : {}) });
    const call = (msgId: string, id: string, s: number, extra: Record<string, unknown> = {}, name = 'Task') =>
        assistant(
            msgId,
            {
                type: 'tool_use',
                id,
                name,
                input: { description: 'Review code', prompt: 'Review the diff', subagent_type: 'reviewer' },
            },
            s,
            undefined,
            extra,
        );
    const result = (id: string, s: number, toolUseResult: unknown, extra: Record<string, unknown> = {}) =>
        user([{ type: 'tool_result', tool_use_id: id, content: [{ type: 'text', text: 'Review done' }] }], s, {
            toolUseResult,
            ...extra,
        });
    const texts = (items: TranscriptItem[] | undefined) => (items ?? []).map((i) => ('text' in i ? i.text : i.kind));

    it('nests a completed sub-agent under its Task call', () => {
        const items = claudeCodeAdapter([
            user('review my change', 0),
            call('m1', 'toolu_task', 1),
            user('Review the diff\nFocus on errors', 2, side('a1')),
            assistant(
                's1',
                { type: 'text', text: 'Looks fine.' },
                3,
                { input_tokens: 1, output_tokens: 2 },
                side('a1'),
            ),
            result('toolu_task', 4, { status: 'completed', agentId: 'a1', content: [] }),
            assistant('m2', { type: 'text', text: 'All good.' }, 5),
        ]);
        expect(kinds(items)).toEqual(['user', 'tool', 'assistant']);
        const task = items[1] as ToolItem;
        expect(task).toMatchObject({ name: 'Task', agentId: 'a1', output: 'Review done', endedAt: ts(4) });
        expect(texts(task.children)).toEqual(['Review the diff\nFocus on errors', 'Looks fine.']);
        expect(task.children?.[1]).toMatchObject({ kind: 'assistant', usage: { input: 1, output: 2 } });
    });

    it('nests an async_launched sub-agent that keeps running after its call returns', () => {
        const items = claudeCodeAdapter([
            user('start a background review', 0),
            call('m1', 'toolu_bg', 1, {}, 'Agent'),
            result('toolu_bg', 2, { status: 'async_launched', agentId: 'bg1', description: 'Review code' }),
            assistant('m2', { type: 'text', text: 'Started it.' }, 3),
            user('Review the diff', 2, side('bg1')),
            assistant('s1', { type: 'text', text: 'Still reviewing.' }, 6, undefined, side('bg1')),
        ]);
        expect(kinds(items)).toEqual(['user', 'tool', 'assistant']);
        const agent = items[1] as ToolItem;
        expect(agent).toMatchObject({ name: 'Agent', agentId: 'bg1', endedAt: ts(2) });
        expect(texts(agent.children)).toEqual(['Review the diff', 'Still reviewing.']);
    });

    it('nests Agent-SDK lines under the call named by parent_tool_use_id', () => {
        const sdk = (p: Record<string, unknown>, s: number) =>
            ev({ session_id: 's', uuid: `x${seq + 1}`, _audit_timestamp: ts(s), ...p });
        const msg = (id: string, content: unknown[]) => ({ id, model: 'claude-test-1', role: 'assistant', content });
        const items = claudeCoworkAdapter([
            sdk({ type: 'user', parent_tool_use_id: null, message: { role: 'user', content: 'research this' } }, 0),
            sdk(
                {
                    type: 'assistant',
                    parent_tool_use_id: null,
                    message: msg('m1', [{ type: 'tool_use', id: 't1', name: 'Task', input: { description: 'Dig' } }]),
                },
                1,
            ),
            sdk(
                {
                    type: 'user',
                    parent_tool_use_id: 't1',
                    message: { role: 'user', content: [{ type: 'text', text: 'Dig into it' }] },
                },
                2,
            ),
            sdk(
                {
                    type: 'assistant',
                    parent_tool_use_id: 't1',
                    message: msg('s1', [{ type: 'tool_use', id: 's_t1', name: 'WebSearch', input: { query: 'q' } }]),
                },
                3,
            ),
            sdk(
                {
                    type: 'user',
                    parent_tool_use_id: 't1',
                    message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: 's_t1', content: 'hits' }] },
                },
                4,
            ),
            sdk(
                {
                    type: 'user',
                    parent_tool_use_id: null,
                    message: { role: 'user', content: [{ type: 'tool_result', tool_use_id: 't1', content: 'found' }] },
                },
                5,
            ),
        ]);
        expect(kinds(items)).toEqual(['user', 'tool']);
        const task = items[1] as ToolItem;
        expect(task).toMatchObject({ callId: 't1', output: 'found' });
        expect(kinds(task.children ?? [])).toEqual(['user', 'tool']);
        expect(task.children?.[1]).toMatchObject({ name: 'WebSearch', output: 'hits', endedAt: ts(4) });
    });

    it('inserts a synthetic Agent item for sub-agents without a launching call, in time order', () => {
        const items = claudeCodeAdapter([
            user('hello', 1),
            assistant('m1', { type: 'text', text: 'Hi.' }, 2),
            assistant('m2', { type: 'text', text: 'Later.' }, 6),
            user('Find the config\nsecond line', 3, side('orph')),
            assistant('s1', { type: 'tool_use', id: 'o_t1', name: 'Glob', input: { pattern: '*.yml' } }, 4, undefined, {
                ...side('orph'),
            }),
            user([{ type: 'tool_result', tool_use_id: 'o_t1', content: 'a.yml' }], 5, side('orph')),
            assistant('s2', { type: 'text', text: 'No agent id.' }, 7, undefined, side()),
        ]);
        expect(items.map((i) => (i.kind === 'tool' ? `tool:${i.id}` : i.kind))).toEqual([
            'user',
            'assistant',
            'tool:agent:orph',
            'assistant',
            'tool:agent:sidechain',
        ]);
        const orphan = items[2] as ToolItem;
        expect(orphan).toMatchObject({
            name: 'Agent',
            category: 'task',
            agentId: 'orph',
            summary: 'Find the config',
            at: ts(3),
            endedAt: ts(5),
            input: undefined,
            output: undefined,
            eventId: orphan.children?.[0].eventId,
        });
        expect(kinds(orphan.children ?? [])).toEqual(['user', 'tool']);
        expect(items[4]).toMatchObject({ agentId: 'sidechain', summary: 'Sub-agent sidechain' });
    });

    it('nests agents launched by sub-agents, and breaks cycles', () => {
        const items = claudeCodeAdapter([
            user('go', 0),
            // The inner agent's file arrives first.
            user('Inner task', 4, side('a2')),
            assistant('i1', { type: 'text', text: 'inner done' }, 5, undefined, side('a2')),
            call('m1', 'toolu_outer', 1),
            user('Outer task', 2, side('a1')),
            call('o1', 'toolu_inner', 3, side('a1'), 'Agent'),
            result('toolu_inner', 6, { status: 'completed', agentId: 'a2' }, side('a1')),
            result('toolu_outer', 7, { status: 'completed', agentId: 'a1' }),
            // Two unlinked agents that each claim to have launched the other.
            user('Loop A', 8, side('c1')),
            call('c1m', 'toolu_c1', 9, side('c1'), 'Agent'),
            result('toolu_c1', 10, { status: 'completed', agentId: 'c2' }, side('c1')),
            user('Loop B', 8, side('c2')),
            call('c2m', 'toolu_c2', 9, side('c2'), 'Agent'),
            result('toolu_c2', 10, { status: 'completed', agentId: 'c1' }, side('c2')),
        ]);
        expect(items.map((i) => (i.kind === 'tool' ? `tool:${i.agentId}` : i.kind))).toEqual([
            'user',
            'tool:a1',
            'tool:c2',
        ]);
        const outer = items[1] as ToolItem;
        expect(texts(outer.children)).toEqual(['Outer task', 'tool']);
        const inner = outer.children?.[1] as ToolItem;
        expect(inner).toMatchObject({ name: 'Agent', agentId: 'a2' });
        expect(texts(inner.children)).toEqual(['Inner task', 'inner done']);

        const loop = items[2] as ToolItem;
        expect(loop.id).toBe('agent:c2');
        const nested = loop.children?.[1] as ToolItem;
        expect(nested.agentId).toBe('c1');
        expect(texts(nested.children)).toEqual(['Loop A', 'tool']);
        // The call closing the loop keeps its agentId but gets no children.
        expect(nested.children?.[1]).toMatchObject({ agentId: 'c2' });
        expect(nested.children?.[1]).not.toHaveProperty('children');

        const ids: string[] = [];
        const walk = (list: TranscriptItem[]) =>
            list.forEach((i) => {
                ids.push(i.id);
                if (i.kind === 'tool' && i.children) walk(i.children);
            });
        walk(items);
        expect(new Set(ids).size).toBe(ids.length);
    });

    it('leaves the main conversation unchanged by interleaved sidechain lines', () => {
        const usage = { input_tokens: 3, output_tokens: 30 };
        const main = [
            user('fix it', 0),
            assistant('m1', { type: 'tool_use', id: 'toolu_bash', name: 'Bash', input: { command: 'ls' } }, 1, usage),
            call('m1', 'toolu_task', 2),
            result('toolu_task', 8, { status: 'completed', agentId: 'a1' }),
            user([{ type: 'tool_result', tool_use_id: 'toolu_bash', content: 'a.go' }], 9),
            assistant('m2', { type: 'text', text: 'Fixed.' }, 10),
        ];
        const sidechain = [
            // Reuses the main prompt's uuid and the main message id: dedup and usage stay per run.
            user('Review the diff', 3, { ...side('a1'), uuid: (main[0].resolved_payload as { uuid: string }).uuid }),
            assistant(
                'm1',
                { type: 'tool_use', id: 'toolu_sub', name: 'Bash', input: { command: 'go test' } },
                4,
                {
                    input_tokens: 100,
                    output_tokens: 900,
                },
                side('a1'),
            ),
            // An unpaired tool_result without an id must not steal the parent's open Bash call.
            user([{ type: 'tool_result', content: 'ok' }], 5, side('a1')),
            assistant('s2', { type: 'text', text: 'Tests pass.' }, 6, undefined, side('a1')),
        ];
        const strip = (items: TranscriptItem[]) =>
            items.map((i) => (i.kind === 'tool' ? { ...i, children: undefined } : i));
        const alone = claudeCodeAdapter(main);
        const mixed = claudeCodeAdapter([
            main[0],
            sidechain[0],
            main[1],
            sidechain[1],
            main[2],
            sidechain[2],
            sidechain[3],
            ...main.slice(3),
        ]);

        expect(strip(mixed)).toEqual(strip(alone));
        expect(mixed.filter((i) => i.kind === 'tool')).toHaveLength(2);
        expect(mixed[1]).toMatchObject({ name: 'Bash', output: 'a.go', usage: { input: 3, output: 30 } });
        const task = mixed[2] as ToolItem;
        expect(kinds(task.children ?? [])).toEqual(['user', 'tool', 'assistant']);
        expect(task.children?.[1]).toMatchObject({ output: 'ok', usage: { input: 100, output: 900 } });
    });
});

describe('helpers', () => {
    it('cleanUserText strips reminders and keeps human text', () => {
        expect(cleanUserText('<system-reminder>x</system-reminder>\nhello')).toBe('hello');
        expect(cleanUserText('<ide_opened_file>a.ts</ide_opened_file> refactor')).toBe('refactor');
    });

    it('toolResultText flattens blocks', () => {
        expect(toolResultText([{ type: 'tool_reference', tool_name: 'WebSearch' }])).toBe('Loaded tool: WebSearch');
        expect(
            toolResultText([
                { type: 'text', text: 'a' },
                { type: 'image', source: {} },
            ]),
        ).toBe('a\n[image]');
    });
});
