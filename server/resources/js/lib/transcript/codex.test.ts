import { describe, expect, it } from 'vitest';
import type { TraceEvent } from '@/types';
import { codexAdapter } from './codex';
import type { ToolItem, TranscriptItem } from './types';

let nextId = 1;
function ev(line: Record<string, unknown>, extra: Partial<TraceEvent> = {}): TraceEvent {
    const id = nextId++;
    return {
        id,
        sequence: id,
        event_key: `off:${id}`,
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
        source_offset: id,
        occurred_at: (line.timestamp as string) ?? '2026-01-01T00:00:00.000Z',
        resolved_payload: line,
        ...extra,
    };
}

const t = (s: number) => `2026-01-01T10:00:${String(s).padStart(2, '0')}.000Z`;
const ri = (s: number, payload: Record<string, unknown>) => ev({ timestamp: t(s), type: 'response_item', payload });
const em = (s: number, payload: Record<string, unknown>) => ev({ timestamp: t(s), type: 'event_msg', payload });
const userMsg = (s: number, ...texts: string[]) =>
    ri(s, { type: 'message', role: 'user', content: texts.map((text) => ({ type: 'input_text', text })) });
const assistantMsg = (s: number, text: string, id?: string) =>
    ri(s, { type: 'message', role: 'assistant', id, content: [{ type: 'output_text', text }] });
const usageRecord = (s: number, input: number, output: number, cached = 0) =>
    ev({
        timestamp: t(s),
        type: 'token_usage_record',
        payload: { model: 'gpt-x', usage: { input_tokens: input, output_tokens: output, cached_input_tokens: cached } },
    });

const kinds = (items: TranscriptItem[]) => items.map((i) => i.kind);
const tools = (items: TranscriptItem[]) => items.filter((i): i is ToolItem => i.kind === 'tool');

describe('codexAdapter', () => {
    it('keeps human prompts and drops injected / developer messages', () => {
        const items = codexAdapter([
            ev({ timestamp: t(0), type: 'session_meta', payload: { id: 's', cwd: '/w' } }),
            ri(1, { type: 'message', role: 'developer', content: [{ type: 'input_text', text: 'You are Codex' }] }),
            userMsg(
                2,
                '# AGENTS.md instructions for /w\n\n<INSTRUCTIONS>be nice</INSTRUCTIONS>',
                '<environment_context>\n  <cwd>/w</cwd>\n</environment_context>',
            ),
            ev({ timestamp: t(3), type: 'turn_context', payload: { model: 'gpt-x', cwd: '/w' } }),
            userMsg(
                4,
                '<system_instruction>\nYou are inside an app.\n</system_instruction>\n\n<system_instruction>\nAttached files.\n</system_instruction>\n\nPlease review the diff',
            ),
            em(5, {
                type: 'item_completed',
                item: {
                    id: 'item-1',
                    type: 'UserMessage',
                    content: [{ type: 'text', text: 'Please review the diff' }],
                },
            }),
            em(5, { type: 'user_message', message: 'Please review the diff' }),
            ev({ timestamp: t(6), type: 'world_state', state: {}, full: true }),
        ]);
        expect(items).toHaveLength(1);
        expect(items[0]).toMatchObject({ kind: 'user', text: 'Please review the diff' });
    });

    it('uses event_msg user_message when no response item carries the prompt', () => {
        const items = codexAdapter([em(1, { type: 'user_message', message: 'hello there' })]);
        expect(items).toEqual([expect.objectContaining({ kind: 'user', text: 'hello there' })]);
    });

    it('maps assistant text and reasoning summaries, skipping empty reasoning', () => {
        const items = codexAdapter([
            userMsg(1, 'go'),
            ri(2, { type: 'reasoning', id: 'rs_1', summary: [], encrypted_content: 'xxx' }),
            ri(3, { type: 'reasoning', id: 'rs_2', summary: [{ type: 'summary_text', text: '**Planning**' }] }),
            assistantMsg(4, 'Done.', 'msg_1'),
            em(4, {
                type: 'item_completed',
                item: { id: 'msg_1', type: 'AgentMessage', content: [{ type: 'Text', text: 'Done.' }] },
            }),
            em(4, { type: 'agent_message', message: 'Done.' }),
            em(5, { type: 'task_complete', last_agent_message: 'Done.' }),
        ]);
        expect(kinds(items)).toEqual(['user', 'thinking', 'assistant']);
        expect(items[1]).toMatchObject({ text: '**Planning**' });
        expect(items[2]).toMatchObject({ text: 'Done.' });
    });

    it('pairs function calls with outputs by call_id, including parallel calls and errors', () => {
        const items = codexAdapter([
            ev({ timestamp: t(0), type: 'turn_context', payload: { model: 'gpt-x' } }),
            userMsg(1, 'list files'),
            ri(2, {
                type: 'function_call',
                name: 'exec_command',
                call_id: 'c1',
                arguments: '{"cmd":"ls -la","workdir":"/w"}',
            }),
            ri(2, {
                type: 'function_call',
                name: 'shell',
                call_id: 'c2',
                arguments: '{"command":["bash","-lc","cat missing.txt"]}',
            }),
            ri(3, {
                type: 'function_call_output',
                call_id: 'c2',
                output: '{"output":"cat: missing.txt: No such file","metadata":{"exit_code":1,"duration_seconds":0.1}}',
            }),
            ri(4, {
                type: 'function_call_output',
                call_id: 'c1',
                output: 'Chunk ID: ab12\nWall time: 0.0100 seconds\nProcess exited with code 0\nOriginal token count: 3\nOutput:\na.txt\nb.txt',
            }),
        ]);
        const [ls, cat] = tools(items);
        expect(ls).toMatchObject({
            name: 'exec_command',
            category: 'shell',
            callId: 'c1',
            input: { cmd: 'ls -la', workdir: '/w' },
            summary: 'ls -la',
            output: 'a.txt\nb.txt',
            endedAt: t(4),
            model: 'gpt-x',
        });
        expect(ls.isError).toBeUndefined();
        expect(cat).toMatchObject({ summary: 'cat missing.txt', isError: true, endedAt: t(3) });
        expect(cat.output).toContain('No such file');
        expect(cat.output).toContain('Exit code: 1');
        expect(items.filter((i) => i.kind === 'tool')).toHaveLength(2);
    });

    it('summarizes exec cells and cleans their output blocks', () => {
        const items = codexAdapter([
            userMsg(1, 'check'),
            ri(2, {
                type: 'custom_tool_call',
                name: 'exec',
                call_id: 'c1',
                input: 'const r = await Promise.allSettled([tools.exec_command({cmd:"git status --short"}), tools.mcp__srv__Diff({})]);',
            }),
            ri(3, {
                type: 'custom_tool_call_output',
                call_id: 'c1',
                output: [
                    { type: 'input_text', text: 'Script completed\nWall time 0.1 seconds\nOutput:\n' },
                    {
                        type: 'input_text',
                        text: '{"status":"fulfilled","value":{"chunk_id":"x","wall_time_seconds":0.1,"exit_code":0,"output":" M a.ts\\n"}}',
                    },
                    {
                        type: 'input_text',
                        text: '{"status":"fulfilled","value":{"content":[{"type":"text","text":"no diff comments"}]}}',
                    },
                    { type: 'input_image', image_url: 'data:image/png;base64,AAAA' },
                ],
            }),
        ]);
        const [cell] = tools(items);
        expect(cell).toMatchObject({ name: 'exec', category: 'shell', summary: 'git status --short' });
        expect(cell.output).toBe(' M a.ts\n\nno diff comments\n[image]');
        expect(cell.isError).toBeUndefined();
    });

    it('reads older rollouts whose items are bare lines rather than response_item wrappers', () => {
        const items = codexAdapter([
            ev({ id: 'a1c89fe6', instructions: '# AGENTS.md', git: { branch: 'main' } }),
            ev({ record_type: 'state' }),
            ev({ type: 'message', role: 'user', content: [{ type: 'input_text', text: 'run the tests' }] }),
            ev({ type: 'reasoning', id: 'rs_1', summary: [{ type: 'summary_text', text: 'Running them' }] }),
            ev({
                type: 'function_call',
                name: 'shell',
                call_id: 'c1',
                arguments: '{"command":["bash","-lc","make test"]}',
            }),
            ev({
                type: 'function_call_output',
                call_id: 'c1',
                output: '{"output":"ok\\n","metadata":{"exit_code":0}}',
            }),
            ev({ type: 'message', role: 'assistant', content: [{ type: 'output_text', text: 'All green.' }] }),
        ]);
        expect(kinds(items)).toEqual(['user', 'thinking', 'tool', 'assistant']);
        expect(tools(items)[0]).toMatchObject({ name: 'shell', summary: 'make test', output: 'ok\n' });
    });

    it('summarizes an exec cell whose command lost its closing quote to clipping, quickly', () => {
        const input =
            'text(await tools.exec_command({cmd:`python3 fix.py\n' + "s.replace('a\\\\nb', 'c')\n".repeat(400);
        const t0 = performance.now();
        const [cell] = tools(
            codexAdapter([userMsg(1, 'go'), ri(2, { type: 'custom_tool_call', name: 'exec', call_id: 'c1', input })]),
        );
        expect(performance.now() - t0).toBeLessThan(500);
        expect(cell).toMatchObject({ name: 'exec', summary: 'python3 fix.py' });
    });

    it('maps namespaced MCP calls, apply_patch and web search', () => {
        const items = codexAdapter([
            userMsg(1, 'x'),
            ri(2, {
                type: 'function_call',
                namespace: 'mcp__computer_use',
                name: 'click',
                call_id: 'c1',
                arguments: '{"app":"Finder","x":1}',
            }),
            ri(3, {
                type: 'function_call_output',
                call_id: 'c1',
                output: 'Wall time: 1.0 seconds\nOutput:\n[{"type":"text","text":"clicked"}]',
            }),
            ri(4, {
                type: 'custom_tool_call',
                name: 'apply_patch',
                call_id: 'c2',
                input: '*** Begin Patch\n*** Update File: src/a.ts\n@@\n-a\n+b\n*** End Patch',
            }),
            ri(5, {
                type: 'web_search_call',
                id: 'ws_1',
                status: 'completed',
                action: { type: 'search', query: 'vitest docs' },
            }),
            em(5, { type: 'item_completed', item: { id: 'ws_1', type: 'WebSearch', query: 'vitest docs' } }),
        ]);
        const [click, patch, web] = tools(items);
        expect(click).toMatchObject({
            name: 'mcp__computer_use__click',
            category: 'mcp',
            summary: 'app=Finder x=1',
            output: 'clicked',
        });
        expect(patch).toMatchObject({ name: 'apply_patch', category: 'write', summary: 'src/a.ts' });
        expect(web).toMatchObject({ name: 'web_search', category: 'web', summary: 'vitest docs' });
        expect(tools(items)).toHaveLength(3);
    });

    it('drops noise and emits interruptions, errors and compaction as system items', () => {
        const items = codexAdapter([
            em(1, { type: 'task_started', turn_id: 't' }),
            em(2, { type: 'thread_settings_applied', thread_settings: {} }),
            ev({ timestamp: t(3), type: 'inter_agent_communication_metadata', payload: { trigger_turn: true } }),
            ri(4, { type: 'additional_tools', role: 'developer', tools: [] }),
            em(5, { type: 'turn_aborted', reason: 'interrupted' }),
            em(6, { type: 'error', message: 'stream disconnected' }),
            em(7, { type: 'item_completed', item: { id: 'cc1', type: 'ContextCompaction' } }),
            ev({ _truncated: true, original_bytes: 1000000, preview: '' }),
        ]);
        expect(items.map((i) => (i.kind === 'system' ? `${i.label}:${i.level}` : i.kind))).toEqual([
            'Interrupted:warning',
            'Error:error',
            'Context compacted:info',
        ]);
    });

    it('attaches usage once per response, to its first item', () => {
        const items = codexAdapter([
            userMsg(1, 'go'),
            ri(2, { type: 'reasoning', id: 'rs_1', summary: [{ type: 'summary_text', text: 'think' }] }),
            assistantMsg(3, 'Looking.'),
            ri(3, { type: 'function_call', name: 'exec_command', call_id: 'c1', arguments: '{"cmd":"ls"}' }),
            usageRecord(4, 1000, 50, 800),
            em(4, { type: 'token_count', info: { last_token_usage: { input_tokens: 1000, output_tokens: 50 } } }),
            ri(5, { type: 'function_call_output', call_id: 'c1', output: 'ok' }),
            assistantMsg(6, 'All good.'),
            usageRecord(7, 1200, 20),
        ]);
        const withUsage = items.filter((i) => 'usage' in i && i.usage);
        expect(withUsage).toHaveLength(2);
        expect(items[2]).toMatchObject({
            kind: 'assistant',
            text: 'Looking.',
            usage: { input: 200, output: 50, cacheRead: 800 },
        });
        expect(items[3]).toMatchObject({ kind: 'tool' });
        expect((items[3] as ToolItem).usage).toBeUndefined();
        expect(items[4]).toMatchObject({ kind: 'assistant', text: 'All good.', usage: { input: 1200, output: 20 } });
    });

    it('falls back to token_count usage when there are no usage records', () => {
        const items = codexAdapter([
            userMsg(1, 'go'),
            assistantMsg(2, 'hi'),
            em(3, { type: 'token_count', info: { last_token_usage: { input_tokens: 10, output_tokens: 2 } } }),
            em(4, { type: 'token_count', info: { last_token_usage: { input_tokens: 10, output_tokens: 2 } } }),
        ]);
        expect(items[1]).toMatchObject({ usage: { input: 10, output: 2 } });
    });

    it('de-duplicates history inherited by a sub-agent rollout and orders by timestamp', () => {
        const parent = [
            userMsg(1, 'build it'),
            ri(2, {
                type: 'function_call',
                id: 'fc_1',
                name: 'spawn_agent',
                call_id: 'c1',
                arguments: '{"task_name":"winter","message":"enc"}',
            }),
            ri(3, { type: 'function_call_output', call_id: 'c1', output: '{"task_name":"/root/winter"}' }),
        ];
        // The child file replays the parent's history (same ids), interleaved by sequence with the parent.
        const child = [
            ev({
                timestamp: t(9),
                type: 'response_item',
                payload: {
                    type: 'message',
                    role: 'user',
                    id: 'msg_u',
                    content: [{ type: 'input_text', text: 'build it' }],
                },
            }),
            ev({
                timestamp: t(9),
                type: 'response_item',
                payload: { type: 'function_call', id: 'fc_1', name: 'spawn_agent', call_id: 'c1', arguments: '{}' },
            }),
            ev({
                timestamp: t(9),
                type: 'response_item',
                payload: { type: 'function_call_output', call_id: 'c1', output: 'dup' },
            }),
        ];
        (parent[0].resolved_payload as { payload: Record<string, unknown> }).payload.id = 'msg_u';
        const items = codexAdapter([child[0], parent[0], child[1], parent[1], child[2], parent[2]]);
        expect(kinds(items)).toEqual(['user', 'tool']);
        expect(tools(items)[0]).toMatchObject({
            name: 'spawn_agent',
            category: 'task',
            summary: 'winter',
            output: '{"task_name":"/root/winter"}',
        });
        expect(new Set(items.map((i) => i.id)).size).toBe(items.length);
    });

    it('folds the compaction summary response into one compaction item', () => {
        const compactionOutput = (s: number, payload: Record<string, unknown>) =>
            ev({ timestamp: t(s), type: 'response_item', payload, metadata: { compaction_output: true } });
        const items = codexAdapter([
            userMsg(1, 'go'),
            assistantMsg(2, 'Working.'),
            usageRecord(3, 10, 1),
            compactionOutput(4, { type: 'reasoning', id: 'rs_c', summary: [{ type: 'summary_text', text: 'x' }] }),
            compactionOutput(4, {
                type: 'message',
                role: 'assistant',
                id: 'msg_c',
                content: [{ type: 'output_text', text: '## Task\nSummary' }],
            }),
            usageRecord(5, 500, 100),
            em(6, { type: 'item_completed', item: { id: 'cc1', type: 'ContextCompaction' } }),
        ]);
        expect(kinds(items)).toEqual(['user', 'assistant', 'system']);
        expect(items[2]).toMatchObject({ label: 'Context compacted', text: '## Task\nSummary' });
        expect(items[1]).toMatchObject({ usage: { input: 10, output: 1 } });
    });

    it('never throws on odd shapes', () => {
        const odd = [
            ev({}),
            ev({ type: 'response_item' }),
            ev({ type: 'response_item', payload: { type: 'function_call_output', call_id: 'nope', output: 5 } }),
            ev({ type: 'event_msg', payload: { type: 'item_completed', item: null } }),
            ev({ type: 'response_item', payload: { type: 'message', role: 'user', content: 'plain string' } }),
        ];
        odd.push({ ...ev({}), resolved_payload: 'not json' });
        expect(() => codexAdapter(odd)).not.toThrow();
    });
});
