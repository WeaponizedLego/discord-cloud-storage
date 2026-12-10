import { useEffect, useRef, useState } from 'react';
import { CHANNEL_HEX } from '../../shared/chunks';
import { formatBytes, pad3 } from '../../shared/format';
import { extensionOf } from '../../shared/kinds';
import { Icon } from '../../shared/ui/Icon';
import type { ShredPhase, Shredder as ShredderType } from './shredder/Shredder';
import { storedChunks, totalChunks, type UploadJob } from './uploadQueue';
import { useUploads } from './UploadProvider';

const CAPTIONS: Record<ShredPhase, (job: UploadJob, chunks: number) => [string, string]> = {
  upload: (j) => [`Uploading ${j.name}`, `${formatBytes(j.size)} streamed to your server`],
  split: (j, n) => ['Splitting into 15 MiB chunks', `${formatBytes(j.size)} ÷ 15 MiB = ${n} ${n === 1 ? 'chunk' : 'chunks'}`],
  encrypt: () => ['Sealing every chunk', 'AES-256-GCM · per-file key · chunk index in the nonce'],
  store: () => ['Dropping chunks into Discord', '1 chunk = 1 message · round-robin across 4 channels'],
  done: (_j, n) => [`Stored. ${n} ${n === 1 ? 'message' : 'messages'}`, 'metadata row written · 0 bytes kept on the server'],
};
const STEPS: { phase: ShredPhase; label: string }[] = [
  { phase: 'upload', label: 'Upload to server' },
  { phase: 'split', label: 'Split into chunks' },
  { phase: 'encrypt', label: 'Encrypt each chunk' },
  { phase: 'store', label: 'Post to Discord' },
];
const ORDER: ShredPhase[] = ['upload', 'split', 'encrypt', 'store', 'done'];

interface LogLine {
  id: number;
  text: string;
  color: string;
}

/** Picks the job to show: the first running one, else the most recent finished one. */
export function featuredJob(jobs: UploadJob[]): UploadJob | undefined {
  return jobs.find((j) => j.status === 'uploading') ?? [...jobs].reverse().find((j) => j.status === 'done');
}

export function ShredderView() {
  const { jobs, shredderOpen, setShredderOpen } = useUploads();
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const shredder = useRef<ShredderType | null>(null);
  const [phase, setPhase] = useState<ShredPhase>('upload');
  const [log, setLog] = useState<LogLine[]>([]);
  const [slow, setSlow] = useState(false);
  const [unavailable, setUnavailable] = useState(false);
  const job = featuredJob(jobs);
  const jobId = job?.id;
  const total = job ? totalChunks(job) : 0;
  const stored = job ? storedChunks(job) : 0;

  useEffect(() => {
    if (!shredderOpen) return undefined;
    const canvas = canvasRef.current;
    if (!canvas) return undefined;
    let disposed = false;
    void import('./shredder/Shredder').then(({ Shredder }) => {
      if (disposed) return;
      try {
        const accent = getComputedStyle(document.documentElement).getPropertyValue('--acc').trim() || '#C6FF3D';
        shredder.current = new Shredder(canvas, {
          accent,
          onPhase: setPhase,
          onLand: (i, bin) =>
            setLog((lines) => [{ id: Date.now() + i, text: `chunk ${pad3(i)} → #shard-0${bin}`, color: CHANNEL_HEX[bin] ?? '#C6FF3D' }, ...lines].slice(0, 7)),
        });
      } catch {
        setUnavailable(true);
      }
    });
    return () => {
      disposed = true;
      shredder.current?.dispose();
      shredder.current = null;
    };
  }, [shredderOpen]);

  // A new featured job restarts the scene; a chunk falls into its bin the
  // moment the server's receipt for it arrives (`stored` below).
  const name = job?.name ?? '';
  const size = job?.size ?? 0;
  useEffect(() => {
    if (!shredderOpen || !jobId) return undefined;
    const id = window.setTimeout(() => {
      setLog([]);
      shredder.current?.start({ name, ext: extensionOf(name), sizeLabel: formatBytes(size), chunks: total });
    }, 50);
    return () => window.clearTimeout(id);
  }, [shredderOpen, jobId, name, size, total]);

  useEffect(() => shredder.current?.setStored(stored), [stored, jobId]);
  useEffect(() => shredder.current?.setSlowMotion(slow), [slow]);

  if (!shredderOpen) return null;
  const [caption, sub] = job ? CAPTIONS[phase](job, total) : ['Nothing uploading', 'drop a file to watch it shred'];
  const current = ORDER.indexOf(phase);

  return (
    <div className="shred" role="dialog" aria-modal="true" aria-label="Upload visualisation">
      <canvas ref={canvasRef} className="shred__canvas" aria-hidden="true" />
      <div className="grid-bg" aria-hidden="true" />
      <div className="shred__top">
        <div className="shred__caption">
          <div className="shred__title">{unavailable ? '3D needs WebGL' : caption}</div>
          <div className="shred__sub mono">{sub}</div>
        </div>
        <div className="shred__panel">
          <div className="shred__count">
            <span className="mono shred__label">Chunks stored</span>
            <span className="shred__num">
              {stored}
              <span> / {total}</span>
            </span>
          </div>
          <div className="shred__bar">
            <div style={{ width: `${total ? Math.round((stored / total) * 100) : 0}%` }} />
          </div>
          <ul className="shred__log mono" aria-live="polite">
            {log.map((l) => (
              <li key={l.id}>
                <span style={{ background: l.color, boxShadow: `0 0 8px ${l.color}` }} />
                {l.text}
              </li>
            ))}
          </ul>
        </div>
      </div>
      <div className="shred__controls">
        <button type="button" className={`btn${slow ? ' is-on' : ''}`} aria-pressed={slow} onClick={() => setSlow((s) => !s)}>
          Slow-mo
        </button>
        <button type="button" className="btn btn--icon" aria-label="Close" onClick={() => setShredderOpen(false)}>
          <Icon name="close" />
        </button>
      </div>
      <ol className="shred__steps" aria-label="Upload steps">
        {STEPS.map((s, i) => {
          const done = i < current;
          const active = i === current;
          return (
            <li key={s.phase} className={done ? 'is-done' : active ? 'is-active' : ''}>
              <span>{done ? '✓' : i + 1}</span>
              {s.label}
            </li>
          );
        })}
      </ol>
    </div>
  );
}
