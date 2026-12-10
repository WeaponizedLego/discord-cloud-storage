/** Plaintext bytes per chunk. Must match the server's DCS_CHUNK_SIZE default. */
export const CHUNK_SIZE = 15 * 1024 * 1024;

/** Number of chunk channels the server provisions. */
export const CHANNELS = 4;

/** How many chunks a file of `size` bytes becomes (an empty file is still one message). */
export function chunkCount(size: number): number {
  return Math.max(1, Math.ceil(size / CHUNK_SIZE));
}

/** Chunks fully covered by `sentBytes` of a `size`-byte upload. */
export function chunksCompleted(sentBytes: number, size: number): number {
  const total = chunkCount(size);
  if (sentBytes >= size) return total;
  return Math.min(total, Math.floor(Math.max(0, sentBytes) / CHUNK_SIZE));
}

/** Round-robin channel for chunk `index`, as the server assigns them. */
export const channelFor = (index: number): number => index % CHANNELS;

export const CHANNEL_COLORS = ['var(--acc)', '#FF3D8B', '#3DD6FF', '#FFB13D'] as const;
export const CHANNEL_HEX = ['#C6FF3D', '#FF3D8B', '#3DD6FF', '#FFB13D'] as const;

export function channelColor(index: number): string {
  return CHANNEL_COLORS[channelFor(index)] ?? CHANNEL_COLORS[0];
}
