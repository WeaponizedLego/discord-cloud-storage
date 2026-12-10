// Package discord is a small Discord REST client for the bot. It implements
// the blob store, provisioning, janitor and backup ports. It talks REST only:
// Shardbox never needs the gateway.
package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// DefaultBaseURL is Discord's REST API.
const DefaultBaseURL = "https://discord.com/api/v10"

const (
	userAgent   = "DiscordBot (shardbox, 0.1)"
	maxAttempts = 6
	// maxAttachment caps what we read from the CDN: a sealed chunk is
	// 15 MiB + 16 bytes, backups are split to the same size.
	maxAttachment = 24 << 20
)

// Client calls the Discord API as the bot.
type Client struct {
	base  string
	token string
	hc    *http.Client
	log   *slog.Logger
	rl    *limiter
	urls  *urlCache
	now   func() time.Time

	botOnce sync.Once
	botID   domain.UserID
	botErr  error
}

// Option customises a Client.
type Option func(*Client)

// WithHTTPClient sets the HTTP client (tests, proxies).
func WithHTTPClient(hc *http.Client) Option { return func(c *Client) { c.hc = hc } }

// WithLogger sets the logger.
func WithLogger(l *slog.Logger) Option { return func(c *Client) { c.log = l } }

// WithClock sets the time source.
func WithClock(now func() time.Time) Option { return func(c *Client) { c.now = now } }

// New returns a client for the API at base (DefaultBaseURL in production).
func New(base, botToken string, opts ...Option) *Client {
	c := &Client{
		base:  strings.TrimRight(base, "/"),
		token: botToken,
		hc:    &http.Client{Timeout: 2 * time.Minute},
		log:   slog.Default(),
		now:   time.Now,
	}
	for _, o := range opts {
		o(c)
	}
	// Rate limits are about real elapsed time, whatever clock the caller injected.
	c.rl = newLimiter(time.Now)
	c.urls = &urlCache{m: map[domain.MessageID]cachedURL{}}
	return c
}

// APIError is a non-2xx answer from Discord.
type APIError struct {
	Status  int
	Code    int    `json:"code"`
	Message string `json:"message"`
	Method  string
	Route   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("discord %s %s: %d %s (code %d)", e.Method, e.Route, e.Status, e.Message, e.Code)
}

// Unwrap maps Discord statuses onto domain errors.
func (e *APIError) Unwrap() error {
	switch e.Status {
	case http.StatusNotFound:
		return domain.ErrNotFound
	case http.StatusForbidden, http.StatusUnauthorized:
		return domain.ErrForbidden
	default:
		return domain.ErrUpstream
	}
}

// request is one API call; body is rebuilt from bytes on every attempt.
type request struct {
	method      string
	path        string
	body        []byte
	contentType string
	reason      string
}

// do sends r, honouring rate limits and retrying 429s and transient errors.
// If out is non-nil the JSON response is decoded into it.
func (c *Client) do(ctx context.Context, r request, out any) error {
	route := routeKey(r.method, r.path)
	var lastErr error
	for attempt := range maxAttempts {
		if attempt > 0 {
			backoff := time.Duration(250*(1<<(attempt-1))) * time.Millisecond
			if err := sleep(ctx, backoff); err != nil {
				return err
			}
		}
		if err := c.rl.wait(ctx, route); err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, r.method, c.base+r.path, bytes.NewReader(r.body))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bot "+c.token)
		req.Header.Set("User-Agent", userAgent)
		if r.contentType != "" {
			req.Header.Set("Content-Type", r.contentType)
		}
		if r.reason != "" {
			req.Header.Set("X-Audit-Log-Reason", r.reason)
		}
		resp, err := c.hc.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			lastErr = fmt.Errorf("discord %s %s: %w: %w", r.method, route, domain.ErrUpstream, err)
			continue
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if err != nil {
			lastErr = fmt.Errorf("discord %s %s: read body: %w: %w", r.method, route, domain.ErrUpstream, err)
			continue
		}
		c.rl.update(route, resp.Header)

		switch {
		case resp.StatusCode == http.StatusTooManyRequests:
			var rl struct {
				RetryAfter float64 `json:"retry_after"`
				Global     bool    `json:"global"`
			}
			_ = json.Unmarshal(body, &rl)
			if rl.RetryAfter == 0 {
				rl.RetryAfter, _ = strconv.ParseFloat(resp.Header.Get("Retry-After"), 64)
			}
			wait := time.Duration(rl.RetryAfter * float64(time.Second))
			c.rl.limited(route, wait, rl.Global || resp.Header.Get("X-RateLimit-Global") == "true")
			c.log.Warn("discord rate limited", "route", route, "retry_after", wait, "global", rl.Global)
			lastErr = &APIError{Status: resp.StatusCode, Message: "rate limited", Method: r.method, Route: route}
			continue
		case resp.StatusCode >= 500:
			lastErr = &APIError{Status: resp.StatusCode, Message: http.StatusText(resp.StatusCode), Method: r.method, Route: route}
			continue
		case resp.StatusCode >= 300:
			apiErr := &APIError{Status: resp.StatusCode, Method: r.method, Route: route}
			_ = json.Unmarshal(body, apiErr)
			return apiErr
		}
		if out != nil && len(body) > 0 {
			if err := json.Unmarshal(body, out); err != nil {
				return fmt.Errorf("discord %s %s: decode: %w", r.method, route, err)
			}
		}
		return nil
	}
	return lastErr
}

func (c *Client) getJSON(ctx context.Context, path string, out any) error {
	return c.do(ctx, request{method: http.MethodGet, path: path}, out)
}

func (c *Client) sendJSON(ctx context.Context, method, path string, in, out any, reason string) error {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return err
		}
	}
	return c.do(ctx, request{method: method, path: path, body: body, contentType: "application/json", reason: reason}, out)
}

// routeKey groups requests the way Discord buckets them: by method and path,
// keeping the major parameter (channel, guild or webhook ID) and replacing
// other IDs.
func routeKey(method, path string) string {
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if i > 0 && isSnowflake(p) {
			switch parts[i-1] {
			case "channels", "guilds", "webhooks":
			default:
				parts[i] = ":id"
			}
		}
	}
	return method + " " + strings.Join(parts, "/")
}

func isSnowflake(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// --- rate limiting ---

const globalPerSecond = 50

type bucketState struct {
	remaining int
	reset     time.Time
}

// limiter tracks Discord's per-route buckets (learned from response headers)
// and the global per-bot limit.
type limiter struct {
	mu          sync.Mutex
	now         func() time.Time
	routeBucket map[string]string
	buckets     map[string]*bucketState
	globalUntil time.Time
	tokens      float64
	lastRefill  time.Time
}

func newLimiter(now func() time.Time) *limiter {
	return &limiter{
		now:         now,
		routeBucket: map[string]string{},
		buckets:     map[string]*bucketState{},
		tokens:      globalPerSecond,
		lastRefill:  now(),
	}
}

func (l *limiter) bucketFor(route string) *bucketState {
	key := route
	if b, ok := l.routeBucket[route]; ok {
		key = b
	}
	return l.buckets[key]
}

// wait blocks until a request on route may be sent, then reserves it.
func (l *limiter) wait(ctx context.Context, route string) error {
	for {
		l.mu.Lock()
		now := l.now()
		l.tokens = min(globalPerSecond, l.tokens+now.Sub(l.lastRefill).Seconds()*globalPerSecond)
		l.lastRefill = now
		var wait time.Duration
		if now.Before(l.globalUntil) {
			wait = l.globalUntil.Sub(now)
		}
		b := l.bucketFor(route)
		if b != nil && b.remaining <= 0 && now.Before(b.reset) {
			wait = max(wait, b.reset.Sub(now))
		}
		if l.tokens < 1 {
			wait = max(wait, time.Duration((1-l.tokens)/globalPerSecond*float64(time.Second)))
		}
		if wait <= 0 {
			l.tokens--
			if b != nil && b.remaining > 0 {
				b.remaining--
			}
			l.mu.Unlock()
			return nil
		}
		l.mu.Unlock()
		if err := sleep(ctx, wait); err != nil {
			return err
		}
	}
}

// update learns bucket state from response headers.
func (l *limiter) update(route string, h http.Header) {
	remaining, err1 := strconv.Atoi(h.Get("X-RateLimit-Remaining"))
	resetAfter, err2 := strconv.ParseFloat(h.Get("X-RateLimit-Reset-After"), 64)
	if err1 != nil || err2 != nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	key := route
	if b := h.Get("X-RateLimit-Bucket"); b != "" {
		l.routeBucket[route] = b
		key = b
	}
	l.buckets[key] = &bucketState{remaining: remaining, reset: l.now().Add(time.Duration(resetAfter * float64(time.Second)))}
}

// limited records a 429.
func (l *limiter) limited(route string, wait time.Duration, global bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	until := l.now().Add(wait)
	if global {
		l.globalUntil = until
		return
	}
	key := route
	if b, ok := l.routeBucket[route]; ok {
		key = b
	}
	l.buckets[key] = &bucketState{remaining: 0, reset: until}
}

// --- attachment URL cache ---

// cachedURL is a signed CDN URL and when it stops working.
type cachedURL struct {
	url     string
	expires time.Time
}

type urlCache struct {
	mu sync.Mutex
	m  map[domain.MessageID]cachedURL
}

func (u *urlCache) get(id domain.MessageID, now time.Time) (string, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	c, ok := u.m[id]
	if !ok || !now.Before(c.expires) {
		delete(u.m, id)
		return "", false
	}
	return c.url, true
}

func (u *urlCache) put(id domain.MessageID, url string, expires time.Time) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.m) > 10_000 {
		clear(u.m)
	}
	u.m[id] = cachedURL{url: url, expires: expires}
}

func (u *urlCache) drop(id domain.MessageID) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.m, id)
}

var errExpired = errors.New("attachment url expired")
