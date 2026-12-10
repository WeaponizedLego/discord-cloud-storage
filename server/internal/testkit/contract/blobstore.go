// Package contract holds test suites that every implementation of a port
// must pass, so fakes and real adapters behave the same.
package contract

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// BlobStore is the port under test plus the janitor's deleter.
type BlobStore interface {
	Put(ctx context.Context, channel domain.ChannelID, filename string, data []byte) (domain.MessageID, error)
	Get(ctx context.Context, ref domain.ChunkRef) ([]byte, error)
	Exists(ctx context.Context, ref domain.ChunkRef) (bool, error)
	DeleteMessages(ctx context.Context, channel domain.ChannelID, ids []domain.MessageID) error
}

// TestBlobStore runs the blob store contract. channel must be a channel the
// store can write to.
func TestBlobStore(t *testing.T, store BlobStore, channel domain.ChannelID) {
	ctx := context.Background()

	t.Run("put then get returns the same bytes", func(t *testing.T) {
		data := bytes.Repeat([]byte("shard"), 1000)
		id, err := store.Put(ctx, channel, "dcs-test-0.bin", data)
		if err != nil {
			t.Fatal(err)
		}
		got, err := store.Get(ctx, domain.ChunkRef{ChannelID: channel, MessageID: id})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, data) {
			t.Fatal("bytes differ after a round trip")
		}
	})

	t.Run("empty attachment round trips", func(t *testing.T) {
		id, err := store.Put(ctx, channel, "dcs-empty.bin", []byte{})
		if err != nil {
			t.Fatal(err)
		}
		got, err := store.Get(ctx, domain.ChunkRef{ChannelID: channel, MessageID: id})
		if err != nil || len(got) != 0 {
			t.Fatalf("Get = %d bytes, %v", len(got), err)
		}
	})

	t.Run("put does not keep a reference to the caller's slice", func(t *testing.T) {
		data := []byte("original")
		id, err := store.Put(ctx, channel, "dcs-alias.bin", data)
		if err != nil {
			t.Fatal(err)
		}
		copy(data, "mutated!")
		got, err := store.Get(ctx, domain.ChunkRef{ChannelID: channel, MessageID: id})
		if err != nil || string(got) != "original" {
			t.Fatalf("Get = %q, %v", got, err)
		}
	})

	t.Run("exists and delete", func(t *testing.T) {
		a, err := store.Put(ctx, channel, "a.bin", []byte("a"))
		if err != nil {
			t.Fatal(err)
		}
		b, err := store.Put(ctx, channel, "b.bin", []byte("b"))
		if err != nil {
			t.Fatal(err)
		}
		ref := domain.ChunkRef{ChannelID: channel, MessageID: a}
		if ok, err := store.Exists(ctx, ref); err != nil || !ok {
			t.Fatalf("Exists before delete = %v, %v", ok, err)
		}
		if err := store.DeleteMessages(ctx, channel, []domain.MessageID{a, b}); err != nil {
			t.Fatal(err)
		}
		if ok, err := store.Exists(ctx, ref); err != nil || ok {
			t.Fatalf("Exists after delete = %v, %v", ok, err)
		}
		if _, err := store.Get(ctx, ref); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("Get after delete = %v, want ErrNotFound", err)
		}
	})

	t.Run("deleting gone messages is not an error", func(t *testing.T) {
		id, err := store.Put(ctx, channel, "c.bin", []byte("c"))
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := store.DeleteMessages(ctx, channel, []domain.MessageID{id}); err != nil {
				t.Fatal(err)
			}
		}
	})
}
