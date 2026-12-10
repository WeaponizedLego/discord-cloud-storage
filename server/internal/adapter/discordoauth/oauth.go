// Package discordoauth signs users in with Discord's OAuth2 code grant and
// reads their profile and guild list. It implements auth.OAuth.
package discordoauth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/auth"
)

var _ auth.OAuth = (*Client)(nil)

// Client talks to Discord's OAuth2 and user endpoints.
type Client struct {
	base         string
	clientID     string
	clientSecret string
	hc           *http.Client
}

// New returns a client for the API at base (e.g. https://discord.com/api/v10).
func New(base, clientID, clientSecret string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	return &Client{base: strings.TrimRight(base, "/"), clientID: clientID, clientSecret: clientSecret, hc: hc}
}

// Exchange swaps an authorization code for an access token.
func (c *Client) Exchange(ctx context.Context, code, redirectURI string) (string, error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"client_id":     {c.clientID},
		"client_secret": {c.clientSecret},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/oauth2/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var tok struct {
		AccessToken string `json:"access_token"`
	}
	if err := c.send(req, &tok); err != nil {
		return "", err
	}
	if tok.AccessToken == "" {
		return "", fmt.Errorf("token response without access_token: %w", domain.ErrUpstream)
	}
	return tok.AccessToken, nil
}

// Me returns the signed-in user.
func (c *Client) Me(ctx context.Context, token string) (auth.OAuthUser, error) {
	var u struct {
		ID         string `json:"id"`
		Username   string `json:"username"`
		GlobalName string `json:"global_name"`
		Avatar     string `json:"avatar"`
	}
	if err := c.get(ctx, token, "/users/@me", &u); err != nil {
		return auth.OAuthUser{}, err
	}
	out := auth.OAuthUser{ID: u.ID, Username: u.Username, GlobalName: u.GlobalName}
	if u.Avatar != "" {
		out.AvatarURL = "https://cdn.discordapp.com/avatars/" + u.ID + "/" + u.Avatar + ".png"
	}
	return out, nil
}

// Guilds returns the user's guilds with permissions and member counts.
func (c *Client) Guilds(ctx context.Context, token string) ([]auth.OAuthGuild, error) {
	var gs []struct {
		ID                     string `json:"id"`
		Name                   string `json:"name"`
		Icon                   string `json:"icon"`
		Owner                  bool   `json:"owner"`
		Permissions            string `json:"permissions"`
		ApproximateMemberCount int    `json:"approximate_member_count"`
	}
	if err := c.get(ctx, token, "/users/@me/guilds?with_counts=true", &gs); err != nil {
		return nil, err
	}
	out := make([]auth.OAuthGuild, 0, len(gs))
	for _, g := range gs {
		perms, _ := strconv.ParseUint(g.Permissions, 10, 64)
		icon := ""
		if g.Icon != "" {
			icon = "https://cdn.discordapp.com/icons/" + g.ID + "/" + g.Icon + ".png"
		}
		out = append(out, auth.OAuthGuild{ID: g.ID, Name: g.Name, IconURL: icon, Owner: g.Owner, Permissions: perms, ApproximateMemberCount: g.ApproximateMemberCount})
	}
	return out, nil
}

func (c *Client) get(ctx context.Context, token, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return c.send(req, out)
}

func (c *Client) send(req *http.Request, out any) error {
	req.Header.Set("User-Agent", "DiscordBot (shardbox, 0.1)")
	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("discord oauth %s: %w: %w", req.URL.Path, domain.ErrUpstream, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("discord oauth %s: %w: %w", req.URL.Path, domain.ErrUpstream, err)
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusBadRequest:
		return fmt.Errorf("discord oauth %s: %d %s: %w", req.URL.Path, resp.StatusCode, truncate(body), domain.ErrUnauthorized)
	case resp.StatusCode >= 300:
		return fmt.Errorf("discord oauth %s: %d %s: %w", req.URL.Path, resp.StatusCode, truncate(body), domain.ErrUpstream)
	}
	return json.Unmarshal(body, out)
}

func truncate(b []byte) string {
	if len(b) > 200 {
		b = b[:200]
	}
	return string(b)
}
