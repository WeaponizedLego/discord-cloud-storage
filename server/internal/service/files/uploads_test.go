package files_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/files"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit"
)

// put sends chunk i of data for session s.
func put(t *testing.T, w *testkit.World, s files.UploadSession, data []byte, i int) files.ChunkReceipt {
	t.Helper()
	lo := int64(i) * int64(s.ChunkSize)
	hi := lo + s.ChunkLen(i)
	r, err := w.Files.PutChunk(w.Ctx, testkit.Alice, s.ID, i, bytes.NewReader(data[lo:hi]))
	if err != nil {
		t.Fatalf("put chunk %d: %v", i, err)
	}
	return r
}

func TestUploadSessionRoundTrip(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 100})
	data := testkit.Random(250)
	s, err := w.Files.StartUpload(w.Ctx, testkit.Alice, testkit.Guild, nil, "clip.mp4", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if s.ChunkCount != 3 || s.ChunkSize != 100 || len(s.Received) != 0 {
		t.Fatalf("session = %+v", s)
	}
	// Out of order, with one retry.
	for _, i := range []int{2, 0, 1, 0} {
		r := put(t, w, s, data, i)
		if r.Index != i || r.ChannelName == "" {
			t.Fatalf("receipt = %+v", r)
		}
	}
	resumed, err := w.Files.GetUpload(w.Ctx, testkit.Alice, s.ID)
	if err != nil || len(resumed.Received) != 3 {
		t.Fatalf("GetUpload = %+v, %v", resumed.Received, err)
	}
	e, err := w.Files.CompleteUpload(w.Ctx, testkit.Alice, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != s.ID || e.Size != 250 || e.ChunkCount != 3 || e.Mime != "video/mp4" {
		t.Fatalf("file = %+v", e.Node)
	}
	got, err := w.Download(testkit.Alice, e.ID)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("download differs (err %v)", err)
	}
	// The retried chunk's first message is queued for deletion, nothing else.
	if gc, _ := w.DB.NextGC(w.Ctx, 10); len(gc) != 1 {
		t.Fatalf("GC queue = %d, want the replaced chunk only", len(gc))
	}
	if _, err := w.Files.GetUpload(w.Ctx, testkit.Alice, s.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("session still open after completion")
	}
}

func TestUploadChunksMustBeExact(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 100})
	s, err := w.Files.StartUpload(w.Ctx, testkit.Alice, testkit.Guild, nil, "x.bin", 150)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		index int
		size  int
	}{
		{0, 99},  // short
		{0, 101}, // long
		{1, 100}, // last chunk is 50 bytes
		{2, 10},  // out of range
		{-1, 10}, // out of range
	}
	for _, c := range cases {
		if _, err := w.Files.PutChunk(w.Ctx, testkit.Alice, s.ID, c.index, bytes.NewReader(make([]byte, c.size))); !errors.Is(err, domain.ErrInvalid) {
			t.Errorf("chunk %d with %d bytes = %v, want ErrInvalid", c.index, c.size, err)
		}
	}
	if w.Blobs.Len() != 0 {
		t.Fatal("a rejected chunk was posted to Discord")
	}
	if _, err := w.Files.CompleteUpload(w.Ctx, testkit.Alice, s.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("completing without chunks = %v, want ErrConflict", err)
	}
}

func TestEmptyFileUploadSession(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{})
	s, err := w.Files.StartUpload(w.Ctx, testkit.Alice, testkit.Guild, nil, "empty.txt", 0)
	if err != nil || s.ChunkCount != 1 {
		t.Fatalf("session = %+v, %v", s, err)
	}
	put(t, w, s, nil, 0)
	if e, err := w.Files.CompleteUpload(w.Ctx, testkit.Alice, s.ID); err != nil || e.Size != 0 {
		t.Fatalf("complete = %+v, %v", e.Node, err)
	}
}

func TestUploadSessionsArePrivateAndExpire(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 100})
	s, err := w.Files.StartUpload(w.Ctx, testkit.Alice, testkit.Guild, nil, "x.bin", 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Files.PutChunk(w.Ctx, testkit.Bob, s.ID, 0, bytes.NewReader(make([]byte, 10))); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Bob writing into Alice's upload = %v, want ErrNotFound", err)
	}
	if _, err := w.Files.StartUpload(w.Ctx, testkit.Mallory, testkit.Guild, nil, "x.bin", 10); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("non-member starting an upload = %v, want ErrForbidden", err)
	}
	w.Clock.Advance(files.UploadTTL + time.Minute)
	if _, err := w.Files.GetUpload(w.Ctx, testkit.Alice, s.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expired session = %v, want ErrNotFound", err)
	}
}

func TestAbortQueuesChunksForDeletion(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 100})
	data := testkit.Random(200)
	s, _ := w.Files.StartUpload(w.Ctx, testkit.Alice, testkit.Guild, nil, "x.bin", 200)
	put(t, w, s, data, 0)
	put(t, w, s, data, 1)
	if err := w.Files.AbortUpload(w.Ctx, testkit.Alice, s.ID); err != nil {
		t.Fatal(err)
	}
	if gc, _ := w.DB.NextGC(w.Ctx, 10); len(gc) != 2 {
		t.Fatalf("GC queue = %d, want both posted chunks", len(gc))
	}
}

func TestCompletedUploadLandsInRootIfFolderWasTrashed(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 100})
	folder, err := w.Files.CreateFolder(w.Ctx, testkit.Alice, testkit.Guild, nil, "Temp")
	if err != nil {
		t.Fatal(err)
	}
	data := testkit.Random(10)
	s, _ := w.Files.StartUpload(w.Ctx, testkit.Alice, testkit.Guild, &folder.ID, "late.bin", 10)
	put(t, w, s, data, 0)
	if err := w.Files.Delete(w.Ctx, testkit.Alice, folder.ID); err != nil {
		t.Fatal(err)
	}
	e, err := w.Files.CompleteUpload(w.Ctx, testkit.Alice, s.ID)
	if err != nil || e.Path != "Vault" {
		t.Fatalf("completed into %q, %v; want the root", e.Path, err)
	}
}
