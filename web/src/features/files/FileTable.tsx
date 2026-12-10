import type { MouseEvent } from 'react';
import type { ApiNode } from '../../api/client';
import { formatBytes, formatWhen } from '../../shared/format';
import { Icon } from '../../shared/ui/Icon';
import { ChunkStrip, NodeIcon, statusOf } from './NodeIcon';
import type { Sort, SortKey } from './nodeList';

export interface ItemHandlers {
  onOpen: (node: ApiNode) => void;
  onToggle: (node: ApiNode) => void;
  onMenu: (node: ApiNode, e: MouseEvent<HTMLButtonElement>) => void;
}

interface Props extends ItemHandlers {
  nodes: ApiNode[];
  selected: ReadonlySet<string>;
  focusId: string | null;
  showPath: boolean;
  inTrash: boolean;
  sort: Sort;
  onSort: (key: SortKey) => void;
  onToggleAll: () => void;
}

const arrow = (sort: Sort, key: SortKey) => (sort.key === key ? (sort.dir === 1 ? ' ↑' : ' ↓') : '');

export function FileTable({ nodes, selected, focusId, showPath, inTrash, sort, onSort, onToggleAll, onOpen, onToggle, onMenu }: Props) {
  const allChecked = nodes.length > 0 && nodes.every((n) => selected.has(n.id));
  return (
    <div className="table-wrap">
      <table className="ftable">
        <thead>
          <tr>
            <th scope="col" className="ftable__check">
              <input type="checkbox" checked={allChecked} onChange={onToggleAll} aria-label="Select all" />
            </th>
            <th scope="col">
              <button type="button" className="ftable__sort" onClick={() => onSort('name')}>
                Name{arrow(sort, 'name')}
              </button>
            </th>
            <th scope="col" className="ftable__num">
              <button type="button" className="ftable__sort" onClick={() => onSort('size')}>
                Size{arrow(sort, 'size')}
              </button>
            </th>
            <th scope="col">Chunks</th>
            <th scope="col">
              <button type="button" className="ftable__sort" onClick={() => onSort('date')}>
                Modified{arrow(sort, 'date')}
              </button>
            </th>
            <th scope="col">Status</th>
            <th scope="col">
              <span className="sr-only">Actions</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {nodes.map((n) => {
            const status = statusOf(n, inTrash);
            const cls = [selected.has(n.id) ? 'is-selected' : '', focusId === n.id ? 'is-focused' : ''].join(' ').trim();
            return (
              <tr key={n.id} className={cls} data-row>
                <td className="ftable__check">
                  <input type="checkbox" checked={selected.has(n.id)} onChange={() => onToggle(n)} aria-label={`Select ${n.name}`} />
                </td>
                <td>
                  <div className="ftable__name">
                    <NodeIcon node={n} />
                    <div className="ftable__namecol">
                      <button type="button" className="ftable__open" onClick={() => onOpen(n)}>
                        {n.name}
                      </button>
                      {showPath && n.path && <span className="ftable__path">{n.path}</span>}
                    </div>
                  </div>
                </td>
                <td className="ftable__num mono">{formatBytes(n.size)}</td>
                <td>
                  <div className="ftable__chunks">
                    <ChunkStrip node={n} />
                    <span className="mono">{n.chunkCount}</span>
                  </div>
                </td>
                <td className="ftable__muted">{n.kind === 'folder' ? '—' : formatWhen(n.updatedAt)}</td>
                <td>
                  <span className={`chip chip--${status.tone}`}>
                    <span className="chip__dot" />
                    {status.label}
                  </span>
                </td>
                <td className="ftable__actions">
                  <button type="button" className="icon-btn" aria-label={`More actions for ${n.name}`} onClick={(e) => onMenu(n, e)}>
                    <Icon name="more" />
                  </button>
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
