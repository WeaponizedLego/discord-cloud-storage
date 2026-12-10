package discordoauth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/adapter/discordoauth"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/fakediscord"
)

func TestCodeGrantFlow(t *testing.T) {
	t.Parallel()
	fake := fakediscord.New(fakediscord.Options{ClientID: "cid", ClientSecret: "secret", BotToken: "bot"})
	srv := httptest.NewServer(fake)
	defer srv.Close()
	fake.SetInternalURL(srv.URL)

	// Walk the authorize redirect the way a browser would, without following it.
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := noFollow.Get(srv.URL + "/oauth2/authorize?client_id=cid&scope=identify+guilds&state=s1&redirect_uri=" + url.QueryEscape("http://app/auth/callback"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	loc, err := url.Parse(resp.Header.Get("Location"))
	if err != nil || loc.Query().Get("state") != "s1" {
		t.Fatalf("redirect = %v, %v", loc, err)
	}

	c := discordoauth.New(srv.URL+"/api/v10", "cid", "secret", nil)
	ctx := context.Background()
	tok, err := c.Exchange(ctx, loc.Query().Get("code"), "http://app/auth/callback")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exchange(ctx, loc.Query().Get("code"), "http://app/auth/callback"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("reusing a code = %v, want ErrUnauthorized", err)
	}
	me, err := c.Me(ctx, tok)
	if err != nil || me.ID != fakediscord.UserID {
		t.Fatalf("Me = %+v, %v", me, err)
	}
	gs, err := c.Guilds(ctx, tok)
	if err != nil || len(gs) != 4 {
		t.Fatalf("Guilds = %d, %v", len(gs), err)
	}
	if !gs[0].Owner || gs[1].Permissions == 0 || gs[3].Permissions != 0 {
		t.Fatalf("guild permissions not carried over: %+v", gs)
	}
	if _, err := c.Me(ctx, "forged"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("Me with a bad token = %v, want ErrUnauthorized", err)
	}
}
