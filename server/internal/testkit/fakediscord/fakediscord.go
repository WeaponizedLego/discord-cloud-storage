// Package fakediscord is an in-memory imitation of the slice of Discord that
// Shardbox uses: OAuth2, the bot REST API (guilds, channels, messages, bulk
// delete) and a CDN with expiring signed URLs. Tests use it through
// httptest; cmd/fakediscord serves it for the offline compose stack.
package fakediscord

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Well-known IDs of the seeded world.
const (
	UserID       = "200000000000000001"
	BotID        = "300000000000000001"
	GuildDen     = "400000000000000001" // the user owns it
	GuildLAN     = "400000000000000002" // the user has Manage Server
	GuildTesters = "400000000000000003" // the user is an administrator
	GuildStudy   = "400000000000000004" // the user has no permissions
)

const (
	permAdministrator = 1 << 3
	permManageGuild   = 1 << 5
	discordEpoch      = 1420070400000
)

// Options configure the fake.
type Options struct {
	// PublicURL is where browsers reach the fake (OAuth pages).
	PublicURL string
	// InternalURL is where the Shardbox server reaches the fake (CDN links).
	// Defaults to PublicURL.
	InternalURL  string
	ClientID     string
	ClientSecret string
	BotToken     string
	// URLTTL is how long signed CDN URLs live (default 24h).
	URLTTL time.Duration
	// MaxAttachment is the upload limit (default 20 MiB, like Discord).
	MaxAttachment int64
	// RateLimitEvery makes every Nth message request answer 429 once (0: never).
	RateLimitEvery int
	Now            func() time.Time
}

// Server is the fake. It is safe for concurrent use.
type Server struct {
	opts   Options
	secret []byte
	mux    *http.ServeMux

	mu       sync.Mutex
	seq      int64
	guilds   map[string]*guild
	channels map[string]*channel
	codes    map[string]string // OAuth code → "user" or "bot:<guild>"
	tokens   map[string]bool
	reqCount int
}

type guild struct {
	ID       string
	Name     string
	Members  int
	UserPerm uint64
	Owner    bool
	BotIn    bool
}

type channel struct {
	ID       string
	GuildID  string
	Name     string
	Type     int
	ParentID string
	Topic    string
	Messages map[string]*message
}

type message struct {
	ID       string
	Content  string
	Filename string
	Data     []byte
	HasFile  bool
}

// New returns a fake with the seeded world.
func New(opts Options) *Server {
	if opts.InternalURL == "" {
		opts.InternalURL = opts.PublicURL
	}
	if opts.URLTTL == 0 {
		opts.URLTTL = 24 * time.Hour
	}
	if opts.MaxAttachment == 0 {
		opts.MaxAttachment = 20 << 20
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	s := &Server{
		opts:     opts,
		secret:   []byte("fakediscord-cdn-secret"),
		guilds:   map[string]*guild{},
		channels: map[string]*channel{},
		codes:    map[string]string{},
		tokens:   map[string]bool{},
	}
	for _, g := range []*guild{
		{ID: GuildDen, Name: "The Gremlin Den", Members: 12, Owner: true, UserPerm: 0},
		{ID: GuildLAN, Name: "Basement LAN", Members: 6, UserPerm: permManageGuild},
		{ID: GuildTesters, Name: "Mod Pack Testers", Members: 37, UserPerm: permAdministrator},
		{ID: GuildStudy, Name: "Study Hall", Members: 214},
	} {
		s.guilds[g.ID] = g
	}
	s.routes()
	return s
}

// SetInternalURL changes the base used in CDN links (handy with httptest,
// whose URL is only known after start).
func (s *Server) SetInternalURL(u string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.opts.InternalURL = u
	if s.opts.PublicURL == "" {
		s.opts.PublicURL = u
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func (s *Server) routes() {
	m := http.NewServeMux()
	m.HandleFunc("GET /oauth2/authorize", s.authorize)
	m.HandleFunc("POST /api/v10/oauth2/token", s.token)
	m.HandleFunc("GET /api/v10/users/@me", s.me)
	m.HandleFunc("GET /api/v10/users/@me/guilds", s.myGuilds)
	m.HandleFunc("GET /api/v10/guilds/{guild}", s.bot(s.getGuild))
	m.HandleFunc("GET /api/v10/guilds/{guild}/channels", s.bot(s.listChannels))
	m.HandleFunc("POST /api/v10/guilds/{guild}/channels", s.bot(s.createChannel))
	m.HandleFunc("POST /api/v10/channels/{ch}/messages", s.bot(s.rateLimited(s.createMessage)))
	m.HandleFunc("GET /api/v10/channels/{ch}/messages", s.bot(s.listMessages))
	m.HandleFunc("GET /api/v10/channels/{ch}/messages/{msg}", s.bot(s.rateLimited(s.getMessage)))
	m.HandleFunc("DELETE /api/v10/channels/{ch}/messages/{msg}", s.bot(s.deleteMessage))
	m.HandleFunc("POST /api/v10/channels/{ch}/messages/bulk-delete", s.bot(s.bulkDelete))
	m.HandleFunc("GET /cdn/attachments/{ch}/{msg}/{file}", s.cdn)
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	s.mux = m
}

// --- test helpers ---

// RemoveMessage deletes a message as a guild admin would.
func (s *Server) RemoveMessage(channelID, messageID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ch := s.channels[channelID]; ch != nil {
		delete(ch.Messages, messageID)
	}
}

// MessageCount counts attachment messages in a channel.
func (s *Server) MessageCount(channelID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ch := s.channels[channelID]; ch != nil {
		return len(ch.Messages)
	}
	return 0
}

// TotalMessages counts messages across all channels.
func (s *Server) TotalMessages() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, ch := range s.channels {
		n += len(ch.Messages)
	}
	return n
}

// AddBot puts the bot in a guild without the OAuth dance.
func (s *Server) AddBot(guildID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if g := s.guilds[guildID]; g != nil {
		g.BotIn = true
	}
}

// CreateTextChannel adds a channel directly (for blob store tests).
func (s *Server) CreateTextChannel(guildID, name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := &channel{ID: s.snowflake(), GuildID: guildID, Name: name, Messages: map[string]*message{}}
	s.channels[ch.ID] = ch
	return ch.ID
}

// ChannelNames lists a guild's channel names, sorted.
func (s *Server) ChannelNames(guildID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, ch := range s.channels {
		if ch.GuildID == guildID {
			out = append(out, ch.Name)
		}
	}
	sort.Strings(out)
	return out
}

// --- plumbing ---

func (s *Server) snowflake() string {
	s.seq++
	return strconv.FormatInt((s.opts.Now().UnixMilli()-discordEpoch)<<22|s.seq&0x3fffff, 10)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func apiError(w http.ResponseWriter, status, code int, msg string) {
	writeJSON(w, status, map[string]any{"code": code, "message": msg})
}

func (s *Server) bot(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bot "+s.opts.BotToken {
			apiError(w, http.StatusUnauthorized, 0, "401: Unauthorized")
			return
		}
		w.Header().Set("X-RateLimit-Limit", "5")
		w.Header().Set("X-RateLimit-Remaining", "4")
		w.Header().Set("X-RateLimit-Reset-After", "0.010")
		w.Header().Set("X-RateLimit-Bucket", "fake-"+r.Method+"-"+r.PathValue("ch")+r.PathValue("guild"))
		h(w, r)
	}
}

func (s *Server) rateLimited(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.opts.RateLimitEvery > 0 {
			s.mu.Lock()
			s.reqCount++
			hit := s.reqCount%s.opts.RateLimitEvery == 0
			s.mu.Unlock()
			if hit {
				w.Header().Set("Retry-After", "0.02")
				writeJSON(w, http.StatusTooManyRequests, map[string]any{"message": "You are being rate limited.", "retry_after": 0.02, "global": false})
				return
			}
		}
		h(w, r)
	}
}

// --- OAuth ---

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	redirect, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || redirect.Scheme == "" || q.Get("client_id") != s.opts.ClientID {
		http.Error(w, "fakediscord: bad client_id or redirect_uri", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	s.seq++
	code := fmt.Sprintf("code-%d", s.seq)
	out := redirect.Query()
	out.Set("code", code)
	out.Set("state", q.Get("state"))
	if strings.Contains(q.Get("scope"), "bot") {
		gid := q.Get("guild_id")
		g := s.guilds[gid]
		if g == nil || (!g.Owner && g.UserPerm&(permManageGuild|permAdministrator) == 0) {
			s.mu.Unlock()
			out.Del("code")
			out.Set("error", "access_denied")
			redirect.RawQuery = out.Encode()
			http.Redirect(w, r, redirect.String(), http.StatusFound)
			return
		}
		g.BotIn = true
		s.codes[code] = "bot:" + gid
		out.Set("guild_id", gid)
		out.Set("permissions", q.Get("permissions"))
	} else {
		s.codes[code] = "user"
	}
	s.mu.Unlock()
	redirect.RawQuery = out.Encode()
	http.Redirect(w, r, redirect.String(), http.StatusFound)
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || r.PostForm.Get("client_id") != s.opts.ClientID || r.PostForm.Get("client_secret") != s.opts.ClientSecret {
		apiError(w, http.StatusUnauthorized, 0, "invalid_client")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	code := r.PostForm.Get("code")
	if _, ok := s.codes[code]; !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	delete(s.codes, code)
	s.seq++
	tok := fmt.Sprintf("user-token-%d", s.seq)
	s.tokens[tok] = true
	writeJSON(w, http.StatusOK, map[string]any{"access_token": tok, "token_type": "Bearer", "expires_in": 604800, "scope": "identify guilds"})
}

func (s *Server) bearer(r *http.Request) bool {
	tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	defer s.mu.Unlock()
	return ok && s.tokens[tok]
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Header.Get("Authorization") == "Bot "+s.opts.BotToken:
		writeJSON(w, http.StatusOK, map[string]any{"id": BotID, "username": "Shardbox", "bot": true})
	case s.bearer(r):
		writeJSON(w, http.StatusOK, map[string]any{"id": UserID, "username": "you", "global_name": "You", "avatar": nil})
	default:
		apiError(w, http.StatusUnauthorized, 0, "401: Unauthorized")
	}
}

func (s *Server) myGuilds(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") == "Bot "+s.opts.BotToken {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := []map[string]any{}
		for _, g := range s.sortedGuilds() {
			if g.BotIn {
				out = append(out, map[string]any{"id": g.ID, "name": g.Name, "icon": nil})
			}
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	if !s.bearer(r) {
		apiError(w, http.StatusUnauthorized, 0, "401: Unauthorized")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []map[string]any{}
	for _, g := range s.sortedGuilds() {
		perm := g.UserPerm
		out = append(out, map[string]any{
			"id": g.ID, "name": g.Name, "icon": nil, "owner": g.Owner,
			"permissions": strconv.FormatUint(perm, 10), "approximate_member_count": g.Members,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) sortedGuilds() []*guild {
	gs := make([]*guild, 0, len(s.guilds))
	for _, g := range s.guilds {
		gs = append(gs, g)
	}
	sort.Slice(gs, func(i, j int) bool { return gs[i].ID < gs[j].ID })
	return gs
}

// --- guilds and channels ---

func (s *Server) botGuild(w http.ResponseWriter, id string) *guild {
	g := s.guilds[id]
	switch {
	case g == nil:
		apiError(w, http.StatusNotFound, 10004, "Unknown Guild")
		return nil
	case !g.BotIn:
		apiError(w, http.StatusForbidden, 50001, "Missing Access")
		return nil
	}
	return g
}

func (s *Server) getGuild(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if g := s.botGuild(w, r.PathValue("guild")); g != nil {
		writeJSON(w, http.StatusOK, map[string]any{"id": g.ID, "name": g.Name, "icon": nil})
	}
}

func channelJSON(ch *channel) map[string]any {
	out := map[string]any{"id": ch.ID, "guild_id": ch.GuildID, "name": ch.Name, "type": ch.Type, "topic": ch.Topic}
	if ch.ParentID != "" {
		out["parent_id"] = ch.ParentID
	} else {
		out["parent_id"] = nil
	}
	return out
}

func (s *Server) listChannels(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.botGuild(w, r.PathValue("guild"))
	if g == nil {
		return
	}
	out := []map[string]any{}
	for _, ch := range s.channels {
		if ch.GuildID == g.ID {
			out = append(out, channelJSON(ch))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["id"].(string) < out[j]["id"].(string) })
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createChannel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Type     int    `json:"type"`
		ParentID string `json:"parent_id"`
		Topic    string `json:"topic"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Name == "" {
		apiError(w, http.StatusBadRequest, 50035, "Invalid Form Body")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.botGuild(w, r.PathValue("guild"))
	if g == nil {
		return
	}
	ch := &channel{ID: s.snowflake(), GuildID: g.ID, Name: in.Name, Type: in.Type, ParentID: in.ParentID, Topic: in.Topic, Messages: map[string]*message{}}
	s.channels[ch.ID] = ch
	writeJSON(w, http.StatusCreated, channelJSON(ch))
}

// --- messages ---

func (s *Server) channelFor(w http.ResponseWriter, id string) *channel {
	ch := s.channels[id]
	if ch == nil {
		apiError(w, http.StatusNotFound, 10003, "Unknown Channel")
	}
	return ch
}

func (s *Server) messageJSON(ch *channel, m *message) map[string]any {
	out := map[string]any{"id": m.ID, "channel_id": ch.ID, "content": m.Content, "attachments": []any{}}
	if m.HasFile {
		out["attachments"] = []any{map[string]any{
			"id": m.ID, "filename": m.Filename, "size": len(m.Data), "url": s.signedURL(ch.ID, m.ID, m.Filename),
		}}
	}
	return out
}

func (s *Server) createMessage(w http.ResponseWriter, r *http.Request) {
	m := &message{}
	mediaType, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch mediaType {
	case "application/json":
		var in struct {
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			apiError(w, http.StatusBadRequest, 50035, "Invalid Form Body")
			return
		}
		m.Content = in.Content
	case "multipart/form-data":
		mr := multipart.NewReader(r.Body, params["boundary"])
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				apiError(w, http.StatusBadRequest, 50035, "Invalid Form Body")
				return
			}
			switch {
			case p.FormName() == "payload_json":
				var in struct {
					Content string `json:"content"`
				}
				_ = json.NewDecoder(p).Decode(&in)
				m.Content = in.Content
			case strings.HasPrefix(p.FormName(), "files["):
				data, err := io.ReadAll(io.LimitReader(p, s.opts.MaxAttachment+1))
				if err != nil {
					apiError(w, http.StatusBadRequest, 50035, "Invalid Form Body")
					return
				}
				if int64(len(data)) > s.opts.MaxAttachment {
					apiError(w, http.StatusRequestEntityTooLarge, 40005, "Request entity too large")
					return
				}
				m.Data, m.Filename, m.HasFile = data, p.FileName(), true
			}
		}
	default:
		apiError(w, http.StatusBadRequest, 50035, "Invalid Form Body")
		return
	}
	if m.Content == "" && !m.HasFile {
		apiError(w, http.StatusBadRequest, 50006, "Cannot send an empty message")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := s.channelFor(w, r.PathValue("ch"))
	if ch == nil {
		return
	}
	m.ID = s.snowflake()
	ch.Messages[m.ID] = m
	writeJSON(w, http.StatusOK, s.messageJSON(ch, m))
}

func (s *Server) getMessage(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := s.channelFor(w, r.PathValue("ch"))
	if ch == nil {
		return
	}
	m := ch.Messages[r.PathValue("msg")]
	if m == nil {
		apiError(w, http.StatusNotFound, 10008, "Unknown Message")
		return
	}
	writeJSON(w, http.StatusOK, s.messageJSON(ch, m))
}

func (s *Server) listMessages(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := s.channelFor(w, r.PathValue("ch"))
	if ch == nil {
		return
	}
	ids := make([]string, 0, len(ch.Messages))
	for id := range ch.Messages {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return snowflakeLess(ids[j], ids[i]) })
	out := []map[string]any{}
	for _, id := range ids[:min(limit, len(ids))] {
		out = append(out, s.messageJSON(ch, ch.Messages[id]))
	}
	writeJSON(w, http.StatusOK, out)
}

func snowflakeLess(a, b string) bool {
	x, _ := strconv.ParseUint(a, 10, 64)
	y, _ := strconv.ParseUint(b, 10, 64)
	return x < y
}

func (s *Server) deleteMessage(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := s.channelFor(w, r.PathValue("ch"))
	if ch == nil {
		return
	}
	if ch.Messages[r.PathValue("msg")] == nil {
		apiError(w, http.StatusNotFound, 10008, "Unknown Message")
		return
	}
	delete(ch.Messages, r.PathValue("msg"))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) bulkDelete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Messages []string `json:"messages"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Messages) < 2 || len(in.Messages) > 100 {
		apiError(w, http.StatusBadRequest, 50035, "Invalid Form Body")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := s.channelFor(w, r.PathValue("ch"))
	if ch == nil {
		return
	}
	cutoff := s.opts.Now().Add(-14 * 24 * time.Hour).UnixMilli()
	for _, id := range in.Messages {
		v, _ := strconv.ParseInt(id, 10, 64)
		if (v>>22)+discordEpoch < cutoff {
			apiError(w, http.StatusBadRequest, 50034, "You can only bulk delete messages that are under 14 days old.")
			return
		}
	}
	for _, id := range in.Messages {
		delete(ch.Messages, id)
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- CDN ---

func (s *Server) sign(path string, ex int64) string {
	mac := hmac.New(sha256.New, s.secret)
	_, _ = fmt.Fprintf(mac, "%s|%x", path, ex)
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Server) signedURL(ch, msg, file string) string {
	path := "/cdn/attachments/" + ch + "/" + msg + "/" + url.PathEscape(file)
	now := s.opts.Now()
	ex := now.Add(s.opts.URLTTL).Unix()
	return fmt.Sprintf("%s%s?ex=%x&is=%x&hm=%s&", s.opts.InternalURL, path, ex, now.Unix(), s.sign(path, ex))
}

func (s *Server) cdn(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ex, err := strconv.ParseInt(q.Get("ex"), 16, 64)
	path := "/cdn/attachments/" + r.PathValue("ch") + "/" + r.PathValue("msg") + "/" + url.PathEscape(r.PathValue("file"))
	if err != nil || !hmac.Equal([]byte(q.Get("hm")), []byte(s.sign(path, ex))) {
		http.Error(w, "This content is no longer available.", http.StatusNotFound)
		return
	}
	if s.opts.Now().Unix() >= ex {
		http.Error(w, "This content is no longer available.", http.StatusNotFound)
		return
	}
	s.mu.Lock()
	var data []byte
	if ch := s.channels[r.PathValue("ch")]; ch != nil {
		if m := ch.Messages[r.PathValue("msg")]; m != nil && m.HasFile {
			data = m.Data
		}
	}
	s.mu.Unlock()
	if data == nil {
		http.Error(w, "This content is no longer available.", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}
