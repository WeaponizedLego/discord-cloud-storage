import { describe, expect, it } from 'vitest';
import { backendRequest } from '../../functions/[[path]]';

const BACKEND = 'https://shardbox-7pnyx.ondigitalocean.app';

describe('Pages proxy', () => {
  it('forwards API calls with path, query and method to the backend', () => {
    const req = new Request('https://shardbox.soop.dk/api/guilds/1/nodes?parentId=x', {
      method: 'GET',
      headers: { cookie: 'dcs_session=abc' },
    });
    const out = backendRequest(req, BACKEND);
    expect(out?.url).toBe(`${BACKEND}/api/guilds/1/nodes?parentId=x`);
    expect(out?.method).toBe('GET');
    expect(out?.headers.get('cookie')).toBe('dcs_session=abc');
    expect(out?.headers.get('x-forwarded-host')).toBe('shardbox.soop.dk');
    expect(out?.redirect).toBe('manual');
  });

  it('forwards the OAuth routes too', () => {
    const out = backendRequest(new Request('https://shardbox.soop.dk/auth/callback?code=1&state=2'), BACKEND);
    expect(out?.url).toBe(`${BACKEND}/auth/callback?code=1&state=2`);
  });

  it('keeps request bodies for uploads', async () => {
    const req = new Request('https://shardbox.soop.dk/api/uploads/u1/chunks/0', { method: 'PUT', body: 'chunk-bytes' });
    const out = backendRequest(req, BACKEND);
    expect(await out?.text()).toBe('chunk-bytes');
  });

  it('leaves everything else to the static site', () => {
    expect(backendRequest(new Request('https://shardbox.soop.dk/g/123'), BACKEND)).toBeNull();
    expect(backendRequest(new Request('https://shardbox.soop.dk/apix'), BACKEND)).toBeNull();
  });
});
