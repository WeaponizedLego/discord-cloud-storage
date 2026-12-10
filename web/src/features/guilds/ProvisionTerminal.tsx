import { useEffect, useState } from 'react';

export const PROVISION_STEPS = [
  { text: 'Bot joined the server', code: 'OAuth2' },
  { text: 'Create category dcs-vault', code: '201' },
  { text: 'Provision #shard-00 … #shard-03', code: '201 ×4' },
  { text: 'Create #dcs-manifest for metadata backups', code: '201' },
  { text: 'Lock channels to bot-only', code: '204' },
  { text: 'Derive file keys · AES-256-GCM', code: 'ready' },
] as const;

const STEP_MS = 520;

interface Props {
  guildName: string;
  state: 'running' | 'done' | 'error';
  error?: string;
}

/**
 * Plays the provisioning log. While the request runs it walks up to the last
 * step and waits there; it only completes once the server says so.
 */
export function ProvisionTerminal({ guildName, state, error }: Props) {
  const [step, setStep] = useState(0);
  const last = PROVISION_STEPS.length - 1;

  useEffect(() => {
    const target = state === 'done' ? PROVISION_STEPS.length : last;
    if (step >= target) return undefined;
    const id = window.setTimeout(() => setStep((s) => s + 1), STEP_MS);
    return () => window.clearTimeout(id);
  }, [step, state, last]);

  return (
    <div className="term__lines">
      <p className="term__cmd">$ shardbox provision --guild &quot;{guildName}&quot;</p>
      {PROVISION_STEPS.map((s, i) => {
        const ok = i < step;
        const running = i === step && state !== 'error';
        const failed = i === step && state === 'error';
        const cls = ok ? 'term__line term__line--ok' : running ? 'term__line term__line--run' : failed ? 'term__line term__line--err' : 'term__line';
        return (
          <div className={cls} key={s.text}>
            <span className="term__mark">{ok ? '[ ok ]' : running ? '[ .. ]' : failed ? '[fail]' : '[    ]'}</span>
            <span className="term__text">{s.text}</span>
            <span className="term__code">{s.code}</span>
          </div>
        );
      })}
      {state === 'error' && <p className="term__err">{error ?? 'Provisioning failed.'}</p>}
    </div>
  );
}

export function provisionFinished(step: number): boolean {
  return step >= PROVISION_STEPS.length;
}
