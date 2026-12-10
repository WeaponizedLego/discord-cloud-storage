import { useEffect, useRef, useState } from 'react';
import { pad3 } from '../../shared/format';
import { staggerIn } from '../../shared/motion';
import { CubeBackground } from '../../shared/three/CubeBackground';
import { Icon } from '../../shared/ui/Icon';
import { Logo } from '../../shared/ui/Logo';
import { animate, stagger } from 'animejs';
import { prefersReducedMotion } from '../../shared/motion';
import './login.css';

const LINES: { words: string[]; accent?: string }[] = [
  { words: ['Your', 'files,'] },
  { words: ['smuggled', 'into', 'chat.'], accent: 'chat.' },
];

const CHIPS = ['AES-256-GCM per chunk', '15 MiB chunks', 'bot-only channels', 'metadata backed up to #dcs-manifest'];

function hexOf(i: number): string {
  return (Math.imul(i + 11, 2654435761) >>> 0).toString(16).padStart(8, '0');
}

const TICKER = Array.from({ length: 14 }, (_, i) => `chunk_${pad3(i)} → #shard-0${i % 4} · 0x${hexOf(i)}…`).join('     ▸     ');

export function LoginPage() {
  const rootRef = useRef<HTMLDivElement>(null);
  const [burst, setBurst] = useState(0);

  useEffect(() => {
    const root = rootRef.current;
    if (!root) return;
    staggerIn(root.querySelectorAll('[data-stagger]'));
    const letters = root.querySelectorAll('.login__ltr');
    if (letters.length && !prefersReducedMotion()) {
      animate(letters, {
        translateY: ['110%', '0%'],
        rotate: [14, 0],
        opacity: [0, 1],
        duration: 1300,
        ease: 'outExpo',
        delay: stagger(26, { start: 120 }),
      });
    }
  }, []);

  return (
    <div className="login" ref={rootRef}>
      <CubeBackground mode="vortex" burst={burst} />
      <div className="grid-bg" aria-hidden="true" />
      <header className="login__top" data-stagger>
        <Logo />
        <div className="login__status mono">
          <span className="login__pulse" />
          bot online · 4 chunk lanes · 0 B on disk
        </div>
      </header>
      <main className="login__main">
        <p className="login__kicker mono" data-stagger>// cloud storage, except it&apos;s a Discord server</p>
        <h1 className="login__title">
          {LINES.map((line) => (
            <span className="login__line" key={line.words.join(' ')}>
              {line.words.map((word) => (
                <span className="login__word" key={word}>
                  {Array.from(word).map((ch, i) => (
                    <span className={word === line.accent ? 'login__ltr acc' : 'login__ltr'} key={`${ch}${i}`}>
                      {ch}
                    </span>
                  ))}
                </span>
              ))}
            </span>
          ))}
        </h1>
        <p className="login__lede" data-stagger>
          Sign in with Discord, pick a server, and every upload gets shredded into 15&nbsp;MiB encrypted chunks that live as
          messages in your channels. The server only keeps the map.
        </p>
        <div className="login__ctas" data-stagger>
          <a className="btn btn--primary btn--lg sheen" href="/auth/login">
            <Icon name="chat" size={22} strokeWidth={2} />
            Continue with Discord
            <Icon name="arrowRight" size={18} strokeWidth={2.2} />
          </a>
          <button type="button" className="btn btn--lg login__ghost" onClick={() => setBurst((b) => b + 1)}>
            <Icon name="shred" size={18} strokeWidth={2} />
            Watch it shred
          </button>
        </div>
        <ul className="login__chips mono" data-stagger>
          {CHIPS.map((c) => (
            <li key={c}>{c}</li>
          ))}
        </ul>
      </main>
      <footer className="login__ticker mono" aria-hidden="true">
        <div className="login__ticker-track">
          <span>{TICKER}</span>
          <span>{TICKER}</span>
        </div>
      </footer>
    </div>
  );
}
