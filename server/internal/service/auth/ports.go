package auth

import (
	"context"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// OAuth talks to Discord's OAuth2 endpoints on behalf of a user.
type OAuth interface {
	Exchange(ctx context.Context, code, redirectURI string) (accessToken string, err error)
	Me(ctx context.Context, accessToken string) (OAuthUser, error)
	Guilds(ctx context.Context, accessToken string) ([]OAuthGuild, error)
}

// OAuthUser is the user as Discord describes them.
type OAuthUser struct {
	ID         string
	Username   string
	GlobalName string
	AvatarURL  string
}

// OAuthGuild is one of the user's guilds as Discord describes it.
type OAuthGuild struct {
	ID                     string
	Name                   string
	IconURL                string
	Owner                  bool
	Permissions            uint64
	ApproximateMemberCount int
}

// Store persists users, their guild lists and sessions.
type Store interface {
	UpsertUser(ctx context.Context, u domain.User) error
	GetUser(ctx context.Context, id domain.UserID) (domain.User, error)
	ReplaceUserGuilds(ctx context.Context, user domain.UserID, gs []domain.UserGuild) error
	CreateSession(ctx context.Context, s domain.Session) error
	GetSession(ctx context.Context, id string) (domain.Session, error)
	DeleteSession(ctx context.Context, id string) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) error
}
