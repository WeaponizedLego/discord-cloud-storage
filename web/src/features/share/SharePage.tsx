import { useQuery } from '@tanstack/react-query';
import { useParams } from 'react-router';
import { api, call, shareContentUrl, type Schemas } from '../../api/client';
import { formatBytes, formatWhen } from '../../shared/format';
import { KIND_COLOR, kindOf } from '../../shared/kinds';
import { CubeBackground } from '../../shared/three/CubeBackground';
import { Icon } from '../../shared/ui/Icon';
import { Logo } from '../../shared/ui/Logo';
import './share.css';

export function SharePage() {
  const { token = '' } = useParams();
  const file = useQuery<Schemas['SharedFile']>({
    queryKey: ['shared', token],
    queryFn: () => call(api.GET('/api/shares/{token}', { params: { path: { token } } })),
    retry: false,
  });
  const kind = file.data ? kindOf({ kind: 'file', name: file.data.name, mime: file.data.mime }) : 'doc';

  return (
    <div className="share">
      <CubeBackground mode="vortex" />
      <div className="grid-bg" aria-hidden="true" />
      <header className="share__top">
        <Logo />
      </header>
      <main className="share__card">
        {file.isPending && <p className="mono share__muted">finding the chunks…</p>}
        {file.isError && (
          <>
            <h1 className="share__title">This link is gone</h1>
            <p className="share__muted">It expired, was revoked, or never existed.</p>
          </>
        )}
        {file.data && (
          <>
            <span className="share__icon" style={{ background: `color-mix(in srgb, ${KIND_COLOR[kind]} 15%, transparent)` }}>
              <Icon name={kind} size={44} color={KIND_COLOR[kind]} strokeWidth={1.5} />
            </span>
            <h1 className="share__title">{file.data.name}</h1>
            <p className="share__muted mono">
              {formatBytes(file.data.size)} · link expires {formatWhen(file.data.expiresAt)}
            </p>
            <a className="btn btn--primary btn--lg sheen" href={shareContentUrl(token)} download={file.data.name}>
              <Icon name="download" strokeWidth={2.2} />
              Download
            </a>
            <p className="share__fine">Stitched on the fly from encrypted chunks stored as Discord messages.</p>
          </>
        )}
      </main>
    </div>
  );
}
