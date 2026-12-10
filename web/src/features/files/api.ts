import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, ApiError, call, type ApiChunk, type ApiListing, type ApiNode, type ApiShareLink } from '../../api/client';

export type Section = 'folder' | 'recent' | 'shared' | 'trash' | 'search';

export const nodesKey = (guildId: string) => ['nodes', guildId] as const;

export function useListing(guildId: string, folderId: string | undefined, enabled = true) {
  return useQuery<ApiListing>({
    queryKey: [...nodesKey(guildId), 'listing', folderId ?? 'root'],
    queryFn: () => call(api.GET('/api/guilds/{guildId}/nodes', { params: { path: { guildId }, query: { parentId: folderId } } })),
    enabled,
  });
}

/** The flat views: recent, shared, trash and search. */
export function useSectionNodes(guildId: string, section: Exclude<Section, 'folder'>, q: string, enabled = true) {
  return useQuery<ApiNode[]>({
    queryKey: [...nodesKey(guildId), section, q],
    enabled: enabled && (section !== 'search' || q.trim().length > 0),
    queryFn: () => {
      const path = { guildId };
      switch (section) {
        case 'recent':
          return call(api.GET('/api/guilds/{guildId}/recent', { params: { path } }));
        case 'shared':
          return call(api.GET('/api/guilds/{guildId}/shared', { params: { path } }));
        case 'trash':
          return call(api.GET('/api/guilds/{guildId}/trash', { params: { path } }));
        case 'search':
          return call(api.GET('/api/guilds/{guildId}/search', { params: { path, query: { q: q.trim() } } }));
      }
    },
  });
}

export function useChunks(nodeId: string | null) {
  return useQuery<ApiChunk[]>({
    queryKey: ['chunks', nodeId],
    enabled: nodeId !== null,
    queryFn: () => call(api.GET('/api/nodes/{nodeId}/chunks', { params: { path: { nodeId: nodeId ?? '' } } })),
  });
}

/** The active share link, or null when there is none (the API answers 404). */
export function useShareLink(nodeId: string | null, enabled: boolean) {
  return useQuery<ApiShareLink | null>({
    queryKey: ['share', nodeId],
    enabled: nodeId !== null && enabled,
    queryFn: async () => {
      try {
        return await call(api.GET('/api/nodes/{nodeId}/share', { params: { path: { nodeId: nodeId ?? '' } } }));
      } catch (err) {
        if (err instanceof ApiError && err.status === 404) return null;
        throw err;
      }
    },
  });
}

function useInvalidateNodes(guildId: string) {
  const qc = useQueryClient();
  return () => qc.invalidateQueries({ queryKey: nodesKey(guildId) });
}

export function useNodeMutations(guildId: string) {
  const invalidate = useInvalidateNodes(guildId);
  const qc = useQueryClient();

  const createFolder = useMutation({
    mutationFn: (input: { parentId?: string; name: string }) =>
      call(api.POST('/api/guilds/{guildId}/folders', { params: { path: { guildId } }, body: input })),
    onSettled: invalidate,
  });

  const update = useMutation({
    mutationFn: ({ nodeId, ...body }: { nodeId: string; name?: string; parentId?: string }) =>
      call(api.PATCH('/api/nodes/{nodeId}', { params: { path: { nodeId } }, body })),
    onSettled: invalidate,
  });

  const trash = useMutation({
    mutationFn: async (nodeIds: string[]) => {
      await Promise.all(nodeIds.map((nodeId) => call(api.DELETE('/api/nodes/{nodeId}', { params: { path: { nodeId } } }))));
      return nodeIds;
    },
    onSettled: invalidate,
  });

  const restore = useMutation({
    mutationFn: (nodeIds: string[]) =>
      Promise.all(nodeIds.map((nodeId) => call(api.POST('/api/nodes/{nodeId}/restore', { params: { path: { nodeId } } })))),
    onSettled: invalidate,
  });

  const verify = useMutation({
    mutationFn: (nodeId: string) => call(api.POST('/api/nodes/{nodeId}/verify', { params: { path: { nodeId } } })),
    onSettled: (_data, _err, nodeId) => {
      void invalidate();
      void qc.invalidateQueries({ queryKey: ['chunks', nodeId] });
    },
  });

  const share = useMutation({
    mutationFn: (nodeId: string) =>
      call(api.PUT('/api/nodes/{nodeId}/share', { params: { path: { nodeId } }, body: { expiresInHours: 168 } })),
    onSuccess: (link, nodeId) => qc.setQueryData(['share', nodeId], link),
    onSettled: invalidate,
  });

  const unshare = useMutation({
    mutationFn: (nodeId: string) => call(api.DELETE('/api/nodes/{nodeId}/share', { params: { path: { nodeId } } })),
    onSuccess: (_d, nodeId) => qc.setQueryData(['share', nodeId], null),
    onSettled: invalidate,
  });

  return { createFolder, update, trash, restore, verify, share, unshare };
}
