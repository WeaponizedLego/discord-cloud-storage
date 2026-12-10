// Package auth signs users in with Discord and manages their sessions.
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// Discord permission bits that allow connecting the bot.
const (
	permAdministrator = 1 << 3
	permManageGuild   = 1 << 5
)

// Config tunes the service.
type Config struct {
	SessionTTL time.Duration
	Now        func() time.Time
	// NewSessionID returns an unguessable session ID.
	NewSessionID func() string
}

// Service implements sign-in and sessions.
type Service struct {
	oauth OAuth
	store Store
	cfg   Config
}

// New returns a Service.
func New(oauth OAuth, store Store, cfg Config) *Service {
	if cfg.SessionTTL == 0 {
		cfg.SessionTTL = 30 * 24 * time.Hour
	}
	return &Service{oauth: oauth, store: store, cfg: cfg}
}

// Login finishes the OAuth code grant: it loads the user and their guilds
// from Discord, stores them, and opens a session.
func (s *Service) Login(ctx context.Context, code, redirectURI string) (domain.Session, error) {
	token, err := s.oauth.Exchange(ctx, code, redirectURI)
	if err != nil {
		return domain.Session{}, fmt.Errorf("exchange code: %w", err)
	}
	me, err := s.oauth.Me(ctx, token)
	if err != nil {
		return domain.Session{}, fmt.Errorf("load user: %w", err)
	}
	gs, err := s.oauth.Guilds(ctx, token)
	if err != nil {
		return domain.Session{}, fmt.Errorf("load guilds: %w", err)
	}
	now := s.cfg.Now()
	user := domain.User{ID: domain.UserID(me.ID), Username: me.Username, DisplayName: me.GlobalName, AvatarURL: me.AvatarURL, CreatedAt: now}
	if user.DisplayName == "" {
		user.DisplayName = me.Username
	}
	if err := s.store.UpsertUser(ctx, user); err != nil {
		return domain.Session{}, err
	}
	ugs := make([]domain.UserGuild, len(gs))
	for i, g := range gs {
		ugs[i] = domain.UserGuild{
			UserID: user.ID, GuildID: domain.GuildID(g.ID), Name: g.Name, IconURL: g.IconURL,
			CanManage:              g.Owner || g.Permissions&(permAdministrator|permManageGuild) != 0,
			ApproximateMemberCount: g.ApproximateMemberCount,
		}
	}
	if err := s.store.ReplaceUserGuilds(ctx, user.ID, ugs); err != nil {
		return domain.Session{}, err
	}
	// Opportunistic cleanup; failure here must not block sign-in.
	_ = s.store.DeleteExpiredSessions(ctx, now)

	// The cookie carries the ID; the database (and its backups in Discord)
	// only ever sees a hash of it.
	sess := domain.Session{ID: s.cfg.NewSessionID(), UserID: user.ID, ExpiresAt: now.Add(s.cfg.SessionTTL)}
	stored := sess
	stored.ID = hashID(sess.ID)
	if err := s.store.CreateSession(ctx, stored); err != nil {
		return domain.Session{}, err
	}
	return sess, nil
}

// Authenticate resolves a session ID to its user.
func (s *Service) Authenticate(ctx context.Context, sessionID string) (domain.User, error) {
	if sessionID == "" {
		return domain.User{}, domain.ErrUnauthorized
	}
	sess, err := s.store.GetSession(ctx, hashID(sessionID))
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, domain.ErrUnauthorized
	}
	if err != nil {
		return domain.User{}, err
	}
	if !s.cfg.Now().Before(sess.ExpiresAt) {
		_ = s.store.DeleteSession(ctx, sess.ID)
		return domain.User{}, fmt.Errorf("session expired: %w", domain.ErrUnauthorized)
	}
	return s.store.GetUser(ctx, sess.UserID)
}

// Logout ends a session.
func (s *Service) Logout(ctx context.Context, sessionID string) error {
	return s.store.DeleteSession(ctx, hashID(sessionID))
}

func hashID(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}
