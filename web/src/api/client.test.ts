import { http, HttpResponse } from 'msw';
import { describe, expect, it, vi } from 'vitest';
import { server } from '../test/server';
import { api, ApiError, call, setUnauthorizedHandler } from './client';

describe('API client', () => {
  it('returns data on success', async () => {
    await expect(call(api.GET('/api/me'))).resolves.toMatchObject({ username: 'glen' });
  });

  it('throws ApiError with the server error code and message', async () => {
    server.use(http.get('/api/nodes/:id', () => HttpResponse.json({ code: 'not_found', message: 'No such node' }, { status: 404 })));
    const err = await call(api.GET('/api/nodes/{nodeId}', { params: { path: { nodeId: 'x' } } })).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 404, code: 'not_found', message: 'No such node' });
  });

  it('copes with error bodies that are not JSON', async () => {
    server.use(http.get('/api/me', () => new HttpResponse('upstream exploded', { status: 502, statusText: 'Bad Gateway' })));
    await expect(call(api.GET('/api/me'))).rejects.toMatchObject({ status: 502, code: 'internal' });
  });

  it('reports network failures as code "network"', async () => {
    server.use(http.get('/api/me', () => HttpResponse.error()));
    await expect(call(api.GET('/api/me'))).rejects.toMatchObject({ status: 0, code: 'network' });
  });

  it('calls the unauthorized handler on 401', async () => {
    const handler = vi.fn();
    setUnauthorizedHandler(handler);
    server.use(http.get('/api/me', () => HttpResponse.json({ code: 'unauthorized', message: 'Sign in' }, { status: 401 })));
    await expect(call(api.GET('/api/me'))).rejects.toMatchObject({ status: 401, code: 'unauthorized' });
    expect(handler).toHaveBeenCalledTimes(1);
  });
});
