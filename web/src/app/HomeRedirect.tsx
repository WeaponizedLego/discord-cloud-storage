import { Navigate } from 'react-router';
import { useMe } from '../features/auth/useMe';
import { homePath } from '../features/guilds/home';
import { useGuilds } from '../features/guilds/useGuilds';
import { lastVault } from '../shared/lastVault';

/**
 * "/" reopens the vault you used last (or your only one); otherwise the
 * server picker. A 401 from /api/me sends the client to /login.
 */
export function HomeRedirect() {
  const me = useMe();
  const guilds = useGuilds({ enabled: me.isSuccess });
  if (me.isError) return <Navigate to="/login" replace />;
  if (guilds.isError) return <Navigate to="/connect" replace />;
  if (guilds.isSuccess) return <Navigate to={homePath(guilds.data, lastVault())} replace />;
  return null;
}
