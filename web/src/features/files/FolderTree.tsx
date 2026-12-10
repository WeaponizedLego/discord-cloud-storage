import { useState } from 'react';
import type { ApiNode } from '../../api/client';
import { Icon } from '../../shared/ui/Icon';
import { useListing } from './api';

interface TreeProps {
  guildId: string;
  activeId: string | null;
  /** Folder ids to show expanded (the current path). */
  openPath: ReadonlySet<string>;
  onPick: (folder: { id: string; name: string }) => void;
  /** Folders that may not be picked (e.g. the ones being moved). */
  disabledIds?: ReadonlySet<string>;
}

/** Lazily loaded folder tree: each expanded folder fetches its own children. */
export function FolderTree(props: TreeProps) {
  const root = useListing(props.guildId, undefined);
  if (!root.data) return <div className="tree__loading mono">loading folders…</div>;
  const folder = root.data.folder;
  return (
    <ul className="tree" role="tree">
      <TreeItem {...props} node={folder} depth={0} initiallyOpen />
    </ul>
  );
}

interface ItemProps extends TreeProps {
  node: Pick<ApiNode, 'id' | 'name'>;
  depth: number;
  initiallyOpen?: boolean;
}

function TreeItem({ node, depth, initiallyOpen = false, ...props }: ItemProps) {
  const [open, setOpen] = useState(initiallyOpen || props.openPath.has(node.id));
  const children = useListing(props.guildId, depth === 0 ? undefined : node.id, open);
  const folders = (children.data?.children ?? []).filter((c) => c.kind === 'folder');
  const active = props.activeId === node.id;
  const disabled = props.disabledIds?.has(node.id) ?? false;
  const hasChildren = !children.data || folders.length > 0;

  return (
    <li role="treeitem" aria-expanded={open} aria-selected={active}>
      <div className="tree__row" style={{ paddingLeft: depth * 14 }}>
        <button
          type="button"
          className="tree__chev"
          aria-label={`${open ? 'Collapse' : 'Expand'} ${node.name}`}
          style={{ visibility: hasChildren ? 'visible' : 'hidden' }}
          onClick={() => setOpen((o) => !o)}
        >
          <Icon name="chevronRight" size={12} strokeWidth={2.4} className={open ? 'tree__chev--open' : ''} />
        </button>
        <button type="button" className={`tree__item${active ? ' is-active' : ''}`} disabled={disabled} onClick={() => props.onPick(node)}>
          <Icon name="folder" size={17} />
          <span>{node.name}</span>
        </button>
      </div>
      {open && folders.length > 0 && (
        <ul role="group">
          {folders.map((f) => (
            <TreeItem key={f.id} {...props} node={f} depth={depth + 1} />
          ))}
        </ul>
      )}
    </li>
  );
}
