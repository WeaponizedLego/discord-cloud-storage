// Package testkit wires real services over a temporary SQLite database and
// in-memory Discord stand-ins, for tests only.
package testkit

import (
	"bytes"
	"context"
	"crypto/rand"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/adapter/sqlite"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/crypt"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/files"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/guilds"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/fakes"
)

// Seeded identities.
const (
	Alice   domain.UserID  = "u-alice" // owns files in Guild
	Bob     domain.UserID  = "u-bob"   // also in Guild
	Mallory domain.UserID  = "u-mal"   // not in Guild
	Guild   domain.GuildID = "g-den"
)

// Epoch is where the fake clock starts.
var Epoch = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

// World is a ready-to-use backend.
type World struct {
	T      *testing.T
	Ctx    context.Context
	DB     *sqlite.DB
	Clock  *fakes.Clock
	Blobs  *fakes.BlobStore
	Keys   *crypt.Keyring
	Guilds *guilds.Service
	Files  *files.Service
	// ChunkChannels are the seeded guild's chunk channels.
	ChunkChannels []domain.Channel
}

// Options tune the world.
type Options struct {
	ChunkSize   int
	Concurrency int
}

// NewWorld builds a World with Alice and Bob in a ready guild.
func NewWorld(t *testing.T, opts Options) *World {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "dcs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	keys, err := crypt.NewKeyring(bytes.Repeat([]byte{42}, crypt.KeySize), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	w := &World{T: t, Ctx: ctx, DB: db, Clock: fakes.NewClock(Epoch), Blobs: fakes.NewBlobStore(), Keys: keys}
	w.seed()
	w.Guilds = guilds.New(db, nil, guilds.Config{Now: w.Clock.Now})
	if opts.ChunkSize == 0 {
		opts.ChunkSize = 1024
	}
	w.Files = files.New(db, w.Blobs, w.Guilds, keys, files.Config{
		ChunkSize: opts.ChunkSize, Concurrency: opts.Concurrency, PublicURL: "http://shardbox.test",
		Now: w.Clock.Now, NewID: fakes.IDs("n"), NewToken: fakes.IDs("tok"), Log: Quiet(),
	})
	return w
}

func (w *World) seed() {
	ctx, db := w.Ctx, w.DB
	for _, u := range []domain.UserID{Alice, Bob, Mallory} {
		w.must(db.UpsertUser(ctx, domain.User{ID: u, Username: string(u), CreatedAt: Epoch}))
	}
	w.must(db.UpsertGuild(ctx, domain.Guild{ID: Guild, Name: "The Den", Status: domain.GuildReady, ConnectedBy: Alice, CreatedAt: Epoch}))
	w.must(db.ReplaceUserGuilds(ctx, Alice, []domain.UserGuild{{GuildID: Guild, Name: "The Den", CanManage: true}}))
	w.must(db.ReplaceUserGuilds(ctx, Bob, []domain.UserGuild{{GuildID: Guild, Name: "The Den"}}))
	chans := []domain.Channel{
		{ID: "c0", GuildID: Guild, Name: "shard-00", Role: domain.RoleChunks, Position: 0},
		{ID: "c1", GuildID: Guild, Name: "shard-01", Role: domain.RoleChunks, Position: 1},
		{ID: "c2", GuildID: Guild, Name: "shard-02", Role: domain.RoleChunks, Position: 2},
		{ID: "cm", GuildID: Guild, Name: "dcs-manifest", Role: domain.RoleManifest},
	}
	w.must(db.ReplaceChannels(ctx, Guild, chans))
	w.ChunkChannels = chans[:3]
}

func (w *World) must(err error) {
	w.T.Helper()
	if err != nil {
		w.T.Fatal(err)
	}
}

// Upload stores data as name in Alice's root and fails the test on error.
func (w *World) Upload(name string, data []byte) files.Entry {
	w.T.Helper()
	e, err := w.Files.Upload(w.Ctx, Alice, Guild, nil, name, bytes.NewReader(data))
	if err != nil {
		w.T.Fatalf("upload %s: %v", name, err)
	}
	return e
}

// Download reads a whole file back.
func (w *World) Download(user domain.UserID, id domain.NodeID) ([]byte, error) {
	n, err := w.Files.OpenFile(w.Ctx, user, id)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if n.Size == 0 {
		return nil, nil
	}
	err = w.Files.WriteRange(w.Ctx, n, 0, n.Size-1, &buf)
	return buf.Bytes(), err
}

// Random returns n random bytes.
func Random(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

// Quiet is a logger that drops everything.
func Quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }
