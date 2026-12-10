import { screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import type { ApiGuildSummary } from '../api/client';
import { listing } from '../test/fixtures';
import { renderAt } from '../test/render';
import { server } from '../test/server';

function withGuilds(guilds: ApiGuildSummary[]) {
  server.use(
    http.get<never, never, ApiGuildSummary[]>('/api/guilds', () => HttpResponse.json(guilds)),
    http.get('/api/guilds/:guildId/nodes', () => HttpResponse.json(listing([]))),
  );
}

describe('opening the site', () => {
  beforeEach(() => localStorage.clear());

  it('goes straight back into the vault you used last', async () => {
    localStorage.setItem('shardbox.lastVault', 'g2');
    withGuilds([
      { id: 'g1', name: 'One', canManage: true, connected: true },
      { id: 'g2', name: 'Two', canManage: true, connected: true },
    ]);
    const { router } = renderAt('/');
    await waitFor(() => expect(router.state.location.pathname).toBe('/g/g2'));
  });

  it('remembers the vault you open', async () => {
    withGuilds([{ id: 'g1', name: 'One', canManage: true, connected: true }]);
    renderAt('/g/g1');
    await screen.findAllByText(/Vault/);
    expect(localStorage.getItem('shardbox.lastVault')).toBe('g1');
  });

  it('shows the server picker when there is no vault to go to', async () => {
    withGuilds([{ id: 'g1', name: 'One', canManage: true, connected: false }]);
    const { router } = renderAt('/');
    await waitFor(() => expect(router.state.location.pathname).toBe('/connect'));
  });
});
