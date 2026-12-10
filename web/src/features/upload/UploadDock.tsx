import { useState } from 'react';
import { chunkCount } from '../../shared/chunks';
import { KIND_COLOR, kindOf } from '../../shared/kinds';
import { Icon } from '../../shared/ui/Icon';
import { remainingChunks, storedChunks, tilesFor, type UploadJob } from './uploadQueue';
import { useUploads } from './UploadProvider';
import './upload.css';

function stateLabel(job: UploadJob): string {
  if (job.status === 'queued') return 'queued';
  if (job.status === 'error') return 'failed';
  if (job.status === 'done') return 'stored';
  return `${storedChunks(job)}/${chunkCount(job.size)}`;
}

export function UploadDock() {
  const { jobs, dismiss, clearFinished, setShredderOpen } = useUploads();
  const [open, setOpen] = useState(true);
  if (jobs.length === 0) return null;
  const active = jobs.filter((j) => j.status === 'uploading' || j.status === 'queued');
  const left = remainingChunks(jobs);

  return (
    <section className="dock" aria-label="Uploads">
      <div className="dock__head">
        {active.length > 0 ? <span className="dock__spinner" aria-hidden="true" /> : <Icon name="check" color="var(--acc)" />}
        <div className="dock__title">
          <div className="dock__name">
            {active.length > 0 ? `Shredding ${active.length} ${active.length === 1 ? 'file' : 'files'}` : 'All uploads finished'}
          </div>
          <div className="dock__sub mono">{active.length > 0 ? `${left} chunks left · AES-256-GCM` : 'every chunk is in Discord'}</div>
        </div>
        {active.length > 0 && (
          <button type="button" className="btn btn--sm" onClick={() => setShredderOpen(true)}>
            Watch it shred
          </button>
        )}
        {active.length === 0 && (
          <button type="button" className="btn btn--sm" onClick={clearFinished}>
            Clear
          </button>
        )}
        <button
          type="button"
          className="btn btn--sm btn--icon dock__toggle"
          aria-label={open ? 'Collapse uploads' : 'Expand uploads'}
          aria-expanded={open}
          onClick={() => setOpen((o) => !o)}
        >
          <Icon name="chevronDown" className={open ? '' : 'dock__chev--up'} />
        </button>
      </div>
      {open && (
        <ul className="dock__list">
          {jobs.map((job) => {
            const kind = kindOf({ kind: 'file', name: job.name });
            return (
              <li key={job.id} className="dock__job">
                <div className="dock__row">
                  <Icon name={kind} size={16} color={KIND_COLOR[kind]} />
                  <span className="dock__file">{job.name}</span>
                  <span className={`dock__state mono dock__state--${job.status}`}>{stateLabel(job)}</span>
                  {(job.status === 'error' || job.status === 'queued' || job.status === 'uploading') && (
                    <button type="button" className="dock__x" aria-label={`Cancel ${job.name}`} onClick={() => dismiss(job.id)}>
                      <Icon name="close" size={14} />
                    </button>
                  )}
                </div>
                {job.error && <div className="dock__err">{job.error}</div>}
                <div className="dock__tiles" aria-hidden="true">
                  {tilesFor(job).map((t, i) => (
                    <span key={i} className={`qt qt--${t}`} />
                  ))}
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
}
