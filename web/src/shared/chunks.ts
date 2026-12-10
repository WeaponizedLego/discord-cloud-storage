/** Plaintext bytes per chunk. Must match the server's DCS_CHUNK_SIZE default. */
export const CHUNK_SIZE = 15 * 1024 * 1024;

/** Number of chunk channels the server provisions. */
export const CHANNELS = 4;

/** How many chunks a file of `size` bytes becomes (an empty file is still one message). */
export function chunkCount(size: number): number {
  return Math.max(1, Math.ceil(size / CHUNK_SIZE));
}

/**
 * Byte range [start, end) of chunk `index` in a `size`-byte file: every chunk
 * is exactly `chunkSize` bytes except the last, which may be shorter (and is
 * empty for an empty file).
 */
export function chunkRange(index: number, size: number, chunkSize = CHUNK_SIZE): [number, number] {
  const start = Math.min(index * chunkSize, size);
  return [start, Math.min(start + chunkSize, size)];
}

/** Round-robin channel for chunk `index`, as the server assigns them. */
export const channelFor = (index: number): number => index % CHANNELS;

export const CHANNEL_COLORS = ['var(--acc)', '#FF3D8B', '#3DD6FF', '#FFB13D'] as const;
export const CHANNEL_HEX = ['#C6FF3D', '#FF3D8B', '#3DD6FF', '#FFB13D'] as const;

export function channelColor(index: number): string {
  return CHANNEL_COLORS[channelFor(index)] ?? CHANNEL_COLORS[0];
}
