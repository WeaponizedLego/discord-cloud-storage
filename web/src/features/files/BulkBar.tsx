import { formatBytes } from '../../shared/format';
import { Icon } from '../../shared/ui/Icon';

interface Props {
  count: number;
  bytes: number;
  chunks: number;
  inTrash: boolean;
  onDownload: () => void;
  onMove: () => void;
  onShare: () => void;
  onTrash: () => void;
  onRestore: () => void;
  onClear: () => void;
}

export function BulkBar({ count, bytes, chunks, inTrash, onDownload, onMove, onShare, onTrash, onRestore, onClear }: Props) {
  return (
    <div className="bulk" role="toolbar" aria-label="Selection actions">
      <span className="bulk__count">{count} selected</span>
      <span className="bulk__info mono">
        {formatBytes(bytes)} · {chunks} chunks
      </span>
      <span className="bulk__spacer" />
      {inTrash ? (
        <button type="button" className="bulk__btn bulk__btn--solid" onClick={onRestore}>
          Restore
        </button>
      ) : (
        <>
          <button type="button" className="bulk__btn bulk__btn--solid" onClick={onDownload}>
            Download
          </button>
          <button type="button" className="bulk__btn" onClick={onMove}>
            Move to…
          </button>
          <button type="button" className="bulk__btn" onClick={onShare}>
            Share
          </button>
          <button type="button" className="bulk__btn" onClick={onTrash}>
            Trash
          </button>
        </>
      )}
      <button type="button" className="bulk__x" aria-label="Clear selection" onClick={onClear}>
        <Icon name="close" size={16} strokeWidth={2.4} />
      </button>
    </div>
  );
}
