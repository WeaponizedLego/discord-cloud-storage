package guilds

import (
	"context"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// Store persists guilds, their channels and users' guild memberships.
type Store interface {
	GetGuild(ctx context.Context, id domain.GuildID) (domain.Guild, error)
	UpsertGuild(ctx context.Context, g domain.Guild) error
	Channels(ctx context.Context, guild domain.GuildID) ([]domain.Channel, error)
	ReplaceChannels(ctx context.Context, guild domain.GuildID, chs []domain.Channel) error
	UserGuilds(ctx context.Context, user domain.UserID) ([]domain.UserGuild, error)
	UserGuild(ctx context.Context, user domain.UserID, guild domain.GuildID) (domain.UserGuild, error)
	ConnectedGuildIDs(ctx context.Context) (map[domain.GuildID]bool, error)
	GuildStats(ctx context.Context, guild domain.GuildID) (domain.GuildStats, error)
}

// Discord is the part of the bot API that provisioning needs.
type Discord interface {
	BotUser(ctx context.Context) (domain.UserID, error)
	// Guild returns ErrNotFound if the bot is not in the guild.
	Guild(ctx context.Context, id domain.GuildID) (GuildInfo, error)
	GuildChannels(ctx context.Context, id domain.GuildID) ([]ChannelInfo, error)
	CreateChannel(ctx context.Context, guild domain.GuildID, spec ChannelSpec) (ChannelInfo, error)
}

// GuildInfo is what Discord says about a guild.
type GuildInfo struct {
	ID      domain.GuildID
	Name    string
	IconURL string
}

// Discord channel types we use.
const (
	ChannelText     = 0
	ChannelCategory = 4
)

// ChannelInfo is what Discord says about a channel.
type ChannelInfo struct {
	ID       domain.ChannelID
	Name     string
	Type     int
	ParentID domain.ChannelID
}

// ChannelSpec describes a channel to create.
type ChannelSpec struct {
	Name       string
	Type       int
	ParentID   domain.ChannelID
	Topic      string
	Overwrites []Overwrite
}

// Overwrite types.
const (
	OverwriteRole   = 0
	OverwriteMember = 1
)

// Overwrite is a channel permission overwrite.
type Overwrite struct {
	ID    string
	Type  int
	Allow uint64
	Deny  uint64
}
