import { CHUNK_SIZE, chunkCount, chunkRange } from '../../shared/chunks';

export type JobStatus = 'queued' | 'uploading' | 'done' | 'error';

/**
 * Where one chunk is: waiting, on its way (being sent, encrypted and posted),
 * or stored in Discord (the server answered with a receipt).
 */
export type ChunkState = 'queued' | 'sealing' | 'stored';

export interface UploadJob {
  id: string;
  guildId: string;
  parentId?: string;
  name: string;
  size: number;
  status: JobStatus;
  error?: string;
  /** Bytes per chunk, as the server's upload session says. */
  chunkSize: number;
  chunks: ChunkState[];
  /** Bytes sent so far for chunks whose PUT is in flight. */
  inFlight: Record<number, number>;
}

export type QueueAction =
  | { type: 'add'; jobs: UploadJob[] }
  | { type: 'start'; id: string }
  | { type: 'session'; id: string; chunkSize: number; chunkCount: number; received: number[] }
  | { type: 'chunkStart'; id: string; index: number }
  | { type: 'chunkProgress'; id: string; index: number; loaded: number }
  | { type: 'chunkStored'; id: string; index: number }
  | { type: 'chunkRetry'; id: string; index: number }
  | { type: 'done'; id: string }
  | { type: 'fail'; id: string; error: string }
  | { type: 'dismiss'; id: string }
  | { type: 'clearFinished' };

/** A queued job for a file of `size` bytes, before the server has answered. */
export function newJob(fields: Pick<UploadJob, 'id' | 'guildId' | 'parentId' | 'name' | 'size'>): UploadJob {
  return {
    ...fields,
    status: 'queued',
    chunkSize: CHUNK_SIZE,
    chunks: Array.from({ length: chunkCount(fields.size) }, () => 'queued'),
    inFlight: {},
  };
}

function withoutKey(record: Record<number, number>, key: number): Record<number, number> {
  return Object.fromEntries(Object.entries(record).filter(([k]) => Number(k) !== key));
}

function setChunk(job: UploadJob, index: number, state: ChunkState): ChunkState[] {
  return job.chunks.map((c, i) => (i === index ? state : c));
}

function update(job: UploadJob, action: QueueAction): UploadJob {
  switch (action.type) {
    case 'start':
      return { ...job, status: 'uploading', error: undefined };
    case 'session': {
      const received = new Set(action.received);
      return {
        ...job,
        chunkSize: action.chunkSize,
        chunks: Array.from({ length: action.chunkCount }, (_, i) => (received.has(i) ? 'stored' : 'queued')),
        inFlight: {},
      };
    }
    case 'chunkStart':
      return { ...job, chunks: setChunk(job, action.index, 'sealing'), inFlight: { ...job.inFlight, [action.index]: 0 } };
    case 'chunkProgress':
      if (job.chunks[action.index] !== 'sealing') return job;
      return { ...job, inFlight: { ...job.inFlight, [action.index]: action.loaded } };
    case 'chunkStored':
      return { ...job, chunks: setChunk(job, action.index, 'stored'), inFlight: withoutKey(job.inFlight, action.index) };
    case 'chunkRetry':
      return { ...job, chunks: setChunk(job, action.index, 'queued'), inFlight: withoutKey(job.inFlight, action.index) };
    case 'done':
      return { ...job, status: 'done', chunks: job.chunks.map(() => 'stored'), inFlight: {} };
    case 'fail':
      return { ...job, status: 'error', error: action.error, inFlight: {}, chunks: job.chunks.map((c) => (c === 'sealing' ? 'queued' : c)) };
    default:
      return job;
  }
}

export function queueReducer(jobs: UploadJob[], action: QueueAction): UploadJob[] {
  switch (action.type) {
    case 'add':
      return [...jobs, ...action.jobs];
    case 'dismiss':
      return jobs.filter((j) => j.id !== action.id);
    case 'clearFinished':
      return jobs.filter((j) => j.status === 'queued' || j.status === 'uploading');
    default:
      return jobs.map((j) => (j.id === action.id ? update(j, action) : j));
  }
}

/** Jobs to start now so at most `concurrency` are uploading. */
export function jobsToStart(jobs: UploadJob[], concurrency: number): UploadJob[] {
  const running = jobs.filter((j) => j.status === 'uploading').length;
  return jobs.filter((j) => j.status === 'queued').slice(0, Math.max(0, concurrency - running));
}

export const totalChunks = (job: UploadJob): number => job.chunks.length;

/** Chunks the server has confirmed are stored in Discord. */
export const storedChunks = (job: UploadJob): number => job.chunks.filter((c) => c === 'stored').length;

/** Bytes accounted for: whole stored chunks plus what in-flight PUTs have sent. */
export function bytesSent(job: UploadJob): number {
  const stored = job.chunks.reduce((sum, c, i) => {
    if (c !== 'stored') return sum;
    const [start, end] = chunkRange(i, job.size, job.chunkSize);
    return sum + end - start;
  }, 0);
  return Math.min(job.size, stored + Object.values(job.inFlight).reduce((a, b) => a + b, 0));
}

/**
 * One tile per chunk, or per group of chunks for very large files so the dock
 * never draws more than `maxTiles`. A group is stored when all its chunks
 * are, sealing while any of them is on its way, otherwise queued.
 */
export function tilesFor(job: UploadJob, maxTiles = 96): ChunkState[] {
  const total = job.chunks.length;
  const tiles = Math.min(total, maxTiles);
  const per = total / tiles;
  return Array.from({ length: tiles }, (_, i) => {
    const group = job.chunks.slice(Math.floor(i * per), Math.ceil((i + 1) * per));
    if (group.every((c) => c === 'stored')) return 'stored';
    if (group.some((c) => c === 'sealing')) return 'sealing';
    return 'queued';
  });
}

export function remainingChunks(jobs: UploadJob[]): number {
  return jobs
    .filter((j) => j.status === 'queued' || j.status === 'uploading')
    .reduce((sum, j) => sum + totalChunks(j) - storedChunks(j), 0);
}
