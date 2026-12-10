import { redirectTo } from '../shared/navigation';
import { ApiError, type ApiNode, type Schemas } from './client';

export interface UploadOptions {
  guildId: string;
  parentId?: string;
  file: Blob;
  name: string;
  onProgress?: (sentBytes: number) => void;
  signal?: AbortSignal;
}

/**
 * Streams one file to the server. Uses XMLHttpRequest because fetch has no
 * upload progress events, and progress drives the chunk animation.
 */
export function uploadFile({ guildId, parentId, file, name, onProgress, signal }: UploadOptions): Promise<ApiNode> {
  return new Promise((resolve, reject) => {
    const params = new URLSearchParams({ name });
    if (parentId) params.set('parentId', parentId);
    const xhr = new XMLHttpRequest();
    xhr.open('POST', `/api/guilds/${encodeURIComponent(guildId)}/files?${params.toString()}`);
    xhr.setRequestHeader('Content-Type', 'application/octet-stream');
    xhr.responseType = 'json';
    xhr.upload.onprogress = (e) => onProgress?.(e.loaded);
    xhr.onload = () => {
      if (xhr.status === 201 || xhr.status === 200) {
        resolve(xhr.response as ApiNode);
        return;
      }
      const body = xhr.response as Partial<Schemas['Error']> | null;
      if (xhr.status === 401) redirectTo('/login');
      reject(new ApiError(xhr.status, body?.code ?? 'internal', body?.message ?? 'Upload failed'));
    };
    xhr.onerror = () => reject(new ApiError(0, 'network', 'Network error during upload'));
    xhr.onabort = () => reject(new DOMException('Upload cancelled', 'AbortError'));
    signal?.addEventListener('abort', () => xhr.abort(), { once: true });
    xhr.send(file);
  });
}
