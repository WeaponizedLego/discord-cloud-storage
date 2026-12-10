import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ApiGuild, ApiGuildSummary } from '../../api/client';
import { redirectTo } from '../../shared/navigation';
import { guild } from '../../test/fixtures';
import { renderAt } from '../../test/render';
import { server } from '../../test/server';

vi.mock('../../shared/navigation', () => ({ redirectTo: vi.fn() }));

const guilds: ApiGuildSummary[] = [
  { id: 'a', name: 'Gremlin Den', canManage: true, connected: false, approximateMemberCount: 12 },
  { id: 'b', name: 'Study Hall', canManage: false, connected: false, approximateMemberCount: 214 },
  { id: 'g1', name: 'Basement LAN', canManage: true, connected: true },
];

describe('connect page', () => {
  beforeEach(() => {
    vi.mocked(redirectTo).mockClear();
    server.use(http.get<never, never, ApiGuildSummary[]>('/api/guilds', () => HttpResponse.json(guilds)));
  });

  it('marks servers you cannot manage as unavailable', async () => {
    renderAt('/connect');
    expect(await screen.findByRole('button', { name: /Study Hall/ })).toBeDisabled();
    expect(screen.getByRole('button', { name: /Gremlin Den/ })).toBeEnabled();
    expect(screen.getByText('214 members · no permission')).toBeInTheDocument();
  });

  it('invites the bot: asks the server for the URL and leaves for Discord', async () => {
    const user = userEvent.setup();
    let invited = '';
    server.use(
      http.post<{ guildId: string }>('/api/guilds/:guildId/invite', ({ params }) => {
        invited = params.guildId;
        return HttpResponse.json({ url: 'https://discord.example/oauth2/authorize?guild_id=a' });
      }),
    );
    renderAt('/connect');
    await user.click(await screen.findByRole('button', { name: /Gremlin Den/ }));
    await user.click(screen.getByRole('button', { name: 'Invite the bot to Gremlin Den' }));
    await waitFor(() => expect(redirectTo).toHaveBeenCalledWith('https://discord.example/oauth2/authorize?guild_id=a'));
    expect(invited).toBe('a');
  });

  it('opens the vault of an already connected server', async () => {
    const user = userEvent.setup();
    const { router } = renderAt('/connect');
    await user.click(await screen.findByRole('button', { name: /Basement LAN/ }));
    server.use(http.get('/api/guilds/:guildId/nodes', () => HttpResponse.json({ folder: { id: 'root' }, breadcrumbs: [], children: [] })));
    await user.click(screen.getByRole('button', { name: /Open the vault/ }));
    expect(router.state.location.pathname).toBe('/g/g1');
  });

  it('provisions after returning from Discord and then offers the vault', async () => {
    let provisioned = '';
    server.use(
      http.post<{ guildId: string }, never, ApiGuild>('/api/guilds/:guildId/provision', ({ params }) => {
        provisioned = params.guildId;
        return HttpResponse.json({ ...guild, id: params.guildId });
      }),
    );
    renderAt('/connect?guild=a&provisioned=1');
    await waitFor(() => expect(provisioned).toBe('a'));
    expect(await screen.findByText('$ shardbox provision --guild "Gremlin Den"')).toBeInTheDocument();
    expect(await screen.findByRole('link', { name: /Open the vault/ }, { timeout: 5000 })).toHaveAttribute('href', '/g/a');
  });

  it('lists connected servers first, with a one-click way into each vault', async () => {
    renderAt('/connect');
    const vaults = await screen.findByRole('navigation', { name: 'Your vaults' });
    expect(vaults).toHaveTextContent('Basement LAN');
    expect(screen.getByRole('link', { name: /Basement LAN/ })).toHaveAttribute('href', '/g/g1');
    const tiles = screen.getAllByRole('button', { name: /Basement LAN|Gremlin Den|Study Hall/ });
    expect(tiles.map((t) => t.querySelector('.srv__name')?.textContent)).toEqual(['Basement LAN', 'Gremlin Den', 'Study Hall']);
  });
});
