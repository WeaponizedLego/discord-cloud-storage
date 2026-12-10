package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/app"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/config"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/fakediscord"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/fakes"
)

type harness struct {
	t     *testing.T
	app   *app.App
	fake  *fakediscord.Server
	url   string
	clock *fakes.Clock
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	clock := fakes.NewClock(time.Now())
	fake := fakediscord.New(fakediscord.Options{ClientID: "cid", ClientSecret: "secret", BotToken: "bot", Now: clock.Now})
	fakeSrv := httptest.NewServer(fake)
	t.Cleanup(fakeSrv.Close)
	fake.SetInternalURL(fakeSrv.URL)

	var handler http.Handler
	appSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	t.Cleanup(appSrv.Close)

	cfg := config.Config{
		DBPath: filepath.Join(t.TempDir(), "dcs.db"), PublicURL: appSrv.URL, MasterKey: bytes.Repeat([]byte{7}, 32),
		DiscordClientID: "cid", DiscordClientSecret: "secret", DiscordBotToken: "bot",
		DiscordAPIBase: fakeSrv.URL + "/api/v10", DiscordAuthorizeURL: fakeSrv.URL + "/oauth2/authorize",
		ChunkSize: 1 << 20, ChunkChannels: 4, UploadConcurrency: 3, TrashRetention: time.Hour,
	}
	a, err := app.New(context.Background(), cfg, testkit.Quiet(), app.Deps{Now: clock.Now})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Close() })
	handler = a.Handler()
	return &harness{t: t, app: a, fake: fake, url: appSrv.URL, clock: clock}
}

// browser follows OAuth redirects but stops at SPA pages, like a real one
// would hand over to the web app.
func (h *harness) browser() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(req.URL.Path, "/auth/") || strings.HasPrefix(req.URL.Path, "/oauth2/") {
			return nil
		}
		return http.ErrUseLastResponse
	}}
}

func (h *harness) do(c *http.Client, method, path string, body io.Reader, hdr map[string]string) (*http.Response, []byte) {
	h.t.Helper()
	req, err := http.NewRequest(method, h.url+path, body)
	if err != nil {
		h.t.Fatal(err)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	if body != nil && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func (h *harness) json(c *http.Client, method, path string, in any, wantStatus int, out any) {
	h.t.Helper()
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	resp, b := h.do(c, method, path, body, nil)
	if resp.StatusCode != wantStatus {
		h.t.Fatalf("%s %s = %d %s, want %d", method, path, resp.StatusCode, b, wantStatus)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			h.t.Fatalf("%s %s: decode %s: %v", method, path, b, err)
		}
	}
}

type node struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	ChunkCount int    `json:"chunkCount"`
	Mime       string `json:"mime"`
}

func TestEndToEnd(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	b := h.browser()
	den := fakediscord.GuildDen

	// Sign in.
	resp, _ := h.do(b, "GET", "/auth/login", nil, nil)
	if resp.StatusCode != http.StatusFound || !strings.HasSuffix(resp.Header.Get("Location"), "/connect") {
		t.Fatalf("login ended at %d %s, want a redirect to /connect", resp.StatusCode, resp.Header.Get("Location"))
	}
	var me struct{ Username string }
	h.json(b, "GET", "/api/me", nil, 200, &me)
	if me.Username != "you" {
		t.Fatalf("me = %+v", me)
	}

	// Pick a server and invite the bot.
	var gs []struct {
		ID        string `json:"id"`
		CanManage bool   `json:"canManage"`
		Connected bool   `json:"connected"`
	}
	h.json(b, "GET", "/api/guilds", nil, 200, &gs)
	if len(gs) != 4 || gs[0].Connected {
		t.Fatalf("guilds = %+v", gs)
	}
	var invite struct{ URL string }
	h.json(b, "POST", "/api/guilds/"+den+"/invite", nil, 200, &invite)
	resp, err := b.Get(invite.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if loc := resp.Header.Get("Location"); !strings.Contains(loc, "/connect?guild="+den) || !strings.Contains(loc, "provisioned=1") {
		t.Fatalf("bot callback redirected to %q", loc)
	}
	var guild struct {
		Status   string
		Channels []struct{ Name, Role string }
	}
	h.json(b, "POST", "/api/guilds/"+den+"/provision", nil, 200, &guild)
	if guild.Status != "ready" || len(guild.Channels) != 5 {
		t.Fatalf("provisioned guild = %+v", guild)
	}

	// Make a folder and upload a multi-chunk file into it.
	var folder node
	h.json(b, "POST", "/api/guilds/"+den+"/folders", map[string]string{"name": "Projects"}, 201, &folder)
	data := testkit.Random(3*(1<<20) + 12345)
	resp, body := h.do(b, "POST", "/api/guilds/"+den+"/files?name=demo-reel.mp4&parentId="+folder.ID, bytes.NewReader(data), map[string]string{"Content-Type": "application/octet-stream"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload = %d %s", resp.StatusCode, body)
	}
	var file node
	_ = json.Unmarshal(body, &file)
	if file.Size != int64(len(data)) || file.ChunkCount != 4 || file.Mime != "video/mp4" {
		t.Fatalf("uploaded = %+v", file)
	}
	if n := h.fake.TotalMessages(); n != 4 {
		t.Fatalf("fake Discord holds %d messages, want 4 chunks", n)
	}

	// Download whole and in a range across a chunk boundary.
	resp, got := h.do(b, "GET", "/api/nodes/"+file.ID+"/content", nil, nil)
	if resp.StatusCode != http.StatusOK || !bytes.Equal(got, data) {
		t.Fatalf("download = %d, %d bytes (equal %v)", resp.StatusCode, len(got), bytes.Equal(got, data))
	}
	from, to := int64(1<<20-10), int64(1<<20+10)
	resp, got = h.do(b, "GET", "/api/nodes/"+file.ID+"/content", nil, map[string]string{"Range": fmt.Sprintf("bytes=%d-%d", from, to)})
	if resp.StatusCode != http.StatusPartialContent || !bytes.Equal(got, data[from:to+1]) || resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)) {
		t.Fatalf("range = %d %q, %d bytes", resp.StatusCode, resp.Header.Get("Content-Range"), len(got))
	}
	resp, _ = h.do(b, "GET", "/api/nodes/"+file.ID+"/content", nil, map[string]string{"Range": fmt.Sprintf("bytes=%d-", len(data))})
	if resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("unsatisfiable range = %d, want 416", resp.StatusCode)
	}

	// Shard map.
	var chunks []struct {
		ChannelName string `json:"channelName"`
		Present     bool   `json:"present"`
	}
	h.json(b, "GET", "/api/nodes/"+file.ID+"/chunks", nil, 200, &chunks)
	if len(chunks) != 4 || chunks[0].ChannelName != "shard-00" || chunks[3].ChannelName != "shard-03" || !chunks[2].Present {
		t.Fatalf("chunks = %+v", chunks)
	}

	// Public share, fetched by a stranger without a session.
	var link struct{ Token, URL string }
	h.json(b, "PUT", "/api/nodes/"+file.ID+"/share", map[string]int{"expiresInHours": 1}, 200, &link)
	if link.URL != h.url+"/s/"+link.Token {
		t.Fatalf("share url = %q", link.URL)
	}
	stranger := h.browser()
	var shared struct {
		Name string
		Size int64
	}
	h.json(stranger, "GET", "/api/shares/"+link.Token, nil, 200, &shared)
	resp, got = h.do(stranger, "GET", "/api/shares/"+link.Token+"/content", nil, nil)
	if shared.Name != "demo-reel.mp4" || resp.StatusCode != http.StatusOK || !bytes.Equal(got, data) {
		t.Fatalf("shared download = %+v, %d", shared, resp.StatusCode)
	}
	h.json(stranger, "GET", "/api/me", nil, 401, nil)
	h.json(stranger, "GET", "/api/nodes/"+file.ID, nil, 401, nil)

	// Trash, then let the janitor clear the chunks out of Discord.
	h.json(b, "DELETE", "/api/nodes/"+file.ID, nil, 204, nil)
	var trash []node
	h.json(b, "GET", "/api/guilds/"+den+"/trash", nil, 200, &trash)
	if len(trash) != 1 || trash[0].ID != file.ID {
		t.Fatalf("trash = %+v", trash)
	}
	h.json(stranger, "GET", "/api/shares/"+link.Token, nil, 404, nil)
	h.clock.Advance(2 * time.Hour)
	res, err := h.app.Janitor().RunOnce(context.Background())
	if err != nil || res.Deleted != 4 {
		t.Fatalf("janitor = %+v, %v", res, err)
	}
	if n := h.fake.TotalMessages(); n != 0 {
		t.Fatalf("%d messages left in Discord after the janitor", n)
	}

	// Metadata backup lands in the manifest channel.
	if n, err := h.app.Backup().RunOnce(context.Background()); err != nil || n != 1 {
		t.Fatalf("backup = %d, %v", n, err)
	}

	// Sign out.
	resp, _ = h.do(b, "POST", "/auth/logout", nil, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout = %d", resp.StatusCode)
	}
	h.json(b, "GET", "/api/me", nil, 401, nil)
}

func TestHTMLIsNeverServedInline(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	b := h.browser()
	h.do(b, "GET", "/auth/login", nil, nil)
	h.fake.AddBot(fakediscord.GuildDen)
	h.json(b, "POST", "/api/guilds/"+fakediscord.GuildDen+"/provision", nil, 200, nil)
	resp, body := h.do(b, "POST", "/api/guilds/"+fakediscord.GuildDen+"/files?name=evil.html", strings.NewReader("<script>alert(1)</script>"), map[string]string{"Content-Type": "application/octet-stream"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload = %d %s", resp.StatusCode, body)
	}
	var n node
	_ = json.Unmarshal(body, &n)
	resp, _ = h.do(b, "GET", "/api/nodes/"+n.ID+"/content?inline=true", nil, nil)
	if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment") {
		t.Fatalf("HTML served with Content-Disposition %q", cd)
	}
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatal("download is missing the sandbox CSP")
	}
}

func TestErrorsAreJSON(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	b := h.browser()
	h.do(b, "GET", "/auth/login", nil, nil)
	var e struct{ Code, Message string }
	h.json(b, "GET", "/api/guilds/"+fakediscord.GuildStudy+"/nodes", nil, 404, &e)
	if e.Code != "not_found" {
		t.Fatalf("error = %+v", e)
	}
	h.json(b, "POST", "/api/guilds/"+fakediscord.GuildStudy+"/invite", nil, 403, &e)
	if e.Code != "forbidden" {
		t.Fatalf("error = %+v", e)
	}
	resp, body := h.do(b, "POST", "/api/guilds/x/folders", strings.NewReader("{not json"), nil)
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "bad_request") {
		t.Fatalf("bad JSON = %d %s", resp.StatusCode, body)
	}
	// A login whose state does not match is refused.
	resp, _ = h.do(h.browser(), "GET", "/auth/callback?code=x&state=forged", nil, nil)
	if loc, _ := url.Parse(resp.Header.Get("Location")); loc == nil || loc.Query().Get("error") != "state" {
		t.Fatalf("forged callback redirected to %v", resp.Header.Get("Location"))
	}
}
