import type { ApiNode } from '../../api/client';
import { formatBytes } from '../../shared/format';
import { kindOf } from '../../shared/kinds';
import { contentUrl } from '../../api/client';
import { Icon } from '../../shared/ui/Icon';
import type { ItemHandlers } from './FileTable';
import { ChunkStrip, NodeIcon } from './NodeIcon';

interface Props extends ItemHandlers {
  nodes: ApiNode[];
  selected: ReadonlySet<string>;
}

export function FileGrid({ nodes, selected, onOpen, onToggle, onMenu }: Props) {
  return (
    <div className="fgrid">
      {nodes.map((n) => (
        <div key={n.id} className="fgrid__cell" data-row>
          <button type="button" className={`fcard${selected.has(n.id) ? ' is-selected' : ''}`} onClick={() => onOpen(n)}>
            <span className="fcard__thumb">
              {kindOf(n) === 'image' && n.status === 'ready' ? (
                <img src={contentUrl(n.id, true)} alt="" loading="lazy" />
              ) : (
                <NodeIcon node={n} size={64} />
              )}
            </span>
            <ChunkStrip node={n} segments={14} />
            <span className="fcard__name">{n.name}</span>
            <span className="fcard__meta">
              {formatBytes(n.size)} · {n.chunkCount} {n.chunkCount === 1 ? 'chunk' : 'chunks'}
            </span>
          </button>
          <input
            className="fcard__check"
            type="checkbox"
            checked={selected.has(n.id)}
            onChange={() => onToggle(n)}
            aria-label={`Select ${n.name}`}
          />
          <button type="button" className="icon-btn fcard__more" aria-label={`More actions for ${n.name}`} onClick={(e) => onMenu(n, e)}>
            <Icon name="more" />
          </button>
        </div>
      ))}
    </div>
  );
}
