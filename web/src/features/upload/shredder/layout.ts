/** Pure geometry for the shredder scene, kept apart from three.js so it can be tested. */

export const BIN_X = [-6, -2, 2, 6] as const;
export const FLOOR_Y = -5.32;
export const CUBE = 0.88;
/** Most cubes drawn at once; bigger files map several chunks onto one cube. */
export const MAX_CUBES = 36;

export function cubesFor(chunks: number): number {
  return Math.max(1, Math.min(chunks, MAX_CUBES));
}

/** Round-robin, like the server's channel assignment. */
export function binFor(i: number): number {
  return i % BIN_X.length;
}

/** Resting place of cube `i`: rows of three per bin, stacked upwards. */
export function slotFor(i: number): { bin: number; x: number; y: number } {
  const bin = binFor(i);
  const k = Math.floor(i / BIN_X.length);
  return {
    bin,
    x: (BIN_X[bin] ?? 0) + ((k % 3) - 1) * 0.98,
    y: FLOOR_Y + CUBE / 2 + Math.floor(k / 3) * 0.92,
  };
}

/** Where cube `i` of `n` orbits while it is being sealed. */
export function ringPosition(i: number, n: number, t: number): { x: number; y: number; z: number } {
  const a = (i / n) * Math.PI * 2 + t * 0.9;
  const rad = n === 1 ? 0 : Math.min(4.6, 1.6 + n * 0.16);
  return { x: Math.cos(a) * rad, y: 2.4 + Math.sin(a * 2 + t) * 0.35, z: Math.sin(a) * rad * 0.55 };
}

/** How many cubes may drop, given how many real chunks are stored. */
export function cubesLanded(storedChunks: number, totalChunks: number): number {
  const cubes = cubesFor(totalChunks);
  if (storedChunks >= totalChunks) return cubes;
  return Math.floor((Math.max(0, storedChunks) / totalChunks) * cubes);
}
