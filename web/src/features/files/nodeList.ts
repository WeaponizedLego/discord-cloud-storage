import type { ApiNode } from '../../api/client';
import { kindOf, type Kind } from '../../shared/kinds';

export type KindFilter = 'all' | Kind;
export type SortKey = 'name' | 'size' | 'date';
export interface Sort {
  key: SortKey;
  dir: 1 | -1;
}

export const FILTERS: { id: KindFilter; label: string }[] = [
  { id: 'all', label: 'All' },
  { id: 'folder', label: 'Folders' },
  { id: 'image', label: 'Images' },
  { id: 'video', label: 'Video' },
  { id: 'audio', label: 'Audio' },
  { id: 'doc', label: 'Docs' },
  { id: 'archive', label: 'Archives' },
];

export function filterNodes(nodes: ApiNode[], filter: KindFilter): ApiNode[] {
  return filter === 'all' ? nodes : nodes.filter((n) => kindOf(n) === filter);
}

/** Folders first, then by the chosen key. Stable for equal keys. */
export function sortNodes(nodes: ApiNode[], sort: Sort): ApiNode[] {
  return [...nodes].sort((a, b) => {
    if (a.kind !== b.kind) return a.kind === 'folder' ? -1 : 1;
    let cmp = 0;
    if (sort.key === 'size') cmp = a.size - b.size;
    else if (sort.key === 'date') cmp = Date.parse(a.updatedAt) - Date.parse(b.updatedAt);
    if (cmp === 0) cmp = a.name.localeCompare(b.name, 'en', { numeric: true, sensitivity: 'base' });
    return cmp * sort.dir;
  });
}

export function nextSort(current: Sort, key: SortKey): Sort {
  return current.key === key ? { key, dir: current.dir === 1 ? -1 : 1 } : { key, dir: key === 'name' ? 1 : -1 };
}

export function summarize(nodes: ApiNode[]): { bytes: number; chunks: number } {
  return nodes.reduce((acc, n) => ({ bytes: acc.bytes + n.size, chunks: acc.chunks + n.chunkCount }), { bytes: 0, chunks: 0 });
}

export function toggleId(selected: ReadonlySet<string>, id: string): Set<string> {
  const next = new Set(selected);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  return next;
}

/** "New folder", or "New folder 2", 3… if taken. */
export function uniqueName(base: string, taken: Iterable<string>): string {
  const names = new Set(Array.from(taken, (n) => n.toLowerCase()));
  if (!names.has(base.toLowerCase())) return base;
  for (let i = 2; ; i++) {
    const candidate = `${base} ${i}`;
    if (!names.has(candidate.toLowerCase())) return candidate;
  }
}
