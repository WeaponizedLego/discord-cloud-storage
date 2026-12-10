import { Navigate } from 'react-router';
import { useMe } from '../features/auth/useMe';

/** "/" goes to the server picker when signed in; a 401 from /api/me sends the client to /login. */
export function HomeRedirect() {
  const me = useMe();
  if (me.isSuccess) return <Navigate to="/connect" replace />;
  if (me.isError) return <Navigate to="/login" replace />;
  return null;
}
