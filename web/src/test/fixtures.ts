import type { ApiGuild, ApiListing, ApiNode, ApiUser } from '../api/client';

const T = '2026-12-01T10:00:00Z';

export function node(partial: Partial<ApiNode> & Pick<ApiNode, 'id' | 'name'>): ApiNode {
  return {
    guildId: 'g1',
    parentId: 'root',
    kind: 'file',
    size: 1000,
    chunkCount: 1,
    status: 'ready',
    shared: false,
    createdAt: T,
    updatedAt: T,
    ...partial,
  };
}

export const me: ApiUser = { id: 'u1', username: 'glen', displayName: 'Glen' };

export const root = node({ id: 'root', name: 'Vault', kind: 'folder', parentId: null, size: 0, chunkCount: 0 });

export const guild: ApiGuild = {
  id: 'g1',
  name: 'The Gremlin Den',
  status: 'ready',
  channels: [0, 1, 2, 3].map((i) => ({ id: `c${i}`, name: `shard-0${i}`, role: 'chunks' as const })),
  stats: { files: 2, bytes: 40_000_000, chunks: 3 },
};

export function listing(children: ApiNode[]): ApiListing {
  return { folder: root, breadcrumbs: [{ id: 'root', name: 'Vault' }], children };
}
