package discord_test

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/adapter/discord"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/guilds"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/contract"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/fakediscord"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/fakes"
)

const botToken = "test-bot-token"

type env struct {
	fake   *fakediscord.Server
	client *discord.Client
	clock  *fakes.Clock
	ch     domain.ChannelID
}

func setup(t *testing.T, opts fakediscord.Options) *env {
	t.Helper()
	clock := fakes.NewClock(time.Now())
	opts.BotToken, opts.Now = botToken, clock.Now
	fake := fakediscord.New(opts)
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	fake.SetInternalURL(srv.URL)
	fake.AddBot(fakediscord.GuildDen)
	client := discord.New(srv.URL+"/api/v10", botToken, discord.WithClock(clock.Now))
	ch := domain.ChannelID(fake.CreateTextChannel(fakediscord.GuildDen, "shard-00"))
	return &env{fake: fake, client: client, clock: clock, ch: ch}
}

func TestBlobStoreContract(t *testing.T) {
	t.Parallel()
	e := setup(t, fakediscord.Options{})
	contract.TestBlobStore(t, e.client, e.ch)
}

func TestSurvivesRateLimits(t *testing.T) {
	t.Parallel()
	e := setup(t, fakediscord.Options{RateLimitEvery: 2})
	ctx := context.Background()
	for i := range 6 {
		id, err := e.client.Put(ctx, e.ch, "x.bin", []byte{byte(i)})
		if err != nil {
			t.Fatalf("put %d: %v", i, err)
		}
		if _, err := e.client.Get(ctx, domain.ChunkRef{ChannelID: e.ch, MessageID: id}); err != nil {
			t.Fatalf("get %d: %v", i, err)
		}
	}
}

func TestRefreshesExpiredAttachmentURLs(t *testing.T) {
	t.Parallel()
	e := setup(t, fakediscord.Options{URLTTL: 10 * time.Minute})
	ctx := context.Background()
	id, err := e.client.Put(ctx, e.ch, "x.bin", []byte("still here"))
	if err != nil {
		t.Fatal(err)
	}
	// The URL from the upload response is cached; jump past its expiry.
	e.clock.Advance(time.Hour)
	got, err := e.client.Get(ctx, domain.ChunkRef{ChannelID: e.ch, MessageID: id})
	if err != nil || string(got) != "still here" {
		t.Fatalf("Get after expiry = %q, %v", got, err)
	}
}

func TestDeletesOldMessagesOneByOne(t *testing.T) {
	t.Parallel()
	e := setup(t, fakediscord.Options{URLTTL: 365 * 24 * time.Hour})
	ctx := context.Background()
	var old []domain.MessageID
	for range 3 {
		id, err := e.client.Put(ctx, e.ch, "old.bin", []byte("o"))
		if err != nil {
			t.Fatal(err)
		}
		old = append(old, id)
	}
	e.clock.Advance(20 * 24 * time.Hour) // too old for bulk delete
	var fresh []domain.MessageID
	for range 3 {
		id, err := e.client.Put(ctx, e.ch, "new.bin", []byte("n"))
		if err != nil {
			t.Fatal(err)
		}
		fresh = append(fresh, id)
	}
	if err := e.client.DeleteMessages(ctx, e.ch, append(old, fresh...)); err != nil {
		t.Fatal(err)
	}
	if n := e.fake.MessageCount(string(e.ch)); n != 0 {
		t.Fatalf("%d messages left after delete", n)
	}
}

func TestProvisioningCalls(t *testing.T) {
	t.Parallel()
	e := setup(t, fakediscord.Options{})
	ctx := context.Background()

	if bot, err := e.client.BotUser(ctx); err != nil || bot != fakediscord.BotID {
		t.Fatalf("BotUser = %q, %v", bot, err)
	}
	if _, err := e.client.Guild(ctx, fakediscord.GuildStudy); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Guild without bot = %v, want ErrNotFound", err)
	}
	g, err := e.client.Guild(ctx, fakediscord.GuildDen)
	if err != nil || g.Name != "The Gremlin Den" {
		t.Fatalf("Guild = %+v, %v", g, err)
	}
	cat, err := e.client.CreateChannel(ctx, fakediscord.GuildDen, guilds.ChannelSpec{
		Name: "shardbox", Type: guilds.ChannelCategory,
		Overwrites: []guilds.Overwrite{{ID: fakediscord.GuildDen, Type: guilds.OverwriteRole, Deny: 1 << 10}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.client.CreateChannel(ctx, fakediscord.GuildDen, guilds.ChannelSpec{Name: "dcs-manifest", Type: guilds.ChannelText, ParentID: cat.ID}); err != nil {
		t.Fatal(err)
	}
	id, err := e.client.ChannelByName(ctx, fakediscord.GuildDen, "dcs-manifest")
	if err != nil || id == "" {
		t.Fatalf("ChannelByName = %q, %v", id, err)
	}
	chs, err := e.client.GuildChannels(ctx, fakediscord.GuildDen)
	if err != nil || len(chs) != 3 {
		t.Fatalf("GuildChannels = %d channels, %v", len(chs), err)
	}
}

func TestBackupMessages(t *testing.T) {
	t.Parallel()
	e := setup(t, fakediscord.Options{})
	ctx := context.Background()
	if _, err := e.client.Post(ctx, e.ch, "first"); err != nil {
		t.Fatal(err)
	}
	fileID, err := e.client.PostFile(ctx, e.ch, "with file", "part.bin", bytes.Repeat([]byte{1}, 10))
	if err != nil {
		t.Fatal(err)
	}
	recent, err := e.client.Recent(ctx, e.ch, 10)
	if err != nil || len(recent) != 2 || recent[0].Content != "with file" {
		t.Fatalf("Recent = %+v, %v (want newest first)", recent, err)
	}
	m, err := e.client.Message(ctx, e.ch, fileID)
	if err != nil || m.Content != "with file" {
		t.Fatalf("Message = %+v, %v", m, err)
	}
}

func TestUnreachableAPIFails(t *testing.T) {
	t.Parallel()
	bad := discord.New("http://127.0.0.1:1/api/v10", "nope")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := bad.BotUser(ctx); err == nil {
		t.Fatal("expected an error from an unreachable API")
	}
}
