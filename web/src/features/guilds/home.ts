import type { ApiGuildSummary } from '../../api/client';

type Guild = Pick<ApiGuildSummary, 'id' | 'name' | 'connected' | 'canManage'>;

/**
 * Where "/" should take a signed-in user: the vault they used last (if it is
 * still connected), else their only connected vault, else the server picker.
 */
export function homePath(guilds: Pick<Guild, 'id' | 'connected'>[], last: string | null): string {
  const connected = guilds.filter((g) => g.connected);
  const target = connected.find((g) => g.id === last) ?? (connected.length === 1 ? connected[0] : undefined);
  return target ? `/g/${target.id}` : '/connect';
}

/** Connected servers first, then ones you could connect, then the rest; by name within each. */
export function sortGuilds<T extends Guild>(guilds: T[]): T[] {
  const rank = (g: Guild) => (g.connected ? 0 : g.canManage ? 1 : 2);
  return [...guilds].sort((a, b) => rank(a) - rank(b) || a.name.localeCompare(b.name, 'en', { sensitivity: 'base' }));
}
