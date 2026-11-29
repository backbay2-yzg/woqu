import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError, setUnauthorizedHandler, streamSSE } from './api';

function makeSSEStream(chunks: string[]): ReadableStream<Uint8Array> {
  const encoder = new TextEncoder();
  return new ReadableStream<Uint8Array>({
    start(controller) {
      for (const c of chunks) {
        controller.enqueue(encoder.encode(c));
      }
      controller.close();
    },
  });
}

describe('api client & SSE streaming', () => {
  const originalFetch = globalThis.fetch;

  beforeEach(() => {
    setUnauthorizedHandler(null);
  });

  afterEach(() => {
    globalThis.fetch = originalFetch;
    setUnauthorizedHandler(null);
    vi.restoreAllMocks();
  });

  it('parses chunked SSE events including CRLF, multi-line data, JSON and plain text', async () => {
    globalThis.fetch = vi.fn().mockResolvedValue(
      new Response(
        makeSSEStream([
          'event: thinking\r\ndata: {"text":"先思考"}\r\n\r\n',
          'event: delta\ndata: {"text":"你好"}\n\nevent: del',
          'ta\ndata: {"text":"世界"}\n\n',
          'data: plain-line\n\n',
          'event: done\ndata: {"ok":true}',
        ]),
        { status: 200, headers: { 'Content-Type': 'text/event-stream' } },
      ),
    );

    const events: Array<{ event: string; data: unknown }> = [];
    await streamSSE('/api/v1/ai/stream', { prompt: 'hi' }, {
      onEvent: (event, data) => events.push({ event, data }),
    });

    expect(events).toEqual([
      { event: 'thinking', data: { text: '先思考' } },
      { event: 'delta', data: { text: '你好' } },
      { event: 'delta', data: { text: '世界' } },
      { event: 'message', data: 'plain-line' },
      { event: 'done', data: { ok: true } },
    ]);
  });

  it('invokes unauthorizedHandler on 401 for protected endpoints but not auth/public endpoints', async () => {
    const onUnauth = vi.fn();
    setUnauthorizedHandler(onUnauth);

    globalThis.fetch = vi.fn().mockImplementation(async () =>
      new Response(JSON.stringify({ error: 'unauthorized' }), {
        status: 401,
        headers: { 'Content-Type': 'application/json' },
      }),
    );

    await expect(api.getPagesTree()).rejects.toThrow(ApiError);
    expect(onUnauth).toHaveBeenCalledTimes(1);

    await expect(streamSSE('/api/v1/ai/stream', {}, { onEvent: () => {} })).rejects.toThrow(ApiError);
    expect(onUnauth).toHaveBeenCalledTimes(2);

    // Login & public share 401 must NOT trigger global logout handler
    await expect(api.authLogin('wrong')).rejects.toThrow(ApiError);
    await expect(api.verifyPublicShare('tok', 'wrong')).rejects.toThrow(ApiError);
    expect(onUnauth).toHaveBeenCalledTimes(2);
  });

  it('downloads backup via POST /api/v1/backup/download with credentials and extracts filename', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(new Blob(['PK-zip-data'], { type: 'application/zip' }), {
        status: 200,
        headers: {
          'Content-Disposition': 'attachment; filename="woqu-2026.zip"',
        },
      }),
    );
    globalThis.fetch = fetchMock;

    const { blob, filename } = await api.downloadBackup();
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/backup/download', {
      method: 'POST',
      credentials: 'include',
    });
    expect(filename).toBe('woqu-2026.zip');
    expect(blob.size).toBeGreaterThan(0);
  });

  it('parses HTTP 409 conflict payload into ApiError with code and currentUpdatedAt', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(
        JSON.stringify({
          error: 'page was modified by another session',
          code: 'conflict',
          current_updated_at: '2026-11-29T12:00:00Z',
        }),
        { status: 409, headers: { 'Content-Type': 'application/json' } },
      ),
    );
    globalThis.fetch = fetchMock;

    let caught: unknown;
    try {
      await api.updatePage(
        'page-1',
        { title: 'Draft' },
        { expected_updated_at: '2026-11-29T11:55:00Z' },
      );
    } catch (err) {
      caught = err;
    }

    expect(caught).toBeInstanceOf(ApiError);
    const apiErr = caught as ApiError;
    expect(apiErr.status).toBe(409);
    expect(apiErr.code).toBe('conflict');
    expect(apiErr.currentUpdatedAt).toBe('2026-11-29T12:00:00Z');
    expect(apiErr.message).toBe('page was modified by another session');

    const [, init] = fetchMock.mock.calls[0];
    expect(JSON.parse(init.body)).toEqual({
      title: 'Draft',
      expected_updated_at: '2026-11-29T11:55:00Z',
    });
  });

  it('omits expected_updated_at on force updatePage and runs cleanupOrphanAssets', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ id: 'page-1', updated_at: '2026-11-29T12:05:00Z' }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ deleted_count: 3, freed_bytes: 20480 }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      );
    globalThis.fetch = fetchMock;

    const updated = await api.updatePage('page-1', { title: 'Forced' });
    expect(updated.updated_at).toBe('2026-11-29T12:05:00Z');
    const [, patchInit] = fetchMock.mock.calls[0];
    expect(JSON.parse(patchInit.body)).toEqual({ title: 'Forced' });

    const gc = await api.cleanupOrphanAssets();
    expect(gc).toEqual({ deleted_count: 3, freed_bytes: 20480 });
    expect(fetchMock.mock.calls[1][0]).toBe('/api/v1/assets/cleanup?force=1');
    expect(fetchMock.mock.calls[1][1]).toMatchObject({ method: 'POST', credentials: 'include' });
  });
});
