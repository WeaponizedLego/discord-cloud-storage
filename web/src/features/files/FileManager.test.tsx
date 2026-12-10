import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { beforeEach, describe, expect, it } from 'vitest';
import type { ApiListing, ApiNode } from '../../api/client';
import { listing, node } from '../../test/fixtures';
import { renderAt } from '../../test/render';
import { server } from '../../test/server';

describe('file manager', () => {
  let files: ApiNode[];
  let trashed: string[];
  let restored: string[];

  beforeEach(() => {
    files = [
      node({ id: 'd1', name: 'Projects', kind: 'folder', size: 5_000_000, chunkCount: 1 }),
      node({ id: 'n1', name: 'notes.md', size: 4_000 }),
      node({ id: 'n2', name: 'song.flac', size: 41_700_000, chunkCount: 3, shared: true }),
      node({ id: 'n3', name: 'footage.mov', size: 1_310_000_000, chunkCount: 84, status: 'damaged', missingChunks: [37] }),
    ];
    trashed = [];
    restored = [];
    server.use(
      http.get<{ guildId: string }, never, ApiListing>('/api/guilds/:guildId/nodes', () =>
        HttpResponse.json(listing(files.filter((f) => !trashed.includes(f.id) || restored.includes(f.id)))),
      ),
      http.delete<{ nodeId: string }>('/api/nodes/:nodeId', ({ params }) => {
        trashed.push(params.nodeId);
        return new HttpResponse(null, { status: 204 });
      }),
      http.post<{ nodeId: string }, never, ApiNode>('/api/nodes/:nodeId/restore', ({ params }) => {
        restored.push(params.nodeId);
        const n = files.find((f) => f.id === params.nodeId);
        return n ? HttpResponse.json(n) : new HttpResponse(null, { status: 404 });
      }),
    );
  });

  it('lists the folder with sizes, chunk counts and status', async () => {
    renderAt('/g/g1');
    const row = (await screen.findByRole('button', { name: 'song.flac' })).closest('tr');
    expect(row).not.toBeNull();
    const cells = within(row as HTMLElement);
    expect(cells.getByText('41.7 MB')).toBeInTheDocument();
    expect(cells.getByText('3')).toBeInTheDocument();
    expect(cells.getByText('Shared')).toBeInTheDocument();
    expect(screen.getByText('1 chunk missing')).toBeInTheDocument();
    // Folders come first.
    const names = screen.getAllByRole('button', { name: /\.(md|flac|mov)$|^Projects$/ }).map((b) => b.textContent);
    expect(names[0]).toBe('Projects');
    expect(screen.getByRole('heading', { level: 1, name: 'Vault' })).toBeInTheDocument();
  });

  it('selects rows, trashes them in bulk and undoes it', async () => {
    const user = userEvent.setup();
    renderAt('/g/g1');
    await user.click(await screen.findByRole('checkbox', { name: 'Select notes.md' }));
    await user.click(screen.getByRole('checkbox', { name: 'Select song.flac' }));

    const bar = screen.getByRole('toolbar', { name: 'Selection actions' });
    expect(within(bar).getByText('2 selected')).toBeInTheDocument();
    expect(within(bar).getByText('41.7 MB · 4 chunks')).toBeInTheDocument();

    await user.click(within(bar).getByRole('button', { name: 'Trash' }));
    await waitFor(() => expect(trashed.sort()).toEqual(['n1', 'n2']));
    expect(await screen.findByText('2 items moved to trash')).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByRole('button', { name: 'notes.md' })).not.toBeInTheDocument());
    expect(screen.queryByRole('toolbar', { name: 'Selection actions' })).not.toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Undo' }));
    await waitFor(() => expect(restored.sort()).toEqual(['n1', 'n2']));
    expect(await screen.findByRole('button', { name: 'notes.md' })).toBeInTheDocument();
  });

  it('select-all toggles every visible row', async () => {
    const user = userEvent.setup();
    renderAt('/g/g1');
    await user.click(await screen.findByRole('checkbox', { name: 'Select all' }));
    expect(screen.getByText('4 selected')).toBeInTheDocument();
    await user.click(screen.getByRole('checkbox', { name: 'Select all' }));
    expect(screen.queryByText('4 selected')).not.toBeInTheDocument();
  });

  it('filters by type', async () => {
    const user = userEvent.setup();
    renderAt('/g/g1');
    await screen.findByRole('button', { name: 'notes.md' });
    await user.click(screen.getByRole('button', { name: 'Audio' }));
    expect(screen.getByRole('button', { name: 'song.flac' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'notes.md' })).not.toBeInTheDocument();
  });

  it('shows the missing-chunk alert for a damaged file', async () => {
    const user = userEvent.setup();
    server.use(http.get('/api/nodes/:nodeId/chunks', () => HttpResponse.json([]), { once: true }));
    renderAt('/g/g1');
    await user.click(await screen.findByRole('button', { name: 'footage.mov' }));
    const alert = await screen.findByRole('alert');
    expect(within(alert).getByText('Chunk 037 is gone')).toBeInTheDocument();
  });
});
