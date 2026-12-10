import { chunkCount, chunksCompleted } from '../../shared/chunks';

export type JobStatus = 'queued' | 'uploading' | 'done' | 'error';

export interface UploadJob {
  id: string;
  guildId: string;
  parentId?: string;
  name: string;
  size: number;
  sent: number;
  status: JobStatus;
  error?: string;
}

export type QueueAction =
  | { type: 'add'; jobs: UploadJob[] }
  | { type: 'start'; id: string }
  | { type: 'progress'; id: string; sent: number }
  | { type: 'done'; id: string }
  | { type: 'fail'; id: string; error: string }
  | { type: 'dismiss'; id: string }
  | { type: 'clearFinished' };

function patch(jobs: UploadJob[], id: string, change: Partial<UploadJob>): UploadJob[] {
  return jobs.map((j) => (j.id === id ? { ...j, ...change } : j));
}

export function queueReducer(jobs: UploadJob[], action: QueueAction): UploadJob[] {
  switch (action.type) {
    case 'add':
      return [...jobs, ...action.jobs];
    case 'start':
      return patch(jobs, action.id, { status: 'uploading', sent: 0 });
    case 'progress':
      return patch(jobs, action.id, { sent: action.sent });
    case 'done': {
      const job = jobs.find((j) => j.id === action.id);
      return patch(jobs, action.id, { status: 'done', sent: job?.size ?? 0 });
    }
    case 'fail':
      return patch(jobs, action.id, { status: 'error', error: action.error });
    case 'dismiss':
      return jobs.filter((j) => j.id !== action.id);
    case 'clearFinished':
      return jobs.filter((j) => j.status === 'queued' || j.status === 'uploading');
  }
}

/** Jobs to start now so at most `concurrency` are uploading. */
export function jobsToStart(jobs: UploadJob[], concurrency: number): UploadJob[] {
  const running = jobs.filter((j) => j.status === 'uploading').length;
  return jobs.filter((j) => j.status === 'queued').slice(0, Math.max(0, concurrency - running));
}

/**
 * Chunks safely in Discord for this job. Bytes sent to our server only become
 * a stored chunk once a full chunk has passed, and the last chunk is only
 * stored when the server answers.
 */
export function storedChunks(job: UploadJob): number {
  const total = chunkCount(job.size);
  if (job.status === 'done') return total;
  if (job.status !== 'uploading') return 0;
  return Math.min(total - 1, chunksCompleted(job.sent, job.size));
}

export type TileState = 'queued' | 'sealing' | 'stored';

/**
 * One tile per chunk, or per group of chunks for very large files so the dock
 * never draws more than `maxTiles`.
 */
export function tilesFor(job: UploadJob, maxTiles = 96): TileState[] {
  const total = chunkCount(job.size);
  const tiles = Math.min(total, maxTiles);
  const per = total / tiles;
  const stored = storedChunks(job);
  return Array.from({ length: tiles }, (_, i) => {
    const end = Math.ceil((i + 1) * per);
    const start = Math.floor(i * per);
    if (stored >= end) return 'stored';
    if (job.status === 'uploading' && stored >= start) return 'sealing';
    return 'queued';
  });
}

export function remainingChunks(jobs: UploadJob[]): number {
  return jobs
    .filter((j) => j.status === 'queued' || j.status === 'uploading')
    .reduce((sum, j) => sum + chunkCount(j.size) - storedChunks(j), 0);
}
