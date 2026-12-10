import { describe, expect, it } from 'vitest';
import { CHUNK_SIZE } from '../../shared/chunks';
import { bytesSent, jobsToStart, newJob, queueReducer, remainingChunks, storedChunks, tilesFor, type QueueAction, type UploadJob } from './uploadQueue';

const job = (over: Partial<UploadJob> = {}): UploadJob => ({
  ...newJob({ id: 'j', guildId: 'g', name: 'clip.mp4', size: CHUNK_SIZE * 3 }),
  status: 'uploading',
  ...over,
});

const run = (start: UploadJob, ...actions: QueueAction[]): UploadJob => {
  const [out] = actions.reduce<UploadJob[]>((q, a) => queueReducer(q, a), [start]);
  if (!out) throw new Error('job vanished');
  return out;
};

describe('chunk tiles follow receipts', () => {
  it('starts with every chunk queued', () => {
    expect(tilesFor(job())).toEqual(['queued', 'queued', 'queued']);
  });

  it('shows a chunk sealing while its PUT is in flight, however many bytes went', () => {
    const j = run(job(), { type: 'chunkStart', id: 'j', index: 1 }, { type: 'chunkProgress', id: 'j', index: 1, loaded: CHUNK_SIZE });
    expect(tilesFor(j)).toEqual(['queued', 'sealing', 'queued']);
    expect(storedChunks(j)).toBe(0);
  });

  it('marks a chunk stored only when its receipt arrives, in any order', () => {
    const j = run(
      job(),
      { type: 'chunkStart', id: 'j', index: 0 },
      { type: 'chunkStart', id: 'j', index: 2 },
      { type: 'chunkStored', id: 'j', index: 2 },
    );
    expect(tilesFor(j)).toEqual(['sealing', 'queued', 'stored']);
    expect(storedChunks(j)).toBe(1);
  });

  it('puts a retried chunk back in the queue', () => {
    const j = run(job(), { type: 'chunkStart', id: 'j', index: 0 }, { type: 'chunkRetry', id: 'j', index: 0 });
    expect(tilesFor(j)[0]).toBe('queued');
    expect(j.inFlight).toEqual({});
  });

  it('takes chunk count, size and already-received chunks from the session', () => {
    const j = run(job({ size: 1000 }), { type: 'session', id: 'j', chunkSize: 256, chunkCount: 4, received: [1, 3] });
    expect(tilesFor(j)).toEqual(['queued', 'stored', 'queued', 'stored']);
  });

  it('groups chunks into at most maxTiles tiles for huge files', () => {
    const big = job({ size: CHUNK_SIZE * 1000, chunks: Array.from({ length: 1000 }, (_, i) => (i < 500 ? 'stored' : 'queued')) });
    const tiles = tilesFor(big, 100);
    expect(tiles).toHaveLength(100);
    expect(tiles.filter((t) => t === 'stored')).toHaveLength(50);
    expect(tiles[50]).toBe('queued');
  });

  it('sums whole stored chunks and in-flight bytes', () => {
    const j = run(
      job({ size: CHUNK_SIZE * 2 + 10 }),
      { type: 'session', id: 'j', chunkSize: CHUNK_SIZE, chunkCount: 3, received: [] },
      { type: 'chunkStored', id: 'j', index: 2 },
      { type: 'chunkStart', id: 'j', index: 0 },
      { type: 'chunkProgress', id: 'j', index: 0, loaded: 100 },
    );
    expect(bytesSent(j)).toBe(10 + 100);
  });
});

describe('queue', () => {
  it('runs the reducer lifecycle', () => {
    let q = queueReducer([], { type: 'add', jobs: [newJob({ id: 'a', guildId: 'g', name: 'a', size: CHUNK_SIZE * 3 }), newJob({ id: 'b', guildId: 'g', name: 'b', size: 5 })] });
    q = queueReducer(q, { type: 'start', id: 'a' });
    expect(q[0]).toMatchObject({ status: 'uploading' });
    q = queueReducer(q, { type: 'done', id: 'a' });
    expect(q[0] && storedChunks(q[0])).toBe(3);
    q = queueReducer(q, { type: 'fail', id: 'b', error: 'nope' });
    expect(q[1]).toMatchObject({ status: 'error', error: 'nope' });
    expect(queueReducer(q, { type: 'clearFinished' })).toEqual([]);
    expect(queueReducer(q, { type: 'dismiss', id: 'a' }).map((j) => j.id)).toEqual(['b']);
  });

  it('starts jobs up to the concurrency limit', () => {
    const q = [job({ id: 'a' }), job({ id: 'b', status: 'queued' }), job({ id: 'c', status: 'queued' }), job({ id: 'd', status: 'queued' })];
    expect(jobsToStart(q, 2).map((j) => j.id)).toEqual(['b']);
    expect(jobsToStart(q, 1)).toEqual([]);
  });

  it('counts chunks left across active jobs', () => {
    const halfway = run(job(), { type: 'chunkStored', id: 'j', index: 0 });
    expect(remainingChunks([halfway, job({ id: 'x', status: 'done' }), job({ id: 'y', status: 'queued' })])).toBe(5);
  });
});
