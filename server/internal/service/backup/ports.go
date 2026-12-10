package backup

import (
	"context"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// Snapshotter produces a consistent copy of the metadata database without
// sessions or backup bookkeeping (so unchanged metadata hashes the same).
type Snapshotter interface {
	Snapshot(ctx context.Context) ([]byte, error)
}

// Store knows which guilds to back up to and remembers the last backup.
type Store interface {
	ReadyGuilds(ctx context.Context) ([]domain.Guild, error)
	Channels(ctx context.Context, guild domain.GuildID) ([]domain.Channel, error)
	// LastBackup returns ErrNotFound when the guild has no backup yet.
	LastBackup(ctx context.Context, guild domain.GuildID) (Record, error)
	SaveBackup(ctx context.Context, r Record) error
	// EnqueueGC schedules superseded backup messages for deletion.
	EnqueueGC(ctx context.Context, refs []domain.ChunkRef) error
}

// Discord is the part of the bot API backups need.
type Discord interface {
	PostFile(ctx context.Context, channel domain.ChannelID, content, filename string, data []byte) (domain.MessageID, error)
	Post(ctx context.Context, channel domain.ChannelID, content string) (domain.MessageID, error)
	// Recent returns the newest messages in a channel, newest first.
	Recent(ctx context.Context, channel domain.ChannelID, limit int) ([]Message, error)
	Message(ctx context.Context, channel domain.ChannelID, id domain.MessageID) (Message, error)
	// Get returns the first attachment of a message.
	Get(ctx context.Context, ref domain.ChunkRef) ([]byte, error)
	ChannelByName(ctx context.Context, guild domain.GuildID, name string) (domain.ChannelID, error)
}

// Message is a Discord message's ID and text.
type Message struct {
	ID      domain.MessageID
	Content string
}

// Record is the last backup posted to a guild.
type Record struct {
	GuildID        domain.GuildID
	IndexMessageID domain.MessageID
	SHA256         string
	CreatedAt      time.Time
}
