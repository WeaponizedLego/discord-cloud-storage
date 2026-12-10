import { chunkRange } from '../shared/chunks';
import { api, ApiError, call, notifyUnauthorized, type ApiChunkReceipt, type ApiNode, type ApiUploadSession, type Schemas } from './client';

/**
 * Resumable uploads: the file goes up as one request per 15 MiB chunk (so it
 * fits under Cloudflare's 100 MB request cap), each chunk is encrypted and
 * posted to Discord as soon as it arrives, and a final call turns the session
 * into a file.
 */

export interface UploadCallbacks {
  /** The server accepted the upload; chunk count and size are now known. */
  onSession?: (session: ApiUploadSession) => void;
  /** A chunk's PUT started (or restarted after a failure). */
  onChunkStart?: (index: number) => void;
  /** Bytes of chunk `index` sent so far. */
  onChunkProgress?: (index: number, loaded: number) => void;
  /** The chunk is stored in Discord. */
  onChunkStored?: (receipt: ApiChunkReceipt) => void;
  /** A chunk attempt failed and will be retried. */
  onChunkRetry?: (index: number, attempt: number, error: unknown) => void;
}

export interface UploadOptions extends UploadCallbacks {
  guildId: string;
  parentId?: string;
  file: Blob;
  name: string;
  signal?: AbortSignal;
  /** Chunk PUTs in flight at once. */
  concurrency?: number;
  /** Extra attempts per chunk after the first. */
  retries?: number;
  /** Waits between attempts (injectable for tests). */
  sleep?: (ms: number, signal?: AbortSignal) => Promise<void>;
}

export function startUpload(guildId: string, body: Schemas['StartUploadRequest']): Promise<ApiUploadSession> {
  return call(api.POST('/api/guilds/{guildId}/uploads', { params: { path: { guildId } }, body }));
}

export function completeUpload(uploadId: string): Promise<ApiNode> {
  return call(api.POST('/api/uploads/{uploadId}/complete', { params: { path: { uploadId } } }));
}

export async function abortUpload(uploadId: string): Promise<void> {
  await call(api.DELETE('/api/uploads/{uploadId}', { params: { path: { uploadId } } }));
}

const abortError = (): DOMException => new DOMException('Upload cancelled', 'AbortError');

/**
 * PUTs one chunk. XMLHttpRequest because fetch has no upload progress, and
 * progress drives the tiles and the shredder.
 */
export function putChunk(
  uploadId: string,
  index: number,
  data: Blob,
  onProgress?: (loaded: number) => void,
  signal?: AbortSignal,
): Promise<ApiChunkReceipt> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(abortError());
      return;
    }
    const xhr = new XMLHttpRequest();
    xhr.open('PUT', `/api/uploads/${encodeURIComponent(uploadId)}/chunks/${index}`);
    xhr.setRequestHeader('Content-Type', 'application/octet-stream');
    xhr.responseType = 'json';
    xhr.upload.onprogress = (e) => onProgress?.(e.loaded);
    const onAbort = () => xhr.abort();
    signal?.addEventListener('abort', onAbort, { once: true });
    const done = () => signal?.removeEventListener('abort', onAbort);
    xhr.onload = () => {
      done();
      if (xhr.status === 200) {
        resolve(xhr.response as ApiChunkReceipt);
        return;
      }
      if (xhr.status === 401) notifyUnauthorized();
      const body = xhr.response as Partial<Schemas['Error']> | null;
      reject(new ApiError(xhr.status, body?.code ?? 'internal', body?.message ?? `Chunk ${index} failed`));
    };
    xhr.onerror = () => {
      done();
      reject(new ApiError(0, 'network', `Network error on chunk ${index}`));
    };
    xhr.onabort = () => {
      done();
      reject(abortError());
    };
    xhr.send(data);
  });
}

/** Errors worth retrying: network trouble, rate limits and server/Discord hiccups. */
export function isRetryable(err: unknown): boolean {
  if (!(err instanceof ApiError)) return false;
  return err.status === 0 || err.status === 429 || err.status >= 500;
}

/** Backoff before retry `attempt` (1-based): 0.5s, 1s, 2s, … capped at 8s. */
export const backoffMs = (attempt: number): number => Math.min(8000, 500 * 2 ** (attempt - 1));

export function sleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(abortError());
      return;
    }
    const id = setTimeout(() => {
      signal?.removeEventListener('abort', onAbort);
      resolve();
    }, ms);
    const onAbort = () => {
      clearTimeout(id);
      reject(abortError());
    };
    signal?.addEventListener('abort', onAbort, { once: true });
  });
}

/**
 * Uploads a file through an upload session: start, PUT every chunk not yet
 * received (up to `concurrency` at once, each retried on transient errors),
 * then complete. Cancelling via `signal` aborts the session on the server so
 * its chunks are cleaned up.
 */
export async function uploadFile(opts: UploadOptions): Promise<ApiNode> {
  const { guildId, parentId, file, name, signal, concurrency = 3, retries = 3, sleep: wait = sleep } = opts;
  const session = await startUpload(guildId, { name, parentId, size: file.size });
  opts.onSession?.(session);
  // One controller for every chunk: the caller's cancel, or the first chunk
  // that fails for good, stops the rest.
  const stop = new AbortController();
  const onCancel = () => stop.abort();
  signal?.addEventListener('abort', onCancel, { once: true });
  const received = new Set(session.received);
  const pending = Array.from({ length: session.chunkCount }, (_, i) => i).filter((i) => !received.has(i));

  const sendChunk = async (index: number): Promise<void> => {
    const [start, end] = chunkRange(index, session.size, session.chunkSize);
    for (let attempt = 0; ; attempt++) {
      opts.onChunkStart?.(index);
      try {
        const receipt = await putChunk(session.id, index, file.slice(start, end), (loaded) => opts.onChunkProgress?.(index, loaded), stop.signal);
        opts.onChunkStored?.(receipt);
        return;
      } catch (err) {
        if (attempt >= retries || !isRetryable(err) || stop.signal.aborted) throw err;
        opts.onChunkRetry?.(index, attempt + 1, err);
        await wait(backoffMs(attempt + 1), stop.signal);
      }
    }
  };

  try {
    let next = 0;
    const worker = async (): Promise<void> => {
      while (next < pending.length) {
        const index = pending[next++];
        if (index === undefined) return;
        await sendChunk(index);
      }
    };
    await Promise.all(Array.from({ length: Math.min(concurrency, pending.length) }, worker));
    if (signal?.aborted) throw abortError();
    return await completeUpload(session.id);
  } catch (err) {
    stop.abort();
    // Best effort: tell the server to drop the session and its chunks.
    void abortUpload(session.id).catch(() => undefined);
    throw err;
  } finally {
    signal?.removeEventListener('abort', onCancel);
  }
}
