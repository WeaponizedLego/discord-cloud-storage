import type { ApiNode } from '../../api/client';
import { KIND_COLOR, kindOf } from '../../shared/kinds';
import { Icon } from '../../shared/ui/Icon';

export function NodeIcon({ node, size = 36 }: { node: ApiNode; size?: number }) {
  const kind = kindOf(node);
  const color = KIND_COLOR[kind];
  return (
    <span className="node-icon" style={{ width: size, height: size, background: `color-mix(in srgb, ${color} 15%, transparent)` }}>
      <Icon name={kind} size={Math.round(size * 0.52)} color={color} strokeWidth={1.8} />
    </span>
  );
}

/** Mini bar of chunk segments, coloured by channel; a damaged file shows a pink segment. */
export function ChunkStrip({ node, segments = 10 }: { node: ApiNode; segments?: number }) {
  const count = Math.max(1, Math.min(node.chunkCount, segments));
  const missing = new Set((node.missingChunks ?? []).map((i) => i % count));
  return (
    <span className="chunk-strip" aria-hidden="true">
      {Array.from({ length: count }, (_, i) => (
        <span
          key={i}
          style={{ background: node.chunkCount === 0 ? '#ffffff14' : missing.has(i) ? '#FF3D8B' : ['var(--acc)', '#FF3D8B', '#3DD6FF', '#FFB13D'][i % 4] }}
        />
      ))}
    </span>
  );
}

export function statusOf(node: ApiNode, inTrash: boolean): { label: string; tone: 'ok' | 'shared' | 'bad' | 'muted' } {
  if (inTrash) return { label: 'In trash', tone: 'muted' };
  if (node.status === 'damaged') {
    const n = node.missingChunks?.length ?? 1;
    return { label: `${n} ${n === 1 ? 'chunk' : 'chunks'} missing`, tone: 'bad' };
  }
  if (node.kind === 'folder') return { label: 'Folder', tone: 'muted' };
  if (node.shared) return { label: 'Shared', tone: 'shared' };
  return { label: 'In Discord', tone: 'ok' };
}
