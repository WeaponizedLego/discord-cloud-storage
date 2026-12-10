package janitor_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/janitor"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit"
)

type flakyDeleter struct {
	inner janitor.Deleter
	fail  bool
}

func (f *flakyDeleter) DeleteMessages(ctx context.Context, ch domain.ChannelID, ids []domain.MessageID) error {
	if f.fail {
		return errors.New("discord is down")
	}
	return f.inner.DeleteMessages(ctx, ch, ids)
}

func TestPurgesExpiredTrashFromDiscord(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 100})
	keep := w.Upload("keep.bin", testkit.Random(250))
	gone := w.Upload("gone.bin", testkit.Random(250))
	if err := w.Files.Delete(w.Ctx, testkit.Alice, gone.ID); err != nil {
		t.Fatal(err)
	}
	del := &flakyDeleter{inner: w.Blobs}
	j := janitor.New(w.DB, del, janitor.Config{Retention: 7 * 24 * time.Hour, Now: w.Clock.Now, Log: testkit.Quiet()})

	res, err := j.RunOnce(w.Ctx)
	if err != nil || res != (janitor.Result{}) {
		t.Fatalf("pass inside retention = %+v, %v; want nothing done", res, err)
	}

	w.Clock.Advance(8 * 24 * time.Hour)
	del.fail = true
	res, err = j.RunOnce(w.Ctx)
	if err != nil || res.Purged != 1 || res.Failed != 3 {
		t.Fatalf("pass with Discord down = %+v, %v", res, err)
	}
	if w.Blobs.Len() != 6 {
		t.Fatalf("messages deleted although Discord failed: %d left", w.Blobs.Len())
	}

	del.fail = false
	res, err = j.RunOnce(w.Ctx)
	if err != nil || res.Deleted != 3 {
		t.Fatalf("retry pass = %+v, %v", res, err)
	}
	if w.Blobs.Len() != 3 {
		t.Fatalf("%d messages left, want only keep.bin's 3", w.Blobs.Len())
	}
	if got, err := w.Download(testkit.Alice, keep.ID); err != nil || len(got) != 250 {
		t.Fatalf("live file damaged by the janitor: %v", err)
	}
}

func TestRunStopsWithContext(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{})
	j := janitor.New(w.DB, w.Blobs, janitor.Config{Interval: time.Millisecond, Now: w.Clock.Now, Log: testkit.Quiet()})
	ctx, cancel := context.WithTimeout(w.Ctx, 20*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	go func() { j.Run(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop after its context ended")
	}
}

func TestDiscardsAbandonedUploads(t *testing.T) {
	t.Parallel()
	w := testkit.NewWorld(t, testkit.Options{ChunkSize: 100})
	s, err := w.Files.StartUpload(w.Ctx, testkit.Alice, testkit.Guild, nil, "half.bin", 200)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Files.PutChunk(w.Ctx, testkit.Alice, s.ID, 0, bytes.NewReader(make([]byte, 100))); err != nil {
		t.Fatal(err)
	}
	j := janitor.New(w.DB, w.Blobs, janitor.Config{Now: w.Clock.Now, Log: testkit.Quiet()})
	w.Clock.Advance(25 * time.Hour)
	res, err := j.RunOnce(w.Ctx)
	if err != nil || res.Abandoned != 1 || res.Deleted != 1 || w.Blobs.Len() != 0 {
		t.Fatalf("pass = %+v, %v; %d messages left", res, err, w.Blobs.Len())
	}
}
