package files_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"testing"
	"testing/iotest"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit"
)

func ptr[T any](v T) *T { return &v }

func TestUploadDownloadRoundTrip(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 1000, Concurrency: 3})
	data := testkit.Random(5500)
	e := w.Upload("holiday.mp4", data)

	if e.Size != 5500 || e.ChunkCount != 6 || e.Mime != "video/mp4" || e.Path != "Vault" {
		t.Fatalf("entry = size %d, chunks %d, mime %q, path %q", e.Size, e.ChunkCount, e.Mime, e.Path)
	}
	got, err := w.Download(testkit.Alice, e.ID)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("download differs (err %v)", err)
	}
}

func TestChunksAreEncryptedAndSpreadAcrossChannels(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 100})
	data := bytes.Repeat([]byte("A"), 600)
	e := w.Upload("plain.txt", data)

	infos, err := w.Files.Chunks(w.Ctx, testkit.Alice, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	perChannel := map[string]int{}
	for i, c := range infos {
		perChannel[c.ChannelName]++
		stored, err := w.Blobs.Get(w.Ctx, c.Ref)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(stored, []byte("AAAAAAAA")) {
			t.Fatalf("chunk %d is stored in plaintext", i)
		}
	}
	if len(perChannel) != 3 || perChannel["shard-00"] != 2 {
		t.Fatalf("chunks per channel = %v, want 2 in each of 3", perChannel)
	}
}

func TestRangesMatchTheOriginal(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 64})
	data := testkit.Random(1000)
	e := w.Upload("r.bin", data)
	n, err := w.Files.OpenFile(w.Ctx, testkit.Alice, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 200 {
		from := rng.Int64N(1000)
		to := from + rng.Int64N(1000-from)
		var buf bytes.Buffer
		if err := w.Files.WriteRange(w.Ctx, n, from, to, &buf); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(buf.Bytes(), data[from:to+1]) {
			t.Fatalf("bytes %d-%d differ", from, to)
		}
	}
	if err := w.Files.WriteRange(w.Ctx, n, 10, 1000, io.Discard); !errors.Is(err, domain.ErrRangeNotSatisfiable) {
		t.Fatalf("range past the end = %v, want ErrRangeNotSatisfiable", err)
	}
}

func TestEmptyFile(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{})
	e := w.Upload("empty.txt", nil)
	if e.Size != 0 || e.ChunkCount != 1 {
		t.Fatalf("empty file: size %d, chunks %d", e.Size, e.ChunkCount)
	}
	if got, err := w.Download(testkit.Alice, e.ID); err != nil || len(got) != 0 {
		t.Fatalf("download = %d bytes, %v", len(got), err)
	}
}

func TestDuplicateNamesGetSuffixes(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{})
	names := []string{}
	for range 3 {
		names = append(names, w.Upload("notes.md", []byte("x")).Name)
	}
	names = append(names, w.Upload(".env", []byte("x")).Name, w.Upload(".env", []byte("y")).Name)
	want := []string{"notes.md", "notes (1).md", "notes (2).md", ".env", ".env (1)"}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("names = %v, want %v", names, want)
		}
	}
}

func TestFailedUploadLeavesNoFileAndQueuesCleanup(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 100, Concurrency: 1})
	w.Blobs.FailPutAfter = 3
	_, err := w.Files.Upload(w.Ctx, testkit.Alice, testkit.Guild, nil, "big.bin", bytes.NewReader(testkit.Random(1000)))
	if !errors.Is(err, domain.ErrUpstream) {
		t.Fatalf("Upload = %v, want ErrUpstream", err)
	}
	l, err := w.Files.List(w.Ctx, testkit.Alice, testkit.Guild, nil)
	if err != nil || len(l.Children) != 0 {
		t.Fatalf("listing after failure = %d entries, %v", len(l.Children), err)
	}
	queued, err := w.DB.NextGC(w.Ctx, 100)
	if err != nil || len(queued) != 3 {
		t.Fatalf("GC queue = %d refs, %v; want the 3 posted chunks", len(queued), err)
	}
}

func TestBrokenRequestBodyAbortsUpload(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 100})
	body := io.MultiReader(bytes.NewReader(testkit.Random(250)), iotest.ErrReader(errors.New("client went away")))
	if _, err := w.Files.Upload(w.Ctx, testkit.Alice, testkit.Guild, nil, "half.bin", body); err == nil {
		t.Fatal("upload with a broken body succeeded")
	}
	// However far the upload got, every posted chunk must be queued for deletion.
	queued, err := w.DB.NextGC(w.Ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	posted := w.Blobs.Refs()
	if len(posted) == 0 || len(queued) != len(posted) {
		t.Fatalf("posted %d chunks but queued %d for cleanup", len(posted), len(queued))
	}
}

func TestMissingChunkIsDetected(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 100})
	e := w.Upload("victim.bin", testkit.Random(350))
	infos, err := w.Files.Chunks(w.Ctx, testkit.Alice, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Blobs.Remove(infos[2].Ref) // a server admin deleted a message

	if _, err := w.Download(testkit.Alice, e.ID); !errors.Is(err, domain.ErrUpstream) {
		t.Fatalf("download with a missing chunk = %v, want ErrUpstream", err)
	}
	got, err := w.Files.Get(w.Ctx, testkit.Alice, e.ID)
	if err != nil || !got.Damaged || len(got.Missing) != 1 || got.Missing[0] != 2 {
		t.Fatalf("after download: damaged %v, missing %v, err %v", got.Damaged, got.Missing, err)
	}
	res, err := w.Files.Verify(w.Ctx, testkit.Alice, e.ID)
	if err != nil || res.Total != 4 || len(res.Missing) != 1 {
		t.Fatalf("Verify = %+v, %v", res, err)
	}
}

func TestCorruptChunkFailsIntegrity(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 100})
	e := w.Upload("x.bin", testkit.Random(150))
	infos, _ := w.Files.Chunks(w.Ctx, testkit.Alice, e.ID)
	w.Blobs.Corrupt(infos[1].Ref)
	if _, err := w.Download(testkit.Alice, e.ID); !errors.Is(err, domain.ErrUpstream) {
		t.Fatalf("download of a corrupted chunk = %v, want ErrUpstream", err)
	}
}

func TestUsersOnlySeeTheirOwnFiles(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{})
	e := w.Upload("alice.txt", []byte("private"))

	if _, err := w.Files.Get(w.Ctx, testkit.Bob, e.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Bob reading Alice's file = %v, want ErrNotFound", err)
	}
	if _, err := w.Download(testkit.Bob, e.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Bob downloading Alice's file = %v, want ErrNotFound", err)
	}
	bobRoot, err := w.Files.List(w.Ctx, testkit.Bob, testkit.Guild, nil)
	if err != nil || len(bobRoot.Children) != 0 {
		t.Fatalf("Bob's root = %d entries, %v", len(bobRoot.Children), err)
	}
	if _, err := w.Files.List(w.Ctx, testkit.Mallory, testkit.Guild, nil); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("non-member listing = %v, want ErrForbidden", err)
	}
}

func TestFolderOperations(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{})
	ctx, alice, g := w.Ctx, testkit.Alice, testkit.Guild

	projects, err := w.Files.CreateFolder(ctx, alice, g, nil, "Projects")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Files.CreateFolder(ctx, alice, g, nil, "Projects"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate folder = %v, want ErrConflict", err)
	}
	if _, err := w.Files.CreateFolder(ctx, alice, g, nil, "a/b"); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("slash in name = %v, want ErrInvalid", err)
	}
	inner, err := w.Files.CreateFolder(ctx, alice, g, &projects.ID, "shardbox")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Files.Update(ctx, alice, projects.ID, nil, &inner.ID); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("moving a folder into its child = %v, want ErrInvalid", err)
	}
	doc, err := w.Files.Upload(ctx, alice, g, &inner.ID, "spec.md", bytes.NewReader([]byte("# spec")))
	if err != nil {
		t.Fatal(err)
	}
	listing, err := w.Files.List(ctx, alice, g, &inner.ID)
	if err != nil || len(listing.Crumbs) != 3 || listing.Crumbs[1].Name != "Projects" || len(listing.Children) != 1 {
		t.Fatalf("listing = crumbs %v, %d children, %v", listing.Crumbs, len(listing.Children), err)
	}
	root, _ := w.Files.List(ctx, alice, g, nil)
	if root.Children[0].Size != 6 || root.Children[0].ChunkCount != 1 {
		t.Fatalf("folder totals = %d bytes, %d chunks", root.Children[0].Size, root.Children[0].ChunkCount)
	}

	moved, err := w.Files.Update(ctx, alice, doc.ID, ptr("README.md"), &projects.ID)
	if err != nil || moved.Name != "README.md" || *moved.ParentID != projects.ID {
		t.Fatalf("rename+move = %+v, %v", moved.Node, err)
	}
	if _, err := w.Files.Update(ctx, alice, root.Folder.ID, ptr("Mine"), nil); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("renaming the root = %v, want ErrInvalid", err)
	}
	hits, err := w.Files.Search(ctx, alice, g, "readme")
	if err != nil || len(hits) != 1 || hits[0].Path != "Vault / Projects" {
		t.Fatalf("search = %+v, %v", hits, err)
	}
}

func TestTrashAndRestore(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{})
	ctx, alice, g := w.Ctx, testkit.Alice, testkit.Guild
	folder, _ := w.Files.CreateFolder(ctx, alice, g, nil, "Old")
	f, err := w.Files.Upload(ctx, alice, g, &folder.ID, "report.pdf", bytes.NewReader([]byte("pdf")))
	if err != nil {
		t.Fatal(err)
	}

	if err := w.Files.Delete(ctx, alice, folder.ID); err != nil {
		t.Fatal(err)
	}
	trash, _ := w.Files.Trash(ctx, alice, g)
	if len(trash) != 1 || trash[0].ID != folder.ID {
		t.Fatalf("trash = %v, want only the folder", trash)
	}
	if _, err := w.Download(alice, f.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("downloading a trashed file = %v, want ErrNotFound", err)
	}

	// Restore the file alone while its folder stays trashed, with its name taken in the root.
	w.Upload("report.pdf", []byte("newer"))
	restored, err := w.Files.Restore(ctx, alice, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Name != "report (1).pdf" || restored.Path != "Vault" {
		t.Fatalf("restored as %q in %q, want report (1).pdf in Vault", restored.Name, restored.Path)
	}
	if got, err := w.Download(alice, f.ID); err != nil || string(got) != "pdf" {
		t.Fatalf("restored content = %q, %v", got, err)
	}
}

func TestShares(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{})
	ctx := w.Ctx
	e := w.Upload("photo.jpg", []byte("jpeg"))

	link, err := w.Files.CreateShare(ctx, testkit.Alice, e.ID, 2)
	if err != nil || link.URL != "http://shardbox.test/s/"+link.Token {
		t.Fatalf("CreateShare = %+v, %v", link, err)
	}
	n, _, err := w.Files.ResolveShare(ctx, link.Token)
	if err != nil || n.ID != e.ID {
		t.Fatalf("ResolveShare = %v, %v", n.ID, err)
	}
	if shared, _ := w.Files.Shared(ctx, testkit.Alice, testkit.Guild); len(shared) != 1 || !shared[0].Shared {
		t.Fatalf("Shared listing = %+v", shared)
	}
	if _, err := w.Files.CreateShare(ctx, testkit.Bob, e.ID, 1); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Bob sharing Alice's file = %v, want ErrNotFound", err)
	}
	if _, err := w.Files.CreateShare(ctx, testkit.Alice, e.ID, 9999); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("overlong share = %v, want ErrInvalid", err)
	}

	w.Clock.Advance(3 * time.Hour)
	if _, _, err := w.Files.ResolveShare(ctx, link.Token); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expired share = %v, want ErrNotFound", err)
	}
	link, _ = w.Files.CreateShare(ctx, testkit.Alice, e.ID, 1)
	if err := w.Files.Delete(ctx, testkit.Alice, e.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.Files.ResolveShare(ctx, link.Token); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("share of a trashed file = %v, want ErrNotFound", err)
	}
}

func TestCancelledDownloadStops(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 10})
	e := w.Upload("long.bin", testkit.Random(500))
	n, _ := w.Files.OpenFile(w.Ctx, testkit.Alice, e.ID)
	ctx, cancel := context.WithCancel(w.Ctx)
	cancel()
	if err := w.Files.WriteRange(ctx, n, 0, n.Size-1, io.Discard); err == nil {
		t.Fatal("download with a cancelled context succeeded")
	}
}
