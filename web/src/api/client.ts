import createClient, { type Middleware } from 'openapi-fetch';
import { redirectTo } from '../shared/navigation';
import type { components, paths } from './schema';

export type Schemas = components['schemas'];
export type ApiNode = Schemas['Node'];
export type ApiGuild = Schemas['Guild'];
export type ApiGuildSummary = Schemas['GuildSummary'];
export type ApiListing = Schemas['Listing'];
export type ApiChunk = Schemas['ChunkInfo'];
export type ApiShareLink = Schemas['ShareLink'];
export type ApiUser = Schemas['User'];
export type ApiUploadSession = Schemas['UploadSession'];
export type ApiChunkReceipt = Schemas['ChunkReceipt'];
export type ErrorCode = Schemas['Error']['code'] | 'network';

/** Every failed API call throws this, so callers can switch on status and code. */
export class ApiError extends Error {
  readonly status: number;
  readonly code: ErrorCode;

  constructor(status: number, code: ErrorCode, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
  }
}

let onUnauthorized = (): void => {
  const path = window.location.pathname;
  if (path !== '/login' && !path.startsWith('/s/')) redirectTo('/login');
};

/** Replace what happens on a 401 (tests and the router use this). */
export function setUnauthorizedHandler(fn: () => void): void {
  onUnauthorized = fn;
}

/** Runs the 401 behaviour (for calls made outside openapi-fetch, like XHR uploads). */
export function notifyUnauthorized(): void {
  onUnauthorized();
}

const authMiddleware: Middleware = {
  onResponse({ response }) {
    if (response.status === 401) onUnauthorized();
    return response;
  },
};

export const api = createClient<paths>({
  baseUrl: window.location.origin,
  credentials: 'same-origin',
  // Resolve fetch per call so test interceptors installed later still apply.
  fetch: (request: Request) => globalThis.fetch(request),
});
api.use(authMiddleware);

function isErrorBody(value: unknown): value is Schemas['Error'] {
  return typeof value === 'object' && value !== null && 'code' in value && 'message' in value;
}

/** Awaits an openapi-fetch call and returns its data, or throws ApiError. */
export async function call<T>(request: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T> {
  let result: { data?: T; error?: unknown; response: Response };
  try {
    result = await request;
  } catch (err) {
    throw new ApiError(0, 'network', err instanceof Error ? err.message : 'Network error');
  }
  const { data, error, response } = result;
  if (error !== undefined || !response.ok) {
    const body = isErrorBody(error) ? error : undefined;
    throw new ApiError(response.status, body?.code ?? 'internal', body?.message ?? (response.statusText || 'Request failed'));
  }
  return data as T;
}

export const contentUrl = (nodeId: string, inline = false): string =>
  `/api/nodes/${encodeURIComponent(nodeId)}/content${inline ? '?inline=true' : ''}`;

export const shareContentUrl = (token: string): string => `/api/shares/${encodeURIComponent(token)}/content`;
