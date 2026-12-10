import { initials, logout, useMe } from './useMe';

export function UserChip() {
  const me = useMe();
  const user = me.data;
  return (
    <div className="user-chip">
      {user?.avatarUrl ? (
        <img className="user-chip__avatar" src={user.avatarUrl} alt="" />
      ) : (
        <span className="user-chip__avatar" aria-hidden="true">
          {initials(user)}
        </span>
      )}
      <span className="user-chip__name">{user ? `@${user.username}` : '…'}</span>
      <button type="button" className="btn btn--sm" onClick={() => void logout()}>
        Sign out
      </button>
    </div>
  );
}
