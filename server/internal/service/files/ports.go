package files

import (
	"context"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/crypt"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// NodeStore persists the folder and file tree.
type NodeStore interface {
	GetNode(ctx context.Context, id domain.NodeID) (domain.Node, error)
	// RootFolder returns ErrNotFound if the user has no root in the guild yet.
	RootFolder(ctx context.Context, guild domain.GuildID, owner domain.UserID) (domain.Node, error)
	// CreateNode returns ErrConflict if a live sibling has the same name.
	CreateNode(ctx context.Context, n domain.Node) error
	// CreateFile stores a file and all its chunks atomically.
	CreateFile(ctx context.Context, n domain.Node, chunks []domain.Chunk) error
	// UpdateNode saves name, parent, damaged and updated time.
	UpdateNode(ctx context.Context, n domain.Node) error
	// Children lists live children of a folder.
	Children(ctx context.Context, parent domain.NodeID) ([]domain.Node, error)
	ChildNames(ctx context.Context, parent domain.NodeID) (map[string]bool, error)
	// Ancestors returns the path from the root down to id, inclusive.
	Ancestors(ctx context.Context, id domain.NodeID) ([]domain.Crumb, error)
	Search(ctx context.Context, guild domain.GuildID, owner domain.UserID, query string, limit int) ([]domain.Node, error)
	Recent(ctx context.Context, guild domain.GuildID, owner domain.UserID, limit int) ([]domain.Node, error)
	// Trashed lists the top of each trashed subtree.
	Trashed(ctx context.Context, guild domain.GuildID, owner domain.UserID) ([]domain.Node, error)
	// TrashSubtree marks id and its live descendants trashed at at.
	TrashSubtree(ctx context.Context, id domain.NodeID, at time.Time) error
	// RestoreSubtree clears the trash mark on id and the descendants trashed with it.
	RestoreSubtree(ctx context.Context, id domain.NodeID) error
	// FolderTotals sums live file sizes and chunk counts under a folder.
	FolderTotals(ctx context.Context, id domain.NodeID) (bytes int64, chunks int, err error)
}

// ChunkStore persists where each chunk lives.
type ChunkStore interface {
	Chunks(ctx context.Context, node domain.NodeID) ([]domain.Chunk, error)
	// SetMissing records exactly which chunks are missing and marks the node
	// damaged if any are.
	SetMissing(ctx context.Context, node domain.NodeID, missing []int) error
}

// ShareStore persists public links. A node has at most one.
type ShareStore interface {
	PutShare(ctx context.Context, s domain.Share) error
	ShareByNode(ctx context.Context, node domain.NodeID) (domain.Share, error)
	ShareByToken(ctx context.Context, token string) (domain.Share, error)
	DeleteShare(ctx context.Context, node domain.NodeID) error
	SharedNodes(ctx context.Context, guild domain.GuildID, owner domain.UserID, now time.Time) ([]domain.Node, error)
	// ActiveShares reports which of ids have an unexpired share.
	ActiveShares(ctx context.Context, ids []domain.NodeID, now time.Time) (map[domain.NodeID]bool, error)
}

// GCQueue schedules chunk messages for deletion by the janitor.
type GCQueue interface {
	EnqueueGC(ctx context.Context, refs []domain.ChunkRef) error
}

// UploadStore persists resumable upload sessions.
type UploadStore interface {
	CreateUpload(ctx context.Context, u domain.Upload) error
	GetUpload(ctx context.Context, id domain.NodeID) (domain.Upload, error)
	UploadChunks(ctx context.Context, id domain.NodeID) ([]domain.Chunk, error)
	// PutUploadChunk records a chunk, queueing any message it replaces for deletion.
	PutUploadChunk(ctx context.Context, c domain.Chunk) error
	// CompleteUpload creates file n from session n.ID's chunks and deletes the session.
	CompleteUpload(ctx context.Context, n domain.Node) error
	// DeleteUpload removes a session and queues its chunks for deletion.
	DeleteUpload(ctx context.Context, id domain.NodeID) error
}

// Store is everything the service persists.
type Store interface {
	NodeStore
	ChunkStore
	ShareStore
	UploadStore
	GCQueue
}

// BlobStore keeps encrypted chunks somewhere (Discord, in production).
type BlobStore interface {
	Put(ctx context.Context, channel domain.ChannelID, filename string, data []byte) (domain.MessageID, error)
	// Get returns ErrNotFound when the message is gone.
	Get(ctx context.Context, ref domain.ChunkRef) ([]byte, error)
	Exists(ctx context.Context, ref domain.ChunkRef) (bool, error)
}

// Access decides whether a user may store files in a guild and returns the
// guild's channels.
type Access interface {
	Authorize(ctx context.Context, user domain.UserID, guild domain.GuildID) (domain.Guild, []domain.Channel, error)
}

// Keys creates and unwraps per-file content keys. *crypt.Keyring fits.
type Keys interface {
	NewFileKey(fileID string) (crypt.FileKey, []byte, error)
	UnwrapFileKey(fileID string, wrapped []byte) (crypt.FileKey, error)
}
