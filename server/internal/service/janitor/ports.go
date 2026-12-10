package janitor

import (
	"context"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// Store gives the janitor the trash and the deletion queue.
type Store interface {
	// PurgeTrash deletes nodes trashed before cutoff and queues their chunk
	// messages for deletion, atomically. It returns how many nodes went.
	PurgeTrash(ctx context.Context, cutoff time.Time) (int, error)
	// PurgeStaleUploads discards upload sessions started before cutoff and
	// queues their chunk messages for deletion.
	PurgeStaleUploads(ctx context.Context, cutoff time.Time) (int, error)
	NextGC(ctx context.Context, limit int) ([]domain.ChunkRef, error)
	DoneGC(ctx context.Context, refs []domain.ChunkRef) error
	FailGC(ctx context.Context, refs []domain.ChunkRef) error
}

// Deleter removes messages from Discord. Messages that are already gone
// count as deleted.
type Deleter interface {
	DeleteMessages(ctx context.Context, channel domain.ChannelID, ids []domain.MessageID) error
}
