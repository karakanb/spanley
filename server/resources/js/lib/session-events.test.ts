import { afterEach, expect, it, vi } from 'vitest';
import { fetchFullEvent } from './session-events';

afterEach(() => {
    vi.unstubAllGlobals();
});

it('shares concurrent loads and releases the full payload after completion', async () => {
    const fetch = vi
        .fn()
        .mockResolvedValueOnce(Response.json({ id: 1, text: 'initial' }))
        .mockResolvedValueOnce(Response.json({ id: 1, text: 'edited' }));
    vi.stubGlobal('fetch', fetch);
    const first = fetchFullEvent(2, 1);
    expect(fetchFullEvent(2, 1)).toBe(first);
    await expect(first).resolves.toMatchObject({ text: 'initial' });
    await expect(fetchFullEvent(2, 1)).resolves.toMatchObject({ text: 'edited' });
    expect(fetch).toHaveBeenCalledTimes(2);
});

it('allows a retry after a missing payload', async () => {
    vi.stubGlobal(
        'fetch',
        vi
            .fn()
            .mockResolvedValueOnce(new Response(null, { status: 503 }))
            .mockResolvedValueOnce(Response.json({ id: 4 })),
    );
    await expect(fetchFullEvent(2, 4)).rejects.toThrow('503');
    await expect(fetchFullEvent(2, 4)).resolves.toMatchObject({ id: 4 });
});
