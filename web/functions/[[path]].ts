// Cloudflare Pages Function: forwards /api/* and /auth/* to the Go server
// (on DigitalOcean), so the browser only ever talks to this one origin and
// the session cookie and Discord OAuth redirects work unchanged.
// public/_routes.json limits this function to those two prefixes; every
// other path is served straight from the static build.

interface Env {
  /** The backend's own address, e.g. https://shardbox-7pnyx.ondigitalocean.app */
  BACKEND_URL?: string;
}

interface Context {
  request: Request;
  env: Env;
  next: () => Promise<Response>;
}

const FORWARDED = ['/api/', '/auth/'];

/** Builds the request to send to the backend, or null if the path is not ours. */
export function backendRequest(request: Request, backendUrl: string): Request | null {
  const incoming = new URL(request.url);
  if (!FORWARDED.some((prefix) => incoming.pathname.startsWith(prefix))) return null;
  const target = new URL(incoming.pathname + incoming.search, backendUrl);
  const headers = new Headers(request.headers);
  headers.delete('host');
  headers.set('X-Forwarded-Host', incoming.host);
  headers.set('X-Forwarded-Proto', incoming.protocol.replace(':', ''));
  const hasBody = request.method !== 'GET' && request.method !== 'HEAD';
  const init: RequestInit & { duplex?: 'half' } = {
    method: request.method,
    headers,
    body: hasBody ? request.body : null,
    // Pass the server's redirects (OAuth) back to the browser untouched.
    redirect: 'manual',
  };
  // Streamed bodies (upload chunks) must be sent half-duplex.
  if (hasBody) init.duplex = 'half';
  return new Request(target, init);
}

export const onRequest = async ({ request, env, next }: Context): Promise<Response> => {
  if (!env.BACKEND_URL) {
    return Response.json(
      { code: 'internal', message: 'BACKEND_URL is not set on the Pages project' },
      { status: 500 },
    );
  }
  const forwarded = backendRequest(request, env.BACKEND_URL);
  return forwarded ? fetch(forwarded) : next();
};
