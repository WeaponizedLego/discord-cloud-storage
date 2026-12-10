package guilds_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/adapter/discord"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/adapter/sqlite"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/guilds"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/fakediscord"
)

const (
	user domain.UserID = fakediscord.UserID
	den                = domain.GuildID(fakediscord.GuildDen)
)

type env struct {
	svc  *guilds.Service
	db   *sqlite.DB
	fake *fakediscord.Server
	ctx  context.Context
}

// setup runs the real Discord adapter against the fake, so provisioning is
// tested end to end.
func setup(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "dcs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	fake := fakediscord.New(fakediscord.Options{BotToken: "bot", ClientID: "cid"})
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	fake.SetInternalURL(srv.URL)

	if err := db.UpsertUser(ctx, domain.User{ID: user, Username: "you", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.ReplaceUserGuilds(ctx, user, []domain.UserGuild{
		{GuildID: den, Name: "The Gremlin Den", CanManage: true},
		{GuildID: fakediscord.GuildStudy, Name: "Study Hall"},
	}); err != nil {
		t.Fatal(err)
	}
	svc := guilds.New(db, discord.New(srv.URL+"/api/v10", "bot"), guilds.Config{
		ClientID: "cid", AuthorizeURL: "https://discord.example/oauth2/authorize",
		BotRedirectURI: "http://app/auth/bot-callback", ChunkChannels: 4, Now: time.Now,
	})
	return &env{svc: svc, db: db, fake: fake, ctx: ctx}
}

func TestInviteURL(t *testing.T) {
	t.Parallel()
	e := setup(t)
	raw, err := e.svc.InviteURL(e.ctx, user, den, "state-1")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	q := u.Query()
	if q.Get("scope") != "bot" || q.Get("guild_id") != string(den) || q.Get("state") != "state-1" || q.Get("disable_guild_select") != "true" {
		t.Fatalf("invite URL query = %v", q)
	}
	if _, err := e.svc.InviteURL(e.ctx, user, fakediscord.GuildStudy, "s"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("invite without Manage Server = %v, want ErrForbidden", err)
	}
}

func TestProvisionCreatesPrivateChannelsOnce(t *testing.T) {
	t.Parallel()
	e := setup(t)
	if _, err := e.svc.Provision(e.ctx, user, den); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("provision before the bot joined = %v, want ErrNotFound", err)
	}
	e.fake.AddBot(string(den))

	ov, err := e.svc.Provision(e.ctx, user, den)
	if err != nil {
		t.Fatal(err)
	}
	if ov.Guild.Status != domain.GuildReady || ov.Guild.Name != "The Gremlin Den" || len(ov.Channels) != 5 {
		t.Fatalf("overview = %+v", ov)
	}
	want := []string{"dcs-manifest", "shard-00", "shard-01", "shard-02", "shard-03", "shardbox"}
	got := e.fake.ChannelNames(string(den))
	if len(got) != len(want) {
		t.Fatalf("channels in Discord = %v, want %v", got, want)
	}

	// Running again changes nothing.
	if _, err := e.svc.Provision(e.ctx, user, den); err != nil {
		t.Fatal(err)
	}
	if got := e.fake.ChannelNames(string(den)); len(got) != len(want) {
		t.Fatalf("second provision created duplicates: %v", got)
	}

	if _, chans, err := e.svc.Authorize(e.ctx, user, den); err != nil || len(chans) != 5 {
		t.Fatalf("Authorize = %d channels, %v", len(chans), err)
	}
	list, err := e.svc.List(e.ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range list {
		if g.Connected != (g.GuildID == den) {
			t.Fatalf("List: %s connected = %v", g.Name, g.Connected)
		}
	}
}

func TestAuthorizeRules(t *testing.T) {
	t.Parallel()
	e := setup(t)
	if _, _, err := e.svc.Authorize(e.ctx, user, den); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Authorize on an unconnected guild = %v, want ErrNotFound", err)
	}
	if _, _, err := e.svc.Authorize(e.ctx, "stranger", den); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("Authorize for a non-member = %v, want ErrForbidden", err)
	}
	if err := e.db.UpsertGuild(e.ctx, domain.Guild{ID: den, Name: "x", Status: domain.GuildProvisioning, ConnectedBy: user, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Authorize(e.ctx, user, den); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("Authorize on a guild still provisioning = %v, want ErrConflict", err)
	}
}
