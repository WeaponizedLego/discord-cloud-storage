import { describe, expect, it } from 'vitest';
import { CHUNK_SIZE, channelFor, chunkCount, chunksCompleted } from './chunks';

describe('chunk maths', () => {
  it('uses 15 MiB chunks', () => {
    expect(CHUNK_SIZE).toBe(15_728_640);
  });

  it.each([
    [0, 1],
    [1, 1],
    [CHUNK_SIZE, 1],
    [CHUNK_SIZE + 1, 2],
    [182_400_000, 12],
    [340_000_000, 22],
  ])('a %d byte file is %d chunks', (size, chunks) => {
    expect(chunkCount(size)).toBe(chunks);
  });

  it('counts only full chunks while bytes are in flight', () => {
    const size = CHUNK_SIZE * 3;
    expect(chunksCompleted(0, size)).toBe(0);
    expect(chunksCompleted(CHUNK_SIZE - 1, size)).toBe(0);
    expect(chunksCompleted(CHUNK_SIZE, size)).toBe(1);
    expect(chunksCompleted(size, size)).toBe(3);
    expect(chunksCompleted(size * 2, size)).toBe(3);
    expect(chunksCompleted(-10, size)).toBe(0);
  });

  it('assigns channels round-robin', () => {
    expect([0, 1, 2, 3, 4, 5].map(channelFor)).toEqual([0, 1, 2, 3, 0, 1]);
  });
});
