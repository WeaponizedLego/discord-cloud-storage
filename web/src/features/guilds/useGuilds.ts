import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, call, type ApiGuild, type ApiGuildSummary } from '../../api/client';
import { redirectTo } from '../../shared/navigation';

export const guildsKey = ['guilds'] as const;
export const guildKey = (id: string) => ['guild', id] as const;

export function useGuilds({ enabled = true }: { enabled?: boolean } = {}) {
  return useQuery<ApiGuildSummary[]>({ queryKey: guildsKey, queryFn: () => call(api.GET('/api/guilds')), enabled });
}

export function useGuild(guildId: string) {
  return useQuery<ApiGuild>({
    queryKey: guildKey(guildId),
    queryFn: () => call(api.GET('/api/guilds/{guildId}', { params: { path: { guildId } } })),
  });
}

/** Asks the server for the bot invite URL and sends the browser there. */
export function useInvite() {
  return useMutation({
    mutationFn: (guildId: string) => call(api.POST('/api/guilds/{guildId}/invite', { params: { path: { guildId } } })),
    onSuccess: (invite) => redirectTo(invite.url),
  });
}

export function useProvision() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (guildId: string) => call(api.POST('/api/guilds/{guildId}/provision', { params: { path: { guildId } } })),
    onSuccess: (guild) => {
      qc.setQueryData(guildKey(guild.id), guild);
      void qc.invalidateQueries({ queryKey: guildsKey });
    },
  });
}
