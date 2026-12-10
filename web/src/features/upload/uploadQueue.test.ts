import { describe, expect, it } from 'vitest';
import { CHUNK_SIZE } from '../../shared/chunks';
import { jobsToStart, queueReducer, remainingChunks, storedChunks, tilesFor, type UploadJob } from './uploadQueue';

const job = (over: Partial<UploadJob> = {}): UploadJob => ({
  id: 'j',
  guildId: 'g',
  name: 'clip.mp4',
  size: CHUNK_SIZE * 3,
  sent: 0,
  status: 'uploading',
  ...over,
});

describe('progress → chunk tiles', () => {
  it('queues everything before bytes flow, with the first chunk sealing', () => {
    expect(tilesFor(job())).toEqual(['sealing', 'queued', 'queued']);
  });

  it('marks a chunk stored once all its bytes passed', () => {
    expect(tilesFor(job({ sent: CHUNK_SIZE + 10 }))).toEqual(['stored', 'sealing', 'queued']);
  });

  it('keeps the last chunk sealing until the server answers', () => {
    expect(tilesFor(job({ sent: CHUNK_SIZE * 3 }))).toEqual(['stored', 'stored', 'sealing']);
    expect(storedChunks(job({ sent: CHUNK_SIZE * 3 }))).toBe(2);
  });

  it('is all stored when done and all queued when waiting', () => {
    expect(tilesFor(job({ status: 'done' }))).toEqual(['stored', 'stored', 'stored']);
    expect(tilesFor(job({ status: 'queued' }))).toEqual(['queued', 'queued', 'queued']);
  });

  it('groups chunks into at most maxTiles tiles for huge files', () => {
    const big = job({ size: CHUNK_SIZE * 1000, sent: CHUNK_SIZE * 500 });
    const tiles = tilesFor(big, 100);
    expect(tiles).toHaveLength(100);
    expect(tiles.filter((t) => t === 'stored')).toHaveLength(50);
    expect(tiles[50]).toBe('sealing');
  });

  it('shows a tiny file as one tile', () => {
    expect(tilesFor(job({ size: 12, status: 'done' }))).toEqual(['stored']);
  });
});

describe('queue', () => {
  it('runs the reducer lifecycle', () => {
    let q = queueReducer([], { type: 'add', jobs: [job({ id: 'a', status: 'queued' }), job({ id: 'b', status: 'queued' })] });
    q = queueReducer(q, { type: 'start', id: 'a' });
    q = queueReducer(q, { type: 'progress', id: 'a', sent: 42 });
    expect(q[0]).toMatchObject({ status: 'uploading', sent: 42 });
    q = queueReducer(q, { type: 'done', id: 'a' });
    expect(q[0]).toMatchObject({ status: 'done', sent: CHUNK_SIZE * 3 });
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
    expect(remainingChunks([job({ sent: CHUNK_SIZE }), job({ id: 'x', status: 'done' }), job({ id: 'y', status: 'queued' })])).toBe(5);
  });
});
