// Package httpapi is the HTTP transport: the generated strict API
// (api.gen.go from api/openapi.yaml), the OAuth browser routes, and streaming
// downloads. Domain errors become status codes in exactly one place: errors.go.
package httpapi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/auth"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/files"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/guilds"
)

const (
	sessionCookie  = "dcs_session"
	stateCookie    = "dcs_oauth_state"
	sessionMaxAge  = 30 * 24 * time.Hour
	stateMaxAge    = 10 * time.Minute
	healthPath     = "/healthz"
	publicSharesAt = "/api/shares/"
)

// Config configures the transport.
type Config struct {
	// PublicURL is where the web UI is served; OAuth redirects come back here.
	PublicURL string
	// ClientID and AuthorizeURL build Discord sign-in links.
	ClientID     string
	AuthorizeURL string
	// StateKey signs the bot-invite state (derived from the master key).
	StateKey []byte
	// Ping checks dependencies for /healthz.
	Ping func(context.Context) error
	Log  *slog.Logger
	// NewState returns a random OAuth state value.
	NewState func() string
}

// Server holds the services behind the API.
type Server struct {
	auth   *auth.Service
	guilds *guilds.Service
	files  *files.Service
	cfg    Config
	secure bool
}

// New returns a Server.
func New(a *auth.Service, g *guilds.Service, f *files.Service, cfg Config) *Server {
	cfg.PublicURL = strings.TrimRight(cfg.PublicURL, "/")
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Server{auth: a, guilds: g, files: f, cfg: cfg, secure: strings.HasPrefix(cfg.PublicURL, "https://")}
}

// Handler returns the complete HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+healthPath, s.health)
	mux.HandleFunc("GET /auth/login", s.login)
	mux.HandleFunc("GET /auth/callback", s.callback)
	mux.HandleFunc("GET /auth/bot-callback", s.withSession(s.botCallback))
	mux.HandleFunc("POST /auth/logout", s.logout)
	mux.HandleFunc("GET /api/nodes/{nodeId}/content", s.withSession(s.downloadNode))
	mux.HandleFunc("GET /api/shares/{token}/content", s.downloadShared)

	strict := NewStrictHandlerWithOptions(&api{s}, nil, StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			s.writeError(w, r, badRequest(err))
		},
		ResponseErrorHandlerFunc: s.writeError,
	})
	HandlerWithOptions(strict, StdHTTPServerOptions{
		BaseRouter:  mux,
		Middlewares: []MiddlewareFunc{s.requireSession},
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			s.writeError(w, r, badRequest(err))
		},
	})
	return s.recoverer(s.logRequests(securityHeaders(mux)))
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Ping != nil {
		if err := s.cfg.Ping(r.Context()); err != nil {
			http.Error(w, "unhealthy", http.StatusServiceUnavailable)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- sessions ---

type (
	userKey    struct{}
	sessionKey struct{}
)

var errMissingBody = errors.New("request body is required")

func userFrom(ctx context.Context) domain.User {
	u, _ := ctx.Value(userKey{}).(domain.User)
	return u
}

func sessionFrom(ctx context.Context) string {
	s, _ := ctx.Value(sessionKey{}).(string)
	return s
}

func (s *Server) authenticate(r *http.Request) (*http.Request, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return r, domain.ErrUnauthorized
	}
	u, err := s.auth.Authenticate(r.Context(), c.Value)
	if err != nil {
		return r, err
	}
	ctx := context.WithValue(r.Context(), userKey{}, u)
	return r.WithContext(context.WithValue(ctx, sessionKey{}, c.Value)), nil
}

// requireSession guards generated routes, except public share lookups.
func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, publicSharesAt) {
			next.ServeHTTP(w, r)
			return
		}
		r, err := s.authenticate(r)
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r, err := s.authenticate(r)
		if err != nil {
			if strings.HasPrefix(r.URL.Path, "/auth/") {
				http.Redirect(w, r, s.cfg.PublicURL+"/login", http.StatusFound)
				return
			}
			s.writeError(w, r, err)
			return
		}
		next(w, r)
	}
}

func (s *Server) setCookie(w http.ResponseWriter, name, value string, maxAge time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: int(maxAge.Seconds()),
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
	})
}

// inviteState binds a bot invite to the session and guild, so a forged
// callback cannot connect a guild on someone else's behalf.
func (s *Server) inviteState(sessionID string, guild domain.GuildID) string {
	mac := hmac.New(sha256.New, s.cfg.StateKey)
	mac.Write([]byte(sessionID + "|" + string(guild)))
	return hex.EncodeToString(mac.Sum(nil))
}

// --- middleware ---

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += int64(n)
	return n, err
}

// Unwrap lets http.ResponseController reach the real writer (flushing).
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if r.URL.Path == healthPath {
			return
		}
		s.cfg.Log.Info("http", "method", r.Method, "path", r.URL.Path, "status", rec.status, "bytes", rec.bytes, "took", time.Since(start).Round(time.Millisecond))
	})
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(v)
				}
				s.cfg.Log.Error("panic", "value", v, "stack", string(debug.Stack()))
				http.Error(w, `{"code":"internal","message":"internal error"}`, http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
