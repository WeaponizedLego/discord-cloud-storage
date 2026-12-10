import { useState } from 'react';
import { Link, useNavigate } from 'react-router';
import { Icon } from '../../shared/ui/Icon';
import { Logo } from '../../shared/ui/Logo';
import { UserChip } from '../auth/UserChip';
import { useGuild } from '../guilds/useGuilds';

interface Props {
  guildId: string;
  query: string;
}

export function TopBar({ guildId, query }: Props) {
  const navigate = useNavigate();
  const guild = useGuild(guildId);
  const [q, setQ] = useState(query);
  const [lastQuery, setLastQuery] = useState(query);
  // Follow the URL (back/forward) without clobbering what is being typed.
  if (query !== lastQuery) {
    setLastQuery(query);
    if (query !== q.trim()) setQ(query);
  }

  const onChange = (value: string) => {
    setQ(value);
    const trimmed = value.trim();
    if (trimmed) navigate(`/g/${guildId}/search?q=${encodeURIComponent(trimmed)}`, { replace: query !== '' });
    else navigate(`/g/${guildId}`, { replace: true });
  };

  return (
    <header className="topbar">
      <Link to={`/g/${guildId}`} className="topbar__logo" aria-label="Shardbox home">
        <Logo size={28} />
      </Link>
      <label className="topbar__search">
        <span className="sr-only">Search all files</span>
        <Icon name="search" color="var(--text-3)" />
        <input type="search" value={q} placeholder="Search every folder" onChange={(e) => onChange(e.target.value)} />
      </label>
      <span className="topbar__spacer" />
      <Link className="btn topbar__guild" to="/connect">
        <span className="topbar__guild-tile">{(guild.data?.name ?? '?').slice(0, 2).toUpperCase()}</span>
        <span className="topbar__guild-name">{guild.data?.name ?? 'Server'}</span>
        <Icon name="chevronDown" size={14} color="var(--text-3)" />
      </Link>
      <UserChip />
    </header>
  );
}
