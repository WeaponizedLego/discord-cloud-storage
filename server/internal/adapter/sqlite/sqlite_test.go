package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/adapter/sqlite"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/backup"
)

var t0 = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

type fixture struct {
	db   *sqlite.DB
	ctx  context.Context
	root domain.Node
}

func setup(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "dcs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	must(t, db.UpsertUser(ctx, domain.User{ID: "u1", Username: "you", CreatedAt: t0}))
	must(t, db.UpsertGuild(ctx, domain.Guild{ID: "g1", Name: "Den", Status: domain.GuildReady, ConnectedBy: "u1", CreatedAt: t0}))
	root := domain.Node{ID: "root", GuildID: "g1", OwnerID: "u1", Name: "Vault", Kind: domain.KindFolder, CreatedAt: t0, UpdatedAt: t0}
	must(t, db.CreateNode(ctx, root))
	return &fixture{db: db, ctx: ctx, root: root}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) folder(t *testing.T, id, name string, parent domain.NodeID) domain.Node {
	t.Helper()
	n := domain.Node{ID: domain.NodeID(id), GuildID: "g1", OwnerID: "u1", ParentID: &parent, Name: name, Kind: domain.KindFolder, CreatedAt: t0, UpdatedAt: t0}
	must(t, f.db.CreateNode(f.ctx, n))
	return n
}

func (f *fixture) file(t *testing.T, id, name string, parent domain.NodeID, size int64, chunks int) domain.Node {
	t.Helper()
	n := domain.Node{ID: domain.NodeID(id), GuildID: "g1", OwnerID: "u1", ParentID: &parent, Name: name, Kind: domain.KindFile,
		Size: size, ChunkCount: chunks, WrappedKey: []byte("k"), CreatedAt: t0, UpdatedAt: t0}
	cs := make([]domain.Chunk, chunks)
	for i := range cs {
		cs[i] = domain.Chunk{Index: i, Size: size / int64(chunks), Ref: domain.ChunkRef{ChannelID: "c1", MessageID: domain.MessageID(id + "-m" + string(rune('0'+i)))}}
	}
	must(t, f.db.CreateFile(f.ctx, n, cs))
	return n
}

func TestOpenIsIdempotent(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "dcs.db")
	for range 2 {
		db, err := sqlite.Open(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		must(t, db.Close())
	}
}

func TestNodeTree(t *testing.T) {
	t.Parallel()
	f := setup(t)
	docs := f.folder(t, "docs", "Docs", f.root.ID)
	f.file(t, "a", "a.txt", docs.ID, 100, 1)
	f.file(t, "b", "b.bin", f.root.ID, 40<<20, 3)

	root, err := f.db.RootFolder(f.ctx, "g1", "u1")
	if err != nil || root.ID != "root" {
		t.Fatalf("RootFolder = %v, %v", root.ID, err)
	}
	kids, err := f.db.Children(f.ctx, f.root.ID)
	must(t, err)
	if len(kids) != 2 || kids[0].Name != "Docs" || kids[1].Name != "b.bin" {
		t.Fatalf("Children = %+v, want folder first", names(kids))
	}
	crumbs, err := f.db.Ancestors(f.ctx, "a")
	must(t, err)
	if len(crumbs) != 3 || crumbs[0].Name != "Vault" || crumbs[2].Name != "a.txt" {
		t.Fatalf("Ancestors = %+v", crumbs)
	}
	bytes, chunks, err := f.db.FolderTotals(f.ctx, f.root.ID)
	must(t, err)
	if bytes != 100+40<<20 || chunks != 4 {
		t.Fatalf("FolderTotals = %d bytes, %d chunks", bytes, chunks)
	}
	stats, err := f.db.GuildStats(f.ctx, "g1")
	must(t, err)
	if stats.Files != 2 || stats.Chunks != 4 {
		t.Fatalf("GuildStats = %+v", stats)
	}
}

func TestNameConflict(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.folder(t, "x", "Same", f.root.ID)
	n := domain.Node{ID: "y", GuildID: "g1", OwnerID: "u1", ParentID: &f.root.ID, Name: "Same", Kind: domain.KindFolder, CreatedAt: t0, UpdatedAt: t0}
	if err := f.db.CreateNode(f.ctx, n); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("CreateNode duplicate = %v, want ErrConflict", err)
	}
	// A second root for the same user and guild is also a conflict.
	r2 := domain.Node{ID: "root2", GuildID: "g1", OwnerID: "u1", Name: "Vault", Kind: domain.KindFolder, CreatedAt: t0, UpdatedAt: t0}
	if err := f.db.CreateNode(f.ctx, r2); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("second root = %v, want ErrConflict", err)
	}
}

func TestTrashRestoreAndPurge(t *testing.T) {
	t.Parallel()
	f := setup(t)
	docs := f.folder(t, "docs", "Docs", f.root.ID)
	f.file(t, "a", "a.txt", docs.ID, 10, 2)
	f.file(t, "keep", "keep.txt", f.root.ID, 10, 1)

	// Trash a.txt alone first, then the folder: they are separate trash events.
	must(t, f.db.TrashSubtree(f.ctx, "a", t0))
	must(t, f.db.TrashSubtree(f.ctx, "docs", t0.Add(time.Minute)))
	trashed, err := f.db.Trashed(f.ctx, "g1", "u1")
	must(t, err)
	if len(trashed) != 2 {
		t.Fatalf("Trashed = %v, want docs and a.txt as separate entries", names(trashed))
	}

	// Restoring the folder must not resurrect a.txt, which was trashed earlier.
	must(t, f.db.RestoreSubtree(f.ctx, "docs"))
	a, err := f.db.GetNode(f.ctx, "a")
	must(t, err)
	if a.TrashedAt == nil {
		t.Fatal("a.txt was restored with its folder although it was trashed separately")
	}

	// A name taken while trashed makes restore conflict.
	must(t, f.db.TrashSubtree(f.ctx, "docs", t0.Add(2*time.Minute)))
	f.folder(t, "docs2", "Docs", f.root.ID)
	if err := f.db.RestoreSubtree(f.ctx, "docs"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("restore over a live name = %v, want ErrConflict", err)
	}

	// Purge everything trashed before the cutoff; chunks go to the GC queue.
	n, err := f.db.PurgeTrash(f.ctx, t0.Add(time.Hour))
	must(t, err)
	if n != 2 {
		t.Fatalf("PurgeTrash removed %d nodes, want 2 (docs and a.txt)", n)
	}
	if _, err := f.db.GetNode(f.ctx, "a"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("purged node still there: %v", err)
	}
	refs, err := f.db.NextGC(f.ctx, 10)
	must(t, err)
	if len(refs) != 2 {
		t.Fatalf("GC queue has %d refs, want a.txt's 2 chunks", len(refs))
	}
	must(t, f.db.FailGC(f.ctx, refs[:1]))
	must(t, f.db.DoneGC(f.ctx, refs))
	refs, err = f.db.NextGC(f.ctx, 10)
	must(t, err)
	if len(refs) != 0 {
		t.Fatalf("GC queue not drained: %v", refs)
	}
	if _, err := f.db.GetNode(f.ctx, "keep"); err != nil {
		t.Fatalf("live file purged: %v", err)
	}
}

func TestSearchEscapesWildcards(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.file(t, "p", "100% legit.txt", f.root.ID, 1, 1)
	f.file(t, "q", "1000 legit.txt", f.root.ID, 1, 1)
	got, err := f.db.Search(f.ctx, "g1", "u1", "0%", 10)
	must(t, err)
	if len(got) != 1 || got[0].ID != "p" {
		t.Fatalf("Search(0%%) = %v, want only the literal match", names(got))
	}
}

func TestChunksAndMissing(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.file(t, "a", "a.bin", f.root.ID, 30, 3)
	must(t, f.db.SetMissing(f.ctx, "a", []int{1}))
	cs, err := f.db.Chunks(f.ctx, "a")
	must(t, err)
	if len(cs) != 3 || !cs[1].Missing || cs[0].Missing {
		t.Fatalf("Chunks = %+v", cs)
	}
	n, err := f.db.GetNode(f.ctx, "a")
	must(t, err)
	if !n.Damaged {
		t.Fatal("node not marked damaged")
	}
	must(t, f.db.SetMissing(f.ctx, "a", nil))
	n, err = f.db.GetNode(f.ctx, "a")
	must(t, err)
	if n.Damaged {
		t.Fatal("node still damaged after repair")
	}
}

func TestShares(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.file(t, "a", "a.bin", f.root.ID, 1, 1)
	must(t, f.db.PutShare(f.ctx, domain.Share{Token: "t1", NodeID: "a", ExpiresAt: t0.Add(time.Hour), CreatedAt: t0}))
	must(t, f.db.PutShare(f.ctx, domain.Share{Token: "t2", NodeID: "a", ExpiresAt: t0.Add(time.Hour), CreatedAt: t0}))
	if _, err := f.db.ShareByToken(f.ctx, "t1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("old share token survived replacement")
	}
	active, err := f.db.ActiveShares(f.ctx, []domain.NodeID{"a", "nope"}, t0)
	must(t, err)
	if !active["a"] || active["nope"] {
		t.Fatalf("ActiveShares = %v", active)
	}
	shared, err := f.db.SharedNodes(f.ctx, "g1", "u1", t0.Add(2*time.Hour))
	must(t, err)
	if len(shared) != 0 {
		t.Fatal("expired share listed")
	}
	must(t, f.db.DeleteShare(f.ctx, "a"))
	if _, err := f.db.ShareByNode(f.ctx, "a"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("share not deleted")
	}
}

func TestAccounts(t *testing.T) {
	t.Parallel()
	f := setup(t)
	must(t, f.db.ReplaceUserGuilds(f.ctx, "u1", []domain.UserGuild{{GuildID: "g1", Name: "Den", CanManage: true}, {GuildID: "g2", Name: "Alpha"}}))
	gs, err := f.db.UserGuilds(f.ctx, "u1")
	must(t, err)
	if len(gs) != 2 || gs[0].Name != "Alpha" || !gs[1].CanManage {
		t.Fatalf("UserGuilds = %+v", gs)
	}
	if _, err := f.db.UserGuild(f.ctx, "u1", "g3"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("UserGuild for a guild the user is not in should be ErrNotFound")
	}
	must(t, f.db.CreateSession(f.ctx, domain.Session{ID: "s1", UserID: "u1", ExpiresAt: t0}))
	must(t, f.db.DeleteExpiredSessions(f.ctx, t0.Add(time.Second)))
	if _, err := f.db.GetSession(f.ctx, "s1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("expired session not deleted")
	}
}

func TestSnapshotIsStableAndScrubbed(t *testing.T) {
	t.Parallel()
	f := setup(t)
	must(t, f.db.CreateSession(f.ctx, domain.Session{ID: "hashed-session", UserID: "u1", ExpiresAt: t0.Add(time.Hour)}))
	a, err := f.db.Snapshot(f.ctx)
	must(t, err)
	must(t, f.db.SaveBackup(f.ctx, backup.Record{GuildID: "g1", IndexMessageID: "m", Digest: "x", CreatedAt: t0}))
	b, err := f.db.Snapshot(f.ctx)
	must(t, err)
	if a.Digest != b.Digest {
		t.Fatal("digest changed although only backup bookkeeping changed")
	}
	f.folder(t, "new", "New", f.root.ID)
	if c, _ := f.db.Snapshot(f.ctx); c.Digest == a.Digest {
		t.Fatal("digest did not change when the data did")
	}
	path := filepath.Join(t.TempDir(), "snap.db")
	must(t, os.WriteFile(path, a.Data, 0o600))
	snap, err := sql.Open("sqlite", "file:"+path)
	must(t, err)
	defer snap.Close()
	var sessions, nodes, backups int
	must(t, snap.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&sessions))
	must(t, snap.QueryRow(`SELECT COUNT(*) FROM nodes`).Scan(&nodes))
	must(t, snap.QueryRow(`SELECT COUNT(*) FROM backups`).Scan(&backups))
	if sessions != 1 || nodes != 1 || backups != 0 {
		t.Fatalf("snapshot has %d sessions, %d nodes, %d backups; want 1, 1, 0", sessions, nodes, backups)
	}
}

func names(ns []domain.Node) []string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = n.Name
	}
	return out
}

func TestUploadSessions(t *testing.T) {
	t.Parallel()
	f := setup(t)
	u := domain.Upload{ID: "up1", GuildID: "g1", OwnerID: "u1", ParentID: f.root.ID, Name: "big.bin", Size: 25, ChunkSize: 10, ChunkCount: 3, WrappedKey: []byte("k"), CreatedAt: t0}
	must(t, f.db.CreateUpload(f.ctx, u))
	if got, err := f.db.GetUpload(f.ctx, "up1"); err != nil || got.ChunkCount != 3 || got.ChunkLen(2) != 5 {
		t.Fatalf("GetUpload = %+v, %v", got, err)
	}
	put := func(i int, msg string) {
		t.Helper()
		must(t, f.db.PutUploadChunk(f.ctx, domain.Chunk{NodeID: "up1", Index: i, Size: u.ChunkLen(i), Ref: domain.ChunkRef{ChannelID: "c", MessageID: domain.MessageID(msg)}}))
	}
	put(2, "m2")
	put(0, "m0-first")
	put(0, "m0-retry") // a retry replaces the chunk and queues the old message
	put(1, "m1")
	if gc, _ := f.db.NextGC(f.ctx, 10); len(gc) != 1 || gc[0].MessageID != "m0-first" {
		t.Fatalf("GC queue after a retried chunk = %v", gc)
	}
	cs, err := f.db.UploadChunks(f.ctx, "up1")
	if err != nil || len(cs) != 3 || cs[0].Ref.MessageID != "m0-retry" {
		t.Fatalf("UploadChunks = %+v, %v", cs, err)
	}

	n := domain.Node{ID: "up1", GuildID: "g1", OwnerID: "u1", ParentID: &f.root.ID, Name: "big.bin", Kind: domain.KindFile, Size: 25, ChunkCount: 3, WrappedKey: []byte("k"), CreatedAt: t0, UpdatedAt: t0}
	must(t, f.db.CompleteUpload(f.ctx, n))
	if _, err := f.db.GetUpload(f.ctx, "up1"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("session still exists after completion")
	}
	if chunks, _ := f.db.Chunks(f.ctx, "up1"); len(chunks) != 3 {
		t.Fatalf("file has %d chunks, want 3", len(chunks))
	}
}

func TestStaleAndAbortedUploadsAreCleanedUp(t *testing.T) {
	t.Parallel()
	f := setup(t)
	for i, id := range []string{"old", "new", "gone"} {
		u := domain.Upload{ID: domain.NodeID(id), GuildID: "g1", OwnerID: "u1", ParentID: f.root.ID, Name: id, Size: 1, ChunkSize: 10, ChunkCount: 1, WrappedKey: []byte("k"), CreatedAt: t0.Add(time.Duration(i) * time.Hour)}
		must(t, f.db.CreateUpload(f.ctx, u))
		must(t, f.db.PutUploadChunk(f.ctx, domain.Chunk{NodeID: u.ID, Index: 0, Size: 1, Ref: domain.ChunkRef{ChannelID: "c", MessageID: domain.MessageID(id + "-m")}}))
	}
	must(t, f.db.DeleteUpload(f.ctx, "gone"))
	n, err := f.db.PurgeStaleUploads(f.ctx, t0.Add(30*time.Minute))
	if err != nil || n != 1 {
		t.Fatalf("PurgeStaleUploads = %d, %v", n, err)
	}
	if _, err := f.db.GetUpload(f.ctx, "new"); err != nil {
		t.Fatal("a fresh upload was purged")
	}
	if gc, _ := f.db.NextGC(f.ctx, 10); len(gc) != 2 {
		t.Fatalf("GC queue = %v, want the aborted and the stale upload's chunks", gc)
	}
}

func TestDigestSurvivesARestore(t *testing.T) {
	t.Parallel()
	f := setup(t)
	f.file(t, "a", "a.bin", f.root.ID, 10, 1)
	snap, err := f.db.Snapshot(f.ctx)
	must(t, err)
	// Write the snapshot out and open it as a new database, as a restore does.
	path := filepath.Join(t.TempDir(), "restored.db")
	must(t, os.WriteFile(path, snap.Data, 0o600))
	restored, err := sqlite.Open(f.ctx, path)
	must(t, err)
	defer restored.Close()
	must(t, restored.SaveBackup(f.ctx, backup.Record{GuildID: "g1", IndexMessageID: "m", Digest: snap.Digest, CreatedAt: t0}))
	again, err := restored.Snapshot(f.ctx)
	must(t, err)
	if again.Digest != snap.Digest {
		t.Fatal("a restored database looks changed although its data is identical")
	}
}
