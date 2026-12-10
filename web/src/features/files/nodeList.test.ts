import { describe, expect, it } from 'vitest';
import { node } from '../../test/fixtures';
import { filterNodes, nextSort, sortNodes, summarize, toggleId, uniqueName } from './nodeList';

const folder = node({ id: 'f', name: 'zeta', kind: 'folder', size: 5 });
const a = node({ id: 'a', name: 'a.png', size: 300, updatedAt: '2026-12-03T00:00:00Z', chunkCount: 2 });
const b = node({ id: 'b', name: 'B.mp4', size: 100, updatedAt: '2026-12-01T00:00:00Z', chunkCount: 5 });
const c = node({ id: 'c', name: 'file10.txt', size: 200, updatedAt: '2026-12-02T00:00:00Z' });
const d = node({ id: 'd', name: 'file9.txt', size: 200, updatedAt: '2026-12-02T00:00:00Z' });

describe('sortNodes', () => {
  it('keeps folders first and sorts names naturally, case-insensitively', () => {
    expect(sortNodes([c, b, folder, d, a], { key: 'name', dir: 1 }).map((n) => n.id)).toEqual(['f', 'a', 'b', 'd', 'c']);
  });
  it('sorts by size and date, both directions, ties by name', () => {
    expect(sortNodes([a, b, c, d], { key: 'size', dir: 1 }).map((n) => n.id)).toEqual(['b', 'd', 'c', 'a']);
    expect(sortNodes([a, b, c], { key: 'date', dir: -1 }).map((n) => n.id)).toEqual(['a', 'c', 'b']);
  });
  it('does not mutate its input', () => {
    const list = [b, a];
    sortNodes(list, { key: 'name', dir: 1 });
    expect(list).toEqual([b, a]);
  });
});

it('nextSort flips direction on the same key and picks a sensible default on a new one', () => {
  expect(nextSort({ key: 'name', dir: 1 }, 'name')).toEqual({ key: 'name', dir: -1 });
  expect(nextSort({ key: 'name', dir: 1 }, 'size')).toEqual({ key: 'size', dir: -1 });
});

it('filters by kind', () => {
  expect(filterNodes([folder, a, b, c], 'image').map((n) => n.id)).toEqual(['a']);
  expect(filterNodes([folder, a], 'folder').map((n) => n.id)).toEqual(['f']);
  expect(filterNodes([folder, a], 'all')).toHaveLength(2);
});

it('summarizes bytes and chunks', () => {
  expect(summarize([a, b])).toEqual({ bytes: 400, chunks: 7 });
});

it('toggles ids immutably', () => {
  const s = new Set(['a']);
  expect([...toggleId(s, 'b')]).toEqual(['a', 'b']);
  expect([...toggleId(s, 'a')]).toEqual([]);
  expect([...s]).toEqual(['a']);
});

it('finds a free name', () => {
  expect(uniqueName('New folder', ['x'])).toBe('New folder');
  expect(uniqueName('New folder', ['new folder', 'New folder 2'])).toBe('New folder 3');
});
