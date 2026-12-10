import { describe, expect, it } from 'vitest';
import { CHUNK_SIZE, channelFor, chunkCount, chunkRange } from './chunks';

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

  it('slices chunks of exactly chunkSize bytes, the last one shorter', () => {
    const size = CHUNK_SIZE * 2 + 5;
    expect(chunkRange(0, size)).toEqual([0, CHUNK_SIZE]);
    expect(chunkRange(1, size)).toEqual([CHUNK_SIZE, CHUNK_SIZE * 2]);
    expect(chunkRange(2, size)).toEqual([CHUNK_SIZE * 2, size]);
  });

  it('covers the whole file with no gaps for any chunk size', () => {
    for (const [size, chunkSize] of [[1000, 64], [1024, 256], [7, 10], [0, 10]] as const) {
      let next = 0;
      for (let i = 0; i < Math.max(1, Math.ceil(size / chunkSize)); i++) {
        const [start, end] = chunkRange(i, size, chunkSize);
        expect(start).toBe(next);
        expect(end - start).toBeLessThanOrEqual(chunkSize);
        next = end;
      }
      expect(next).toBe(size);
    }
  });

  it('gives an empty file one empty chunk', () => {
    expect(chunkRange(0, 0)).toEqual([0, 0]);
  });

  it('assigns channels round-robin', () => {
    expect([0, 1, 2, 3, 4, 5].map(channelFor)).toEqual([0, 1, 2, 3, 0, 1]);
  });
});
