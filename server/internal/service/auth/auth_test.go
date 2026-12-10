package auth_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/adapter/sqlite"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/auth"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/fakes"
)

// stubOAuth answers like Discord would for one user.
type stubOAuth struct {
	failExchange bool
}

func (s stubOAuth) Exchange(_ context.Context, code, _ string) (string, error) {
	if s.failExchange || code != "good-code" {
		return "", domain.ErrUnauthorized
	}
	return "token", nil
}

func (stubOAuth) Me(context.Context, string) (auth.OAuthUser, error) {
	return auth.OAuthUser{ID: "u1", Username: "glen", GlobalName: ""}, nil
}

func (stubOAuth) Guilds(context.Context, string) ([]auth.OAuthGuild, error) {
	return []auth.OAuthGuild{
		{ID: "owned", Name: "Mine", Owner: true},
		{ID: "admin", Name: "Admin", Permissions: 1 << 3},
		{ID: "manage", Name: "Manage", Permissions: 1 << 5},
		{ID: "member", Name: "Member", Permissions: 1 << 10},
	}, nil
}

func setup(t *testing.T, oauth auth.OAuth) (*auth.Service, *sqlite.DB, *fakes.Clock) {
	t.Helper()
	db, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "dcs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	clock := fakes.NewClock(time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC))
	svc := auth.New(oauth, db, auth.Config{SessionTTL: time.Hour, Now: clock.Now, NewSessionID: fakes.IDs("sess")})
	return svc, db, clock
}

func TestLoginStoresUserGuildsAndSession(t *testing.T) {
	t.Parallel()
	svc, db, _ := setup(t, stubOAuth{})
	ctx := context.Background()
	sess, err := svc.Login(ctx, "good-code", "http://x/auth/callback")
	if err != nil {
		t.Fatal(err)
	}
	user, err := svc.Authenticate(ctx, sess.ID)
	if err != nil || user.ID != "u1" || user.DisplayName != "glen" {
		t.Fatalf("Authenticate = %+v, %v (display name should fall back to username)", user, err)
	}
	gs, err := db.UserGuilds(ctx, "u1")
	if err != nil || len(gs) != 4 {
		t.Fatalf("UserGuilds = %d, %v", len(gs), err)
	}
	manage := map[domain.GuildID]bool{}
	for _, g := range gs {
		manage[g.GuildID] = g.CanManage
	}
	want := map[domain.GuildID]bool{"owned": true, "admin": true, "manage": true, "member": false}
	for id, w := range want {
		if manage[id] != w {
			t.Errorf("CanManage[%s] = %v, want %v", id, manage[id], w)
		}
	}
}

func TestLoginRejectsBadCodes(t *testing.T) {
	t.Parallel()
	svc, _, _ := setup(t, stubOAuth{})
	if _, err := svc.Login(context.Background(), "forged", "x"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("Login(forged) = %v, want ErrUnauthorized", err)
	}
}

func TestSessionsExpireAndLogOut(t *testing.T) {
	t.Parallel()
	svc, _, clock := setup(t, stubOAuth{})
	ctx := context.Background()
	for _, id := range []string{"", "nope"} {
		if _, err := svc.Authenticate(ctx, id); !errors.Is(err, domain.ErrUnauthorized) {
			t.Fatalf("Authenticate(%q) = %v, want ErrUnauthorized", id, err)
		}
	}
	sess, _ := svc.Login(ctx, "good-code", "x")
	clock.Advance(2 * time.Hour)
	if _, err := svc.Authenticate(ctx, sess.ID); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("expired session = %v, want ErrUnauthorized", err)
	}
	sess, _ = svc.Login(ctx, "good-code", "x")
	if err := svc.Logout(ctx, sess.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, sess.ID); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("logged-out session = %v, want ErrUnauthorized", err)
	}
}

func TestSessionIDsAreStoredHashed(t *testing.T) {
	t.Parallel()
	svc, db, _ := setup(t, stubOAuth{})
	ctx := context.Background()
	sess, err := svc.Login(ctx, "good-code", "x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetSession(ctx, sess.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("the raw session ID is stored in the database")
	}
}
