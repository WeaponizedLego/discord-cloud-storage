import { describe, expect, it } from 'vitest';
import { BIN_X, FLOOR_Y, MAX_CUBES, binFor, cubesFor, cubesLanded, ringPosition, slotFor } from './layout';

describe('shredder layout', () => {
  it('assigns cubes to bins round-robin, like the server assigns channels', () => {
    expect(Array.from({ length: 9 }, (_, i) => binFor(i))).toEqual([0, 1, 2, 3, 0, 1, 2, 3, 0]);
  });

  it('fills each bin three across, then stacks upwards', () => {
    const inBin0 = [0, 4, 8, 12].map(slotFor);
    expect(inBin0.map((s) => s.bin)).toEqual([0, 0, 0, 0]);
    expect(inBin0.slice(0, 3).map((s) => Number((s.x - BIN_X[0]).toFixed(2)))).toEqual([-0.98, 0, 0.98]);
    expect(inBin0[0]?.y).toBeCloseTo(FLOOR_Y + 0.44);
    expect(inBin0[3]?.y).toBeCloseTo((inBin0[0]?.y ?? 0) + 0.92);
  });

  it('caps the cubes drawn for huge files', () => {
    expect(cubesFor(1)).toBe(1);
    expect(cubesFor(12)).toBe(12);
    expect(cubesFor(1800)).toBe(MAX_CUBES);
  });

  it('maps stored chunks onto landed cubes proportionally', () => {
    expect(cubesLanded(0, 12)).toBe(0);
    expect(cubesLanded(6, 12)).toBe(6);
    expect(cubesLanded(900, 1800)).toBe(MAX_CUBES / 2);
    expect(cubesLanded(1800, 1800)).toBe(MAX_CUBES);
    expect(cubesLanded(1799, 1800)).toBe(MAX_CUBES - 1);
  });

  it('keeps a lone chunk at the centre of the ring', () => {
    const p = ringPosition(0, 1, 3);
    expect(p.x).toBeCloseTo(0);
    expect(p.z).toBeCloseTo(0);
  });
});
