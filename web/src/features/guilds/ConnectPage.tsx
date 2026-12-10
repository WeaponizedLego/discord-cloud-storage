import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router';
import type { ApiGuildSummary } from '../../api/client';
import { staggerIn } from '../../shared/motion';
import { CubeBackground } from '../../shared/three/CubeBackground';
import { Icon } from '../../shared/ui/Icon';
import { Logo } from '../../shared/ui/Logo';
import { UserChip } from '../auth/UserChip';
import { sortGuilds } from './home';
import { ProvisionTerminal } from './ProvisionTerminal';
import { useGuilds, useInvite, useProvision } from './useGuilds';
import './connect.css';

const TILE_COLORS = ['#C6FF3D', '#6B5BFF', '#3DD6FF', '#FFB13D', '#FF3D8B', '#FF8A6B'];

function guildInitials(name: string): string {
  return name.split(/\s+/).filter(Boolean).map((w) => w[0]).join('').slice(0, 2).toUpperCase();
}

function tileColor(id: string): string {
  let h = 0;
  for (const ch of id) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  return TILE_COLORS[h % TILE_COLORS.length] ?? '#C6FF3D';
}

function guildMeta(g: ApiGuildSummary): string {
  const members = g.approximateMemberCount !== undefined ? `${g.approximateMemberCount.toLocaleString('en')} members · ` : '';
  if (g.connected) return `${members}connected`;
  return `${members}${g.canManage ? 'you can manage' : 'no permission'}`;
}

export function ConnectPage() {
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const guilds = useGuilds();
  const invite = useInvite();
  const provision = useProvision();
  const rootRef = useRef<HTMLDivElement>(null);
  const returnedGuild = params.get('provisioned') === '1' ? params.get('guild') : null;
  const [selectedId, setSelectedId] = useState<string | null>(returnedGuild);
  const [burst, setBurst] = useState(0);

  const list = useMemo(() => sortGuilds(guilds.data ?? []), [guilds.data]);
  const vaults = list.filter((g) => g.connected);
  const selected = list.find((g) => g.id === selectedId) ?? null;

  useEffect(() => {
    if (rootRef.current) staggerIn(rootRef.current.querySelectorAll('[data-stagger]'));
  }, [guilds.isSuccess]);

  // Back from Discord's bot authorisation: provision once.
  const provisionMutate = provision.mutate;
  useEffect(() => {
    if (returnedGuild) provisionMutate(returnedGuild, { onSuccess: () => setBurst((b) => b + 1) });
  }, [returnedGuild, provisionMutate]);

  const provisioningThis = returnedGuild !== null && selectedId === returnedGuild;
  const termState = provision.isError ? 'error' : provision.isSuccess ? 'done' : 'running';
  const step = !selected ? 1 : provisioningThis ? (provision.isSuccess ? 3 : 2) : selected.connected ? 3 : 1;

  return (
    <div className="connect" ref={rootRef}>
      <CubeBackground mode="wall" burst={burst} />
      <div className="grid-bg" aria-hidden="true" />
      <header className="connect__top" data-stagger>
        <Logo size={30} />
        <ol className="connect__stepper mono" aria-label="Setup steps">
          {['Sign in', 'Pick a server', 'Provision', 'Open vault'].map((label, i) => {
            const done = i === 0 || i < step;
            const active = i === step;
            return (
              <li key={label} className={done ? 'is-done' : active ? 'is-active' : ''}>
                <span className="connect__dot">{done ? '✓' : i + 1}</span>
                {label}
              </li>
            );
          })}
        </ol>
        <UserChip />
      </header>

      <div className="connect__body">
        <section className="connect__pick">
          <h1 data-stagger>
            Pick a server <span className="acc">to haunt.</span>
          </h1>
          <p className="connect__lede" data-stagger>
            Your files live wherever the bot lives. Everyone can share one server: each person gets their own namespace, and the
            chunks share the channels. You need Manage Server to invite the bot.
          </p>
          {guilds.isPending && <p className="connect__note mono">loading your servers…</p>}
          {guilds.isError && <p className="connect__note mono">Couldn&apos;t load your servers: {guilds.error.message}</p>}
          {guilds.isSuccess && list.length === 0 && <p className="connect__note mono">You aren&apos;t in any Discord servers yet.</p>}
          {vaults.length > 0 && (
            <nav className="connect__vaults" aria-label="Your vaults" data-stagger>
              <span className="connect__vaults-label mono">your vaults</span>
              {vaults.map((g) => (
                <Link key={g.id} className="btn btn--primary sheen" to={`/g/${g.id}`}>
                  {g.name} <Icon name="arrowRight" />
                </Link>
              ))}
            </nav>
          )}
          <div className="connect__grid">
            {list.map((g) => {
              const usable = g.connected || g.canManage;
              return (
                <div data-stagger key={g.id}>
                  <button
                    type="button"
                    className={`srv${selectedId === g.id ? ' is-selected' : ''}`}
                    disabled={!usable}
                    aria-pressed={selectedId === g.id}
                    onClick={() => setSelectedId(g.id)}
                  >
                    {g.iconUrl ? (
                      <img className="srv__tile" src={g.iconUrl} alt="" />
                    ) : (
                      <span className="srv__tile" style={{ background: tileColor(g.id) }}>
                        {guildInitials(g.name)}
                      </span>
                    )}
                    <span className="srv__text">
                      <span className="srv__name">{g.name}</span>
                      <span className={`srv__meta mono${g.connected ? ' acc' : ''}`}>{guildMeta(g)}</span>
                    </span>
                  </button>
                </div>
              );
            })}
          </div>
        </section>

        <aside className="term" data-stagger aria-label="Provisioning">
          <div className="term__bar mono">
            <span className="term__light" style={{ background: '#FF3D8B' }} />
            <span className="term__light" style={{ background: '#FFB13D' }} />
            <span className="term__light" style={{ background: 'var(--acc)' }} />
            <span className="term__title">bot@shardbox ~ provision</span>
          </div>
          <div className="term__body mono">
            {!selected && !provisioningThis && (
              <p className="term__idle">
                // pick a server on the left to begin<span className="term__caret" />
              </p>
            )}
            {provisioningThis && (
              <>
                <ProvisionTerminal
                  guildName={selected?.name ?? 'your server'}
                  state={termState}
                  error={provision.error?.message}
                />
                {provision.isError && returnedGuild && (
                  <button type="button" className="btn btn--primary term__cta" onClick={() => provision.mutate(returnedGuild)}>
                    Try again
                  </button>
                )}
                {provision.isSuccess && (
                  <Link className="btn btn--primary term__cta term__cta--glow sheen" to={`/g/${returnedGuild ?? ''}`}>
                    Open the vault <Icon name="arrowRight" />
                  </Link>
                )}
              </>
            )}
            {selected && !provisioningThis && selected.connected && (
              <>
                <p className="term__cmd">$ shardbox status --guild &quot;{selected.name}&quot;</p>
                <p className="term__line term__line--ok">
                  <span className="term__mark">[ ok ]</span>
                  <span className="term__text">Bot is in, channels are provisioned</span>
                </p>
                <button type="button" className="btn btn--primary term__cta sheen" onClick={() => navigate(`/g/${selected.id}`)}>
                  Open the vault <Icon name="arrowRight" />
                </button>
              </>
            )}
            {selected && !provisioningThis && !selected.connected && (
              <>
                <p className="term__cmd">$ shardbox invite --guild &quot;{selected.name}&quot;</p>
                <p className="term__hint">Discord will ask you to confirm the bot&apos;s permissions, then send you back here.</p>
                <button
                  type="button"
                  className="btn btn--primary term__cta sheen"
                  disabled={invite.isPending}
                  onClick={() => invite.mutate(selected.id)}
                >
                  {invite.isPending ? 'Opening Discord…' : `Invite the bot to ${selected.name}`}
                </button>
                {invite.isError && <p className="term__err">{invite.error.message}</p>}
              </>
            )}
          </div>
        </aside>
      </div>
    </div>
  );
}
