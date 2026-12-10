// Package fakes provides in-memory stand-ins for ports, for tests only.
// Each fake is checked against the same contract suite as the real adapter
// (see testkit/contract), so fakes cannot quietly drift from reality.
package fakes

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// BlobStore keeps chunk messages in memory.
type BlobStore struct {
	mu   sync.Mutex
	seq  int
	msgs map[domain.ChunkRef][]byte
	// FailPutAfter makes Put fail once this many puts have succeeded (0: never).
	FailPutAfter int
	puts         int
}

// NewBlobStore returns an empty store.
func NewBlobStore() *BlobStore { return &BlobStore{msgs: map[domain.ChunkRef][]byte{}} }

// Put stores a copy of data.
func (b *BlobStore) Put(ctx context.Context, channel domain.ChannelID, _ string, data []byte) (domain.MessageID, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.FailPutAfter > 0 && b.puts >= b.FailPutAfter {
		return "", fmt.Errorf("fake put failure: %w", domain.ErrUpstream)
	}
	b.puts++
	b.seq++
	id := domain.MessageID(strconv.Itoa(1000 + b.seq))
	b.msgs[domain.ChunkRef{ChannelID: channel, MessageID: id}] = bytes.Clone(data)
	return id, nil
}

// Get returns a copy of the stored bytes.
func (b *BlobStore) Get(ctx context.Context, ref domain.ChunkRef) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	data, ok := b.msgs[ref]
	if !ok {
		return nil, fmt.Errorf("message %s: %w", ref.MessageID, domain.ErrNotFound)
	}
	return bytes.Clone(data), nil
}

// Exists reports whether the message is there.
func (b *BlobStore) Exists(_ context.Context, ref domain.ChunkRef) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.msgs[ref]
	return ok, nil
}

// DeleteMessages removes messages; missing ones are fine.
func (b *BlobStore) DeleteMessages(_ context.Context, channel domain.ChannelID, ids []domain.MessageID) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, id := range ids {
		delete(b.msgs, domain.ChunkRef{ChannelID: channel, MessageID: id})
	}
	return nil
}

// Remove simulates an admin deleting a message in Discord.
func (b *BlobStore) Remove(ref domain.ChunkRef) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.msgs, ref)
}

// Corrupt flips a byte of a stored message.
func (b *BlobStore) Corrupt(ref domain.ChunkRef) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if d := b.msgs[ref]; len(d) > 0 {
		d[0] ^= 0xff
	}
}

// Len counts stored messages.
func (b *BlobStore) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.msgs)
}

// Refs lists stored message refs.
func (b *BlobStore) Refs() []domain.ChunkRef {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]domain.ChunkRef, 0, len(b.msgs))
	for r := range b.msgs {
		out = append(out, r)
	}
	return out
}

// Clock is a manually advanced clock.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// NewClock starts at t.
func NewClock(t time.Time) *Clock { return &Clock{now: t} }

// Now returns the current fake time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance moves the clock forward.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// IDs returns deterministic IDs with a prefix: p1, p2, ...
func IDs(prefix string) func() string {
	var mu sync.Mutex
	n := 0
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		n++
		return prefix + strconv.Itoa(n)
	}
}
