import { useCallback, useEffect, useMemo, useRef, useState, type MouseEvent } from 'react';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router';
import { ApiError, contentUrl, type ApiNode } from '../../api/client';
import { formatBytes } from '../../shared/format';
import { staggerIn } from '../../shared/motion';
import { CubeBackground } from '../../shared/three/CubeBackground';
import { Icon } from '../../shared/ui/Icon';
import { useToast } from '../../shared/ui/Toasts';
import { DropOverlay } from '../upload/DropOverlay';
import { useUploads } from '../upload/UploadProvider';
import { useListing, useNodeMutations, useSectionNodes, type Section } from './api';
import { BulkBar } from './BulkBar';
import { ContextMenu, type MenuItem } from './ContextMenu';
import { DetailsPanel } from './DetailsPanel';
import { FileGrid } from './FileGrid';
import { FileTable } from './FileTable';
import { MoveDialog } from './MoveDialog';
import { FILTERS, filterNodes, nextSort, sortNodes, summarize, toggleId, uniqueName, type KindFilter, type Sort } from './nodeList';
import { Sidebar } from './Sidebar';
import { TopBar } from './TopBar';
import './files.css';

const TITLES: Record<Exclude<Section, 'folder' | 'search'>, [string, string]> = {
  recent: ['Recent', 'The files you touched last.'],
  shared: ['Shared links', 'Public links your server stitches together on the fly.'],
  trash: ['Trash', 'Chunk messages are deleted from Discord when the retention period ends.'],
};

function errorText(err: unknown): string {
  if (err instanceof ApiError) return err.message;
  return err instanceof Error ? err.message : 'Something went wrong';
}

/** Triggers a browser download for each file, one anchor click at a time. */
function downloadAll(nodes: ApiNode[]): void {
  nodes.forEach((n, i) => {
    window.setTimeout(() => {
      const a = document.createElement('a');
      a.href = contentUrl(n.id);
      a.download = n.name;
      a.click();
    }, i * 300);
  });
}

export function FileManager({ section }: { section: Section }) {
  const { guildId = '', folderId } = useParams();
  const [params] = useSearchParams();
  const q = section === 'search' ? (params.get('q') ?? '') : '';
  const navigate = useNavigate();
  const toast = useToast();
  const uploads = useUploads();
  const m = useNodeMutations(guildId);

  const listing = useListing(guildId, folderId, section === 'folder');
  const flat = useSectionNodes(guildId, section === 'folder' ? 'recent' : section, q, section !== 'folder');
  const query = section === 'folder' ? listing : flat;
  const rawNodes = useMemo(
    () => (section === 'folder' ? (listing.data?.children ?? []) : (flat.data ?? [])),
    [section, listing.data, flat.data],
  );

  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [focusId, setFocusId] = useState<string | null>(null);
  const [renaming, setRenaming] = useState(false);
  const [view, setView] = useState<'list' | 'grid'>('list');
  const [filter, setFilter] = useState<KindFilter>('all');
  const [sort, setSort] = useState<Sort>({ key: 'name', dir: 1 });
  const [menu, setMenu] = useState<{ node: ApiNode; x: number; y: number } | null>(null);
  const [moving, setMoving] = useState<Set<string> | null>(null);
  const [burst, setBurst] = useState(0);
  const fileInput = useRef<HTMLInputElement>(null);
  const mainRef = useRef<HTMLElement>(null);

  const inTrash = section === 'trash';
  const nodes = useMemo(() => {
    const filtered = filterNodes(rawNodes, filter);
    return section === 'recent' ? filtered : sortNodes(filtered, sort);
  }, [rawNodes, filter, sort, section]);
  const focused = rawNodes.find((n) => n.id === focusId) ?? null;
  const selectedNodes = rawNodes.filter((n) => selected.has(n.id));
  const currentFolder = listing.data?.folder;
  const uploadTarget = section === 'folder' ? (folderId ?? currentFolder?.id) : undefined;

  // Reset per-view state when the view changes.
  const viewKey = `${section}:${folderId ?? ''}:${q}`;
  const [shownKey, setShownKey] = useState(viewKey);
  if (shownKey !== viewKey) {
    setShownKey(viewKey);
    setSelected(new Set());
    setFocusId(null);
    setRenaming(false);
  }

  useEffect(() => {
    if (mainRef.current && query.isSuccess) staggerIn(mainRef.current.querySelectorAll('[data-row]'), { y: 14, step: 24 });
  }, [query.isSuccess, viewKey, view, filter, sort]);

  const title =
    section === 'folder'
      ? (currentFolder?.name ?? 'Vault')
      : section === 'search'
        ? `Results for “${q}”`
        : TITLES[section][0];
  const sum = summarize(rawNodes);
  const subtitle =
    section === 'folder'
      ? `${rawNodes.length} items · ${formatBytes(sum.bytes)} in ${sum.chunks} chunks`
      : section === 'search'
        ? `${rawNodes.length} matches across every folder`
        : TITLES[section][1];

  const enqueue = useCallback(
    (files: File[]) => {
      uploads.enqueue(files, { guildId, parentId: uploadTarget });
      setBurst((b) => b + 1);
    },
    [uploads, guildId, uploadTarget],
  );

  const trashNodes = useCallback(
    (list: ApiNode[]) => {
      if (list.length === 0) return;
      const ids = list.map((n) => n.id);
      m.trash.mutate(ids, {
        onSuccess: () => {
          setSelected((s) => new Set([...s].filter((id) => !ids.includes(id))));
          if (focusId && ids.includes(focusId)) setFocusId(null);
          toast({
            text: list.length === 1 ? `${list[0]?.name ?? 'Item'} moved to trash` : `${list.length} items moved to trash`,
            sub: 'chunk messages stay until the janitor runs',
            undo: () => m.restore.mutate(ids, { onError: (err) => toast({ text: 'Undo failed', sub: errorText(err) }) }),
          });
        },
        onError: (err) => toast({ text: 'Couldn’t move to trash', sub: errorText(err) }),
      });
    },
    [m.trash, m.restore, toast, focusId],
  );

  const restoreNodes = (list: ApiNode[]) => {
    m.restore.mutate(
      list.map((n) => n.id),
      {
        onSuccess: () => {
          setSelected(new Set());
          toast({ text: list.length === 1 ? `${list[0]?.name ?? 'Item'} restored` : `${list.length} items restored`, sub: 'chunks were never deleted' });
        },
        onError: (err) => toast({ text: 'Couldn’t restore', sub: errorText(err) }),
      },
    );
  };

  const copy = (text: string) => {
    void navigator.clipboard?.writeText(text).then(
      () => toast({ text: 'Link copied', sub: text }),
      () => toast({ text: 'Copy this link', sub: text }),
    );
  };

  const share = (node: ApiNode) =>
    m.share.mutate(node.id, {
      onSuccess: (link) => copy(link.url),
      onError: (err) => toast({ text: 'Couldn’t create a link', sub: errorText(err) }),
    });

  const rename = (node: ApiNode, name: string) =>
    m.update.mutate(
      { nodeId: node.id, name },
      {
        onSuccess: () => toast({ text: `Renamed to ${name}`, sub: 'metadata only · chunks untouched' }),
        onError: (err) => toast({ text: 'Couldn’t rename', sub: errorText(err) }),
      },
    );

  const verify = (node: ApiNode) =>
    m.verify.mutate(node.id, {
      onSuccess: (r) =>
        toast(
          r.missing.length === 0
            ? { text: `All ${r.total} chunks are in Discord`, sub: 'every message answered' }
            : { text: `${r.missing.length} of ${r.total} chunks are missing`, sub: 'the file can’t be stitched until re-uploaded' },
        ),
      onError: (err) => toast({ text: 'Couldn’t verify', sub: errorText(err) }),
    });

  const newFolder = () => {
    const name = uniqueName(
      'New folder',
      rawNodes.map((n) => n.name),
    );
    m.createFolder.mutate(
      { parentId: uploadTarget, name },
      {
        onSuccess: (folder) => {
          setFocusId(folder.id);
          setRenaming(true);
          toast({ text: 'Folder created', sub: 'folders are metadata only · nothing sent to Discord' });
        },
        onError: (err) => toast({ text: 'Couldn’t create folder', sub: errorText(err) }),
      },
    );
  };

  const moveTo = (targetId: string, targetName: string) => {
    const ids = [...(moving ?? [])];
    setMoving(null);
    Promise.allSettled(ids.map((nodeId) => m.update.mutateAsync({ nodeId, parentId: targetId }))).then((results) => {
      const failed = results.filter((r) => r.status === 'rejected');
      setSelected(new Set());
      if (failed.length === 0) toast({ text: `Moved ${ids.length} ${ids.length === 1 ? 'item' : 'items'} to ${targetName}`, sub: 'instant: only the metadata changed' });
      else toast({ text: `${failed.length} ${failed.length === 1 ? 'item' : 'items'} couldn’t move`, sub: errorText((failed[0] as PromiseRejectedResult).reason) });
    });
  };

  const open = (node: ApiNode) => {
    if (node.kind === 'folder' && !inTrash) navigate(`/g/${guildId}/f/${node.id}`);
    else {
      setFocusId(node.id);
      setRenaming(false);
    }
  };

  const menuItems = (node: ApiNode): MenuItem[] => {
    const isFile = node.kind === 'file';
    if (inTrash) {
      return [
        { label: 'Show details', icon: 'eye', onSelect: () => setFocusId(node.id) },
        { label: 'Restore', icon: 'restore', onSelect: () => restoreNodes([node]) },
      ];
    }
    const items: MenuItem[] = [{ label: isFile ? 'Show details' : 'Open', icon: isFile ? 'eye' : 'folder', hint: 'Space', onSelect: () => open(node) }];
    if (isFile) items.push({ label: 'Download', icon: 'download', onSelect: () => downloadAll([node]) });
    items.push(
      { label: 'Rename', icon: 'rename', hint: 'F2', onSelect: () => { setFocusId(node.id); setRenaming(true); } },
      { label: 'Move to…', icon: 'move', onSelect: () => setMoving(new Set([node.id])) },
    );
    if (isFile) items.push({ label: 'Copy share link', icon: 'link', onSelect: () => share(node) });
    items.push({ label: 'Move to trash', icon: 'trash', hint: 'Del', danger: true, onSelect: () => trashNodes([node]) });
    return items;
  };

  const onMenu = (node: ApiNode, e: MouseEvent<HTMLButtonElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    setMenu({ node, x: Math.max(12, r.right - 240), y: Math.min(window.innerHeight - 300, r.bottom + 6) });
  };

  // Keyboard shortcuts on the page (ignored while typing).
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null;
      if (el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.isContentEditable)) return;
      if ((e.key === 'Delete' || e.key === 'Backspace') && selectedNodes.length > 0 && !inTrash) {
        e.preventDefault();
        trashNodes(selectedNodes);
      } else if (e.key === 'F2' && focused) {
        e.preventDefault();
        setRenaming(true);
      } else if (e.key === 'Escape') {
        setSelected(new Set());
      } else if (e.key === 'a' && (e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        setSelected(new Set(nodes.map((n) => n.id)));
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [selectedNodes, focused, inTrash, nodes, trashNodes]);

  const itemProps = {
    onOpen: open,
    onToggle: (n: ApiNode) => setSelected((s) => toggleId(s, n.id)),
    onMenu,
  };
  const selSum = summarize(selectedNodes);
  const openPath = new Set((listing.data?.breadcrumbs ?? []).map((c) => c.id));

  return (
    <div className="fm">
      <CubeBackground mode="field" burst={burst} opacity={0.45} count={260} />
      <div className="grid-bg" aria-hidden="true" />
      <TopBar guildId={guildId} query={q} />
      <div className="fm__body">
        <Sidebar guildId={guildId} activeFolderId={section === 'folder' ? (currentFolder?.id ?? null) : null} openPath={openPath} />
        <main className="fm__main" ref={mainRef}>
          <div className="fm__head">
            <div className="fm__titles">
              {section === 'folder' && listing.data && (
                <nav aria-label="Breadcrumb" className="crumbs">
                  {listing.data.breadcrumbs.map((c, i, all) => (
                    <span key={c.id} className="crumbs__item">
                      {i > 0 && <span className="crumbs__sep">/</span>}
                      {i === all.length - 1 ? (
                        <span aria-current="page">{c.name}</span>
                      ) : (
                        <Link to={i === 0 ? `/g/${guildId}` : `/g/${guildId}/f/${c.id}`}>{c.name}</Link>
                      )}
                    </span>
                  ))}
                </nav>
              )}
              <h1 className="fm__title">{title}</h1>
              <p className="fm__sub">{subtitle}</p>
            </div>
            {section === 'folder' && (
              <div className="fm__actions">
                <button type="button" className="btn" onClick={newFolder} disabled={m.createFolder.isPending}>
                  <Icon name="newFolder" />
                  New folder
                </button>
                <button type="button" className="btn btn--primary" onClick={() => fileInput.current?.click()}>
                  <Icon name="upload" strokeWidth={2.2} />
                  Upload
                </button>
                <input
                  ref={fileInput}
                  type="file"
                  multiple
                  hidden
                  onChange={(e) => {
                    enqueue(Array.from(e.target.files ?? []));
                    e.target.value = '';
                  }}
                />
              </div>
            )}
          </div>

          <div className="fm__tools">
            <div className="chips" role="group" aria-label="Filter by type">
              {FILTERS.map((f) => (
                <button key={f.id} type="button" className={`chip-btn${filter === f.id ? ' is-on' : ''}`} aria-pressed={filter === f.id} onClick={() => setFilter(f.id)}>
                  {f.label}
                </button>
              ))}
            </div>
            <div className="seg" role="group" aria-label="View">
              <button type="button" aria-label="List view" aria-pressed={view === 'list'} className={view === 'list' ? 'is-on' : ''} onClick={() => setView('list')}>
                <Icon name="list" />
              </button>
              <button type="button" aria-label="Grid view" aria-pressed={view === 'grid'} className={view === 'grid' ? 'is-on' : ''} onClick={() => setView('grid')}>
                <Icon name="grid" />
              </button>
            </div>
          </div>

          {selected.size > 0 && (
            <BulkBar
              count={selected.size}
              bytes={selSum.bytes}
              chunks={selSum.chunks}
              inTrash={inTrash}
              onDownload={() => downloadAll(selectedNodes.filter((n) => n.kind === 'file'))}
              onMove={() => setMoving(new Set(selected))}
              onShare={() => selectedNodes.filter((n) => n.kind === 'file').forEach(share)}
              onTrash={() => trashNodes(selectedNodes)}
              onRestore={() => restoreNodes(selectedNodes)}
              onClear={() => setSelected(new Set())}
            />
          )}

          {query.isPending && query.fetchStatus !== 'idle' && <div className="fm__state mono">stitching the listing…</div>}
          {query.isError && (
            <div className="fm__state fm__state--error">
              <strong>Couldn&apos;t load this view.</strong> {errorText(query.error)}
            </div>
          )}
          {query.isSuccess && nodes.length > 0 &&
            (view === 'list' ? (
              <FileTable
                nodes={nodes}
                selected={selected}
                focusId={focusId}
                showPath={section !== 'folder'}
                inTrash={inTrash}
                sort={sort}
                onSort={(key) => setSort((s) => nextSort(s, key))}
                onToggleAll={() => setSelected((s) => (nodes.every((n) => s.has(n.id)) ? new Set() : new Set(nodes.map((n) => n.id))))}
                {...itemProps}
              />
            ) : (
              <FileGrid nodes={nodes} selected={selected} {...itemProps} />
            ))}
          {query.isSuccess && nodes.length === 0 && (
            <div className="empty">
              <div className="empty__title">{section === 'search' ? 'No matches' : inTrash ? 'Trash is empty' : 'Nothing here yet'}</div>
              <p>{section === 'folder' ? 'Drop files anywhere to shred them into this folder.' : 'Nothing to show in this view.'}</p>
            </div>
          )}

          {section === 'folder' && (
            <button type="button" className="dropzone" onClick={() => fileInput.current?.click()}>
              <Icon name="upload" color="var(--acc)" strokeWidth={2} />
              Drop files anywhere to shred them into <strong>{title}</strong>, or click to pick some
            </button>
          )}
          <p className="fm__keys mono">
            <span>Del trash</span>
            <span>F2 rename</span>
            <span>⌘A select all</span>
            <span>Esc clear selection</span>
          </p>
        </main>
        <DetailsPanel
          node={focused}
          inTrash={inTrash}
          renaming={renaming}
          setRenaming={setRenaming}
          folderSummary={{ title, subtitle }}
          verifying={m.verify.isPending}
          onRename={rename}
          onTrash={(n) => trashNodes([n])}
          onRestore={(n) => restoreNodes([n])}
          onShare={share}
          onUnshare={(n) => m.unshare.mutate(n.id, { onSuccess: () => toast({ text: 'Link revoked', sub: 'the old URL now answers 404' }) })}
          onVerify={verify}
          onCopy={copy}
        />
      </div>

      {menu && <ContextMenu x={menu.x} y={menu.y} label={menu.node.name} items={menuItems(menu.node)} onClose={() => setMenu(null)} />}
      {moving && (
        <MoveDialog guildId={guildId} count={moving.size} movingIds={moving} onMove={moveTo} onClose={() => setMoving(null)} />
      )}
      {section === 'folder' && <DropOverlay targetName={title} onFiles={enqueue} />}
    </div>
  );
}
