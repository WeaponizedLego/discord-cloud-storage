package backup_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/adapter/discord"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/crypt"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/backup"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/fakediscord"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/fakes"
)

type env struct {
	w        *testkit.World
	fake     *fakediscord.Server
	client   *discord.Client
	svc      *backup.Service
	manifest domain.ChannelID
}

func setup(t *testing.T, partSize int) *env {
	t.Helper()
	w := testkit.NewWorld(t, testkit.Options{})
	fake := fakediscord.New(fakediscord.Options{BotToken: "bot"})
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	fake.SetInternalURL(srv.URL)
	fake.AddBot(fakediscord.GuildDen)
	client := discord.New(srv.URL+"/api/v10", "bot")

	// Point the seeded guild's manifest channel at a real channel in the fake.
	manifest := domain.ChannelID(fake.CreateTextChannel(fakediscord.GuildDen, "dcs-manifest"))
	chans, err := w.DB.Channels(w.Ctx, testkit.Guild)
	if err != nil {
		t.Fatal(err)
	}
	for i := range chans {
		if chans[i].Role == domain.RoleManifest {
			chans[i].ID = manifest
		}
	}
	if err := w.DB.ReplaceChannels(w.Ctx, testkit.Guild, chans); err != nil {
		t.Fatal(err)
	}
	svc := backup.New(w.DB, w.DB, client, w.Keys, backup.Config{PartSize: partSize, Now: w.Clock.Now, NewID: fakes.IDs("bk"), Log: testkit.Quiet()})
	return &env{w: w, fake: fake, client: client, svc: svc, manifest: manifest}
}

func TestBackupOnlyWhenChangedAndRetiresOldOnes(t *testing.T) {
	t.Parallel()
	e := setup(t, 4096) // small parts so the snapshot spans several messages
	ctx := e.w.Ctx
	e.w.Upload("a.txt", []byte("hello"))

	if n, err := e.svc.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("first backup = %d guilds, %v", n, err)
	}
	first := e.fake.MessageCount(string(e.manifest))
	if first < 3 {
		t.Fatalf("manifest has %d messages, want several parts plus an index", first)
	}
	if n, err := e.svc.RunOnce(ctx); err != nil || n != 0 {
		t.Fatalf("backup without changes = %d guilds, %v; want a skip", n, err)
	}

	e.w.Upload("b.txt", []byte("world"))
	if n, err := e.svc.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("backup after a change = %d, %v", n, err)
	}
	queued, err := e.w.DB.NextGC(ctx, 100)
	if err != nil || len(queued) != first {
		t.Fatalf("retired %d messages, want the whole first backup (%d)", len(queued), first)
	}
}

func TestRestoreRebuildsTheDatabase(t *testing.T) {
	t.Parallel()
	e := setup(t, 4096)
	ctx := e.w.Ctx
	e.w.Upload("precious.txt", []byte("do not lose me"))
	if _, err := e.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}

	// A fresh process with only the bot token and master key.
	keys, err := crypt.NewKeyring(bytes.Repeat([]byte{42}, crypt.KeySize), nil)
	if err != nil {
		t.Fatal(err)
	}
	restorer := backup.New(nil, nil, e.client, keys, backup.Config{})
	plain, err := restorer.Restore(ctx, fakediscord.GuildDen, "dcs-manifest")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "restored.db")
	if err := os.WriteFile(path, plain, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err := db.QueryRow(`SELECT name FROM nodes WHERE kind = 'file'`).Scan(&name); err != nil || name != "precious.txt" {
		t.Fatalf("restored file = %q, %v", name, err)
	}

	wrongKeys, _ := crypt.NewKeyring(bytes.Repeat([]byte{1}, crypt.KeySize), nil)
	if _, err := backup.New(nil, nil, e.client, wrongKeys, backup.Config{}).Restore(ctx, fakediscord.GuildDen, "dcs-manifest"); !errors.Is(err, crypt.ErrDecrypt) {
		t.Fatalf("restore with the wrong key = %v, want ErrDecrypt", err)
	}
}

func TestRestoreWithoutBackups(t *testing.T) {
	t.Parallel()
	e := setup(t, 4096)
	if _, err := e.svc.Restore(context.Background(), fakediscord.GuildDen, "dcs-manifest"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("restore from an empty channel = %v, want ErrNotFound", err)
	}
}

func TestRestoreLatestPicksTheNewestGuild(t *testing.T) {
	t.Parallel()
	e := setup(t, 4096)
	ctx := e.w.Ctx
	e.w.Upload("first.txt", []byte("1"))
	if _, err := e.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	e.w.Clock.Advance(time.Minute)
	e.w.Upload("second.txt", []byte("2"))
	if _, err := e.svc.RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	// A second guild the bot is in, with no manifest channel, is skipped.
	e.fake.AddBot(fakediscord.GuildLAN)

	r, err := e.svc.RestoreLatest(ctx, "dcs-manifest")
	if err != nil {
		t.Fatal(err)
	}
	if r.From != fakediscord.GuildDen || len(r.Records) != 1 {
		t.Fatalf("restored from %s with records %+v", r.From, r.Records)
	}
	path := filepath.Join(t.TempDir(), "r.db")
	if err := os.WriteFile(path, r.DB, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var files int
	if err := db.QueryRow(`SELECT COUNT(*) FROM nodes WHERE kind = 'file'`).Scan(&files); err != nil || files != 2 {
		t.Fatalf("restored %d files, %v; want the newest backup with both", files, err)
	}
}
