import { http, HttpResponse } from 'msw';
import { describe, expect, it, vi } from 'vitest';
import { node } from '../test/fixtures';
import { server } from '../test/server';
import type { ApiChunkReceipt, ApiUploadSession } from './client';
import { backoffMs, isRetryable, uploadFile } from './upload';
import { ApiError } from './client';

const noWait = () => Promise.resolve();

interface Fake {
  bodies: Map<number, string>;
  attempts: Map<number, number>;
  aborted: boolean;
  completed: boolean;
}

/** A fake server for one upload session with the given chunk size. */
function fakeSession(opts: { size: number; chunkSize: number; received?: number[]; failChunk?: (index: number, attempt: number) => number | undefined }): Fake {
  const fake: Fake = { bodies: new Map(), attempts: new Map(), aborted: false, completed: false };
  const chunkCount = Math.max(1, Math.ceil(opts.size / opts.chunkSize));
  const session: ApiUploadSession = {
    id: 'up1',
    guildId: 'g1',
    name: 'clip.mp4',
    size: opts.size,
    chunkSize: opts.chunkSize,
    chunkCount,
    received: opts.received ?? [],
    expiresAt: '2026-12-11T10:00:00Z',
  };
  server.use(
    http.post('/api/guilds/:guildId/uploads', () => HttpResponse.json(session, { status: 201 })),
    http.put<{ index: string }>('/api/uploads/up1/chunks/:index', async ({ request, params }) => {
      const index = Number(params.index);
      const attempt = (fake.attempts.get(index) ?? 0) + 1;
      fake.attempts.set(index, attempt);
      const status = opts.failChunk?.(index, attempt);
      if (status) return HttpResponse.json({ code: status >= 500 ? 'upstream' : 'bad_request', message: `chunk ${index} broke` }, { status });
      fake.bodies.set(index, await request.text());
      const receipt: ApiChunkReceipt = { index, size: fake.bodies.get(index)?.length ?? 0, channelName: `shard-0${index % 4}` };
      return HttpResponse.json(receipt);
    }),
    http.post('/api/uploads/up1/complete', () => {
      fake.completed = true;
      return HttpResponse.json(node({ id: 'up1', name: 'clip.mp4', size: opts.size, chunkCount }), { status: 201 });
    }),
    http.delete('/api/uploads/up1', () => {
      fake.aborted = true;
      return new HttpResponse(null, { status: 204 });
    }),
  );
  return fake;
}

const file = (text: string) => new Blob([text], { type: 'application/octet-stream' });

describe('uploadFile', () => {
  it('slices the file into exact chunks, the last one shorter, and completes', async () => {
    const fake = fakeSession({ size: 10, chunkSize: 4 });
    const stored: ApiChunkReceipt[] = [];
    const n = await uploadFile({ guildId: 'g1', file: file('abcdefghij'), name: 'clip.mp4', sleep: noWait, onChunkStored: (r) => stored.push(r) });

    expect(n.id).toBe('up1');
    expect(fake.completed).toBe(true);
    expect([...fake.bodies.entries()].sort()).toEqual([
      [0, 'abcd'],
      [1, 'efgh'],
      [2, 'ij'],
    ]);
    expect(stored.map((r) => r.index).sort()).toEqual([0, 1, 2]);
    expect(stored.find((r) => r.index === 1)?.channelName).toBe('shard-01');
  });

  it('retries a chunk that hits a transient error', async () => {
    const fake = fakeSession({ size: 8, chunkSize: 4, failChunk: (i, attempt) => (i === 1 && attempt < 3 ? 502 : undefined) });
    const retries = vi.fn();
    await uploadFile({ guildId: 'g1', file: file('abcdefgh'), name: 'clip.mp4', sleep: noWait, onChunkRetry: retries });

    expect(fake.attempts.get(1)).toBe(3);
    expect(retries).toHaveBeenCalledTimes(2);
    expect(fake.bodies.get(1)).toBe('efgh');
    expect(fake.completed).toBe(true);
  });

  it('gives up after the retries and aborts the session on the server', async () => {
    const fake = fakeSession({ size: 8, chunkSize: 4, failChunk: (i) => (i === 0 ? 502 : undefined) });
    await expect(uploadFile({ guildId: 'g1', file: file('abcdefgh'), name: 'clip.mp4', sleep: noWait, retries: 2 })).rejects.toMatchObject({ status: 502 });

    expect(fake.attempts.get(0)).toBe(3);
    expect(fake.completed).toBe(false);
    await vi.waitFor(() => expect(fake.aborted).toBe(true));
  });

  it('does not retry errors that will not go away', async () => {
    const fake = fakeSession({ size: 4, chunkSize: 4, failChunk: () => 400 });
    await expect(uploadFile({ guildId: 'g1', file: file('abcd'), name: 'clip.mp4', sleep: noWait })).rejects.toMatchObject({ status: 400 });
    expect(fake.attempts.get(0)).toBe(1);
  });

  it('skips chunks the server already has', async () => {
    const fake = fakeSession({ size: 12, chunkSize: 4, received: [0, 2] });
    await uploadFile({ guildId: 'g1', file: file('abcdefghijkl'), name: 'clip.mp4', sleep: noWait });
    expect([...fake.bodies.keys()]).toEqual([1]);
    expect(fake.completed).toBe(true);
  });

  it('stops and aborts the session when cancelled', async () => {
    const fake = fakeSession({ size: 8, chunkSize: 4, failChunk: () => 503 });
    const controller = new AbortController();
    const sleep = (_ms: number, signal?: AbortSignal) =>
      new Promise<void>((_resolve, reject) => {
        controller.abort();
        signal?.addEventListener('abort', () => reject(new DOMException('cancelled', 'AbortError')));
        if (signal?.aborted) reject(new DOMException('cancelled', 'AbortError'));
      });
    await expect(uploadFile({ guildId: 'g1', file: file('abcdefgh'), name: 'clip.mp4', signal: controller.signal, sleep })).rejects.toMatchObject({ name: 'AbortError' });
    await vi.waitFor(() => expect(fake.aborted).toBe(true));
    expect(fake.completed).toBe(false);
  });
});

describe('retry policy', () => {
  it('retries network, rate-limit and server errors only', () => {
    expect(isRetryable(new ApiError(0, 'network', 'x'))).toBe(true);
    expect(isRetryable(new ApiError(429, 'internal', 'x'))).toBe(true);
    expect(isRetryable(new ApiError(502, 'upstream', 'x'))).toBe(true);
    expect(isRetryable(new ApiError(400, 'bad_request', 'x'))).toBe(false);
    expect(isRetryable(new ApiError(401, 'unauthorized', 'x'))).toBe(false);
    expect(isRetryable(new Error('x'))).toBe(false);
  });

  it('backs off exponentially up to 8 seconds', () => {
    expect([1, 2, 3, 4, 5, 6].map(backoffMs)).toEqual([500, 1000, 2000, 4000, 8000, 8000]);
  });
});
