import { useQuery } from '@tanstack/react-query';
import { api, call, type ApiUser } from '../../api/client';
import { redirectTo } from '../../shared/navigation';

export const meKey = ['me'] as const;

export function useMe() {
  return useQuery<ApiUser>({ queryKey: meKey, queryFn: () => call(api.GET('/api/me')), staleTime: 5 * 60_000 });
}

export async function logout(): Promise<void> {
  await fetch('/auth/logout', { method: 'POST', credentials: 'same-origin' }).catch(() => undefined);
  redirectTo('/login');
}

export function initials(user: Pick<ApiUser, 'username' | 'displayName'> | undefined): string {
  const name = user?.displayName || user?.username || '?';
  return name.replace(/[^\p{L}\p{N} ]/gu, '').split(/\s+/).filter(Boolean).map((w) => w[0]).join('').slice(0, 2).toUpperCase() || '?';
}
