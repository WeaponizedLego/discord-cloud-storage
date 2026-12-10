import { useEffect, useRef, useState } from 'react';
import { FolderTree } from './FolderTree';

interface Props {
  guildId: string;
  count: number;
  movingIds: ReadonlySet<string>;
  onMove: (folderId: string, folderName: string) => void;
  onClose: () => void;
}

export function MoveDialog({ guildId, count, movingIds, onMove, onClose }: Props) {
  const [target, setTarget] = useState<{ id: string; name: string } | null>(null);
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    ref.current?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  return (
    <div className="modal">
      <button type="button" className="modal__scrim" aria-label="Cancel move" onClick={onClose} />
      <div ref={ref} tabIndex={-1} className="modal__card" role="dialog" aria-modal="true" aria-labelledby="move-title">
        <h2 id="move-title">
          Move {count} {count === 1 ? 'item' : 'items'}
        </h2>
        <p className="modal__lede">Only the metadata moves. The chunks stay put in Discord, so this is instant.</p>
        <div className="modal__tree">
          <FolderTree
            guildId={guildId}
            activeId={target?.id ?? null}
            openPath={new Set()}
            disabledIds={movingIds}
            onPick={(f) => setTarget({ id: f.id, name: f.name })}
          />
        </div>
        <div className="modal__actions">
          <button type="button" className="btn" onClick={onClose}>
            Cancel
          </button>
          <button type="button" className="btn btn--primary" disabled={!target} onClick={() => target && onMove(target.id, target.name)}>
            {target ? `Move to ${target.name}` : 'Pick a folder'}
          </button>
        </div>
      </div>
    </div>
  );
}
