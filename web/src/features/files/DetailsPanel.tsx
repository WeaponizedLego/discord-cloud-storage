import { useEffect, useRef, useState } from 'react';
import { contentUrl, type ApiNode } from '../../api/client';
import { CHANNEL_COLORS } from '../../shared/chunks';
import { formatBytes, formatWhen, pad3 } from '../../shared/format';
import { KIND_COLOR, KIND_LABEL, extensionOf, kindOf } from '../../shared/kinds';
import { staggerIn } from '../../shared/motion';
import { Icon } from '../../shared/ui/Icon';
import { useChunks, useShareLink } from './api';
import { NodeIcon } from './NodeIcon';

export interface DetailActions {
  onRename: (node: ApiNode, name: string) => void;
  onTrash: (node: ApiNode) => void;
  onRestore: (node: ApiNode) => void;
  onShare: (node: ApiNode) => void;
  onUnshare: (node: ApiNode) => void;
  onVerify: (node: ApiNode) => void;
  onCopy: (text: string) => void;
}

interface Props extends DetailActions {
  node: ApiNode | null;
  inTrash: boolean;
  renaming: boolean;
  setRenaming: (on: boolean) => void;
  folderSummary: { title: string; subtitle: string };
  verifying: boolean;
}

function Preview({ node }: { node: ApiNode }) {
  const kind = kindOf(node);
  const usable = node.status === 'ready';
  if (usable && kind === 'image') return <img className="details__media" src={contentUrl(node.id, true)} alt={`Preview of ${node.name}`} />;
  if (usable && kind === 'video') return <video className="details__media" src={contentUrl(node.id, true)} controls preload="metadata" />;
  if (usable && kind === 'audio') return <audio className="details__audio" src={contentUrl(node.id, true)} controls preload="none" />;
  return (
    <span className="details__float">
      <NodeIcon node={node} size={88} />
    </span>
  );
}

function ChunkHealth({ node }: { node: ApiNode }) {
  const chunks = useChunks(node.id);
  const missing = new Set(node.missingChunks ?? []);
  const list = chunks.data ?? [];
  const channels = Array.from(new Set(list.map((c) => c.channelName))).sort();
  const colorOf = (name: string) => CHANNEL_COLORS[Math.max(0, channels.indexOf(name)) % CHANNEL_COLORS.length] ?? 'var(--acc)';
  const shown = list.slice(0, 120);
  const counts = channels.map((name) => ({ name, count: list.filter((c) => c.channelName === name).length }));
  const max = Math.max(1, ...counts.map((c) => c.count));
  const present = list.filter((c) => c.present && !missing.has(c.index)).length;

  return (
    <section data-detail>
      <div className="details__label">
        <span>Chunk health</span>
        <span className={missing.size ? 'details__bad' : 'acc'}>
          {chunks.isPending ? 'loading…' : missing.size ? `${present}/${list.length} present` : `${list.length}/${list.length} present`}
        </span>
      </div>
      <div className="health">
        {shown.map((c) => {
          const gone = missing.has(c.index) || !c.present;
          return (
            <span
              key={c.index}
              className={`health__tile${gone ? ' is-missing' : ''}`}
              style={gone ? undefined : { background: colorOf(c.channelName) }}
              title={`chunk ${pad3(c.index)} → #${c.channelName} · msg ${c.messageId}`}
            />
          );
        })}
      </div>
      <p className="details__note">
        {list.length > shown.length ? `Showing ${shown.length} of ${list.length} · ` : ''}one square = one Discord message
      </p>
      <div className="details__chans">
        {counts.map((c) => (
          <div key={c.name} className="details__chan mono">
            <span className="details__chan-name">#{c.name}</span>
            <span className="details__chan-bar">
              <span style={{ width: `${Math.round((c.count / max) * 100)}%`, background: colorOf(c.name) }} />
            </span>
            <span className="details__chan-n">{c.count}</span>
          </div>
        ))}
      </div>
    </section>
  );
}

function ShareSection({ node, onShare, onUnshare, onCopy }: { node: ApiNode } & Pick<DetailActions, 'onShare' | 'onUnshare' | 'onCopy'>) {
  const link = useShareLink(node.id, true);
  return (
    <section data-detail>
      <div className="details__label">
        <span>Share link</span>
      </div>
      {link.data ? (
        <>
          <div className="share-row">
            <span className="share-row__url mono">{link.data.url}</span>
            <button type="button" className="btn btn--sm" onClick={() => onCopy(link.data?.url ?? '')}>
              Copy
            </button>
          </div>
          <p className="details__note">
            Anyone with the link · expires {formatWhen(link.data.expiresAt)} ·{' '}
            <button type="button" className="linklike" onClick={() => onUnshare(node)}>
              revoke
            </button>
          </p>
        </>
      ) : (
        <button type="button" className="btn share-create" onClick={() => onShare(node)}>
          Create a public link
        </button>
      )}
    </section>
  );
}

function RenameForm({ initial, onDone }: { initial: string; onDone: (name: string) => void }) {
  const [draft, setDraft] = useState(initial);
  return (
    <form
      className="rename"
      onSubmit={(e) => {
        e.preventDefault();
        onDone(draft.trim());
      }}
    >
      <label className="rename__field">
        <span className="sr-only">New name</span>
        <input autoFocus value={draft} onChange={(e) => setDraft(e.target.value)} onKeyDown={(e) => e.key === 'Escape' && onDone(initial)} />
      </label>
      <button type="submit" className="btn btn--primary btn--sm">
        Save
      </button>
    </form>
  );
}

export function DetailsPanel(props: Props) {
  const { node, inTrash, renaming, setRenaming, folderSummary, verifying } = props;
  const rootRef = useRef<HTMLElement>(null);

  useEffect(() => {
    if (rootRef.current) staggerIn(rootRef.current.querySelectorAll('[data-detail]'), { y: 0, x: 24, step: 50 });
  }, [node?.id]);

  if (!node) {
    return (
      <aside className="details" ref={rootRef} aria-label="Details">
        <div className="details__empty" data-detail>
          <div className="details__label">
            <span>This folder</span>
          </div>
          <div className="details__empty-title">{folderSummary.title}</div>
          <div className="details__empty-sub">{folderSummary.subtitle}</div>
          <p className="details__note">Pick a file to see where its chunks live, check their health or share it.</p>
        </div>
      </aside>
    );
  }

  const kind = kindOf(node);
  const isFile = node.kind === 'file';
  const missing = node.missingChunks ?? [];

  return (
    <aside className="details" ref={rootRef} aria-label="Details">
      <div className="details__preview" data-detail>
        <Preview node={node} />
        <span className="details__kind mono" style={{ color: KIND_COLOR[kind] }}>
          {KIND_LABEL[kind].toUpperCase()}
          {isFile && extensionOf(node.name) ? ` · ${extensionOf(node.name)}` : ''}
        </span>
      </div>
      <div data-detail>
        {renaming ? (
          <RenameForm
            initial={node.name}
            onDone={(name) => {
              if (name && name !== node.name) props.onRename(node, name);
              setRenaming(false);
            }}
          />
        ) : (
          <h2 className="details__name">{node.name}</h2>
        )}
        {node.path && <div className="details__path">{node.path}</div>}
      </div>
      <div className="details__actions" data-detail>
        {isFile && (
          <a className="details__action" href={contentUrl(node.id)} download={node.name}>
            <Icon name="download" />
            Download
          </a>
        )}
        {isFile && !inTrash && (
          <button type="button" className="details__action" onClick={() => props.onShare(node)}>
            <Icon name="link" />
            Share
          </button>
        )}
        {!inTrash && (
          <button type="button" className="details__action" onClick={() => setRenaming(true)}>
            <Icon name="rename" />
            Rename
          </button>
        )}
        {inTrash ? (
          <button type="button" className="details__action" onClick={() => props.onRestore(node)}>
            <Icon name="restore" />
            Restore
          </button>
        ) : (
          <button type="button" className="details__action details__action--danger" onClick={() => props.onTrash(node)}>
            <Icon name="trash" />
            Trash
          </button>
        )}
      </div>
      {node.status === 'damaged' && (
        <div className="alert" role="alert" data-detail>
          <div className="alert__title">
            {missing.length === 1 ? `Chunk ${pad3(missing[0] ?? 0)} is gone` : `${missing.length} chunks are gone`}
          </div>
          <p>
            Someone deleted {missing.length === 1 ? 'its message' : 'their messages'} in Discord. Chunks have no redundancy, so this file
            can&apos;t be stitched back together. Re-upload it from your disk.
          </p>
          <div className="alert__actions">
            <button type="button" className="btn btn--sm" disabled={verifying} onClick={() => props.onVerify(node)}>
              {verifying ? 'Checking…' : 'Check again'}
            </button>
            <button type="button" className="btn btn--sm" onClick={() => props.onTrash(node)}>
              Remove file
            </button>
          </div>
        </div>
      )}
      <dl className="details__facts" data-detail>
        <div>
          <dt>Size</dt>
          <dd>{formatBytes(node.size)}</dd>
        </div>
        <div>
          <dt>Chunks</dt>
          <dd>{node.chunkCount} × 15 MiB</dd>
        </div>
        <div>
          <dt>Modified</dt>
          <dd>{formatWhen(node.updatedAt)}</dd>
        </div>
        <div>
          <dt>Encryption</dt>
          <dd>AES-256-GCM</dd>
        </div>
      </dl>
      {isFile && (
        <>
          <ChunkHealth node={node} />
          <button type="button" className="btn verify-btn" data-detail disabled={verifying} onClick={() => props.onVerify(node)}>
            <Icon name="shield" />
            {verifying ? 'Checking every message…' : 'Verify chunks in Discord'}
          </button>
          {!inTrash && <ShareSection node={node} onShare={props.onShare} onUnshare={props.onUnshare} onCopy={props.onCopy} />}
        </>
      )}
    </aside>
  );
}
