import { NavLink, useNavigate } from 'react-router';
import { CHANNEL_COLORS } from '../../shared/chunks';
import { formatBytes } from '../../shared/format';
import { Icon, type IconName } from '../../shared/ui/Icon';
import { useGuild } from '../guilds/useGuilds';
import { FolderTree } from './FolderTree';

interface Props {
  guildId: string;
  activeFolderId: string | null;
  openPath: ReadonlySet<string>;
}

const QUICK: { to: string; label: string; icon: IconName }[] = [
  { to: '', label: 'All files', icon: 'grid' },
  { to: '/recent', label: 'Recent', icon: 'recent' },
  { to: '/shared', label: 'Shared links', icon: 'link' },
  { to: '/trash', label: 'Trash', icon: 'trash' },
];

export function Sidebar({ guildId, activeFolderId, openPath }: Props) {
  const navigate = useNavigate();
  const guild = useGuild(guildId);
  const stats = guild.data?.stats;
  const lanes = (guild.data?.channels ?? []).filter((c) => c.role === 'chunks');

  return (
    <aside className="side">
      <nav aria-label="Quick access" className="side__quick">
        {QUICK.map((q) => (
          <NavLink key={q.label} end to={`/g/${guildId}${q.to}`} className={({ isActive }) => `side__link${isActive ? ' is-active' : ''}`}>
            <Icon name={q.icon} />
            <span>{q.label}</span>
          </NavLink>
        ))}
      </nav>
      <div>
        <div className="side__heading mono">Folders</div>
        <FolderTree
          guildId={guildId}
          activeId={activeFolderId}
          openPath={openPath}
          onPick={(f) => navigate(`/g/${guildId}/f/${f.id}`)}
        />
      </div>
      <div className="side__spacer" />
      <div className="side__card">
        <div className="side__heading mono">Stored in Discord</div>
        <div className="side__big">{stats ? formatBytes(stats.bytes) : '—'}</div>
        <div className="side__sub">{stats ? `${stats.chunks} chunks · ${stats.files} files` : 'loading…'}</div>
        {lanes.length > 0 && (
          <div className="lanes">
            {lanes.map((c, i) => (
              <div className="lanes__row mono" key={c.id}>
                <span className="lanes__name">#{c.name}</span>
                <span className="lanes__track">
                  {[0, 1, 2].map((j) => (
                    <i
                      key={j}
                      style={{
                        background: CHANNEL_COLORS[i % CHANNEL_COLORS.length],
                        animationDelay: `-${(j * 1.07 + i * 0.4).toFixed(2)}s`,
                        animationDuration: `${(2.6 + i * 0.35).toFixed(2)}s`,
                      }}
                    />
                  ))}
                </span>
              </div>
            ))}
          </div>
        )}
        <div className="side__disk mono">0 B on the server&apos;s disk</div>
      </div>
    </aside>
  );
}
