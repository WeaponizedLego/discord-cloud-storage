// Package domain holds Shardbox's core types and errors. It imports only the
// standard library and does no I/O.
package domain

import "time"

// Identifiers. Discord IDs are snowflakes kept as strings; node IDs are ours.
type (
	UserID    string
	GuildID   string
	ChannelID string
	MessageID string
	NodeID    string
)

// User is a person signed in with Discord.
type User struct {
	ID          UserID
	Username    string
	DisplayName string
	AvatarURL   string
	CreatedAt   time.Time
}

// UserGuild is a guild the user belongs to, as Discord reported at login.
type UserGuild struct {
	UserID                 UserID
	GuildID                GuildID
	Name                   string
	IconURL                string
	CanManage              bool
	ApproximateMemberCount int
}

// Session is a signed-in browser session.
type Session struct {
	ID        string
	UserID    UserID
	ExpiresAt time.Time
}

// GuildStatus is how far provisioning has come.
type GuildStatus string

const (
	GuildProvisioning GuildStatus = "provisioning"
	GuildReady        GuildStatus = "ready"
	GuildError        GuildStatus = "error"
)

// Guild is a Discord server the bot has joined and that stores files.
type Guild struct {
	ID          GuildID
	Name        string
	IconURL     string
	Status      GuildStatus
	CategoryID  ChannelID
	ConnectedBy UserID
	CreatedAt   time.Time
}

// ChannelRole says what a provisioned channel is for.
type ChannelRole string

const (
	RoleChunks   ChannelRole = "chunks"
	RoleManifest ChannelRole = "manifest"
)

// Channel is a channel the bot created in a guild.
type Channel struct {
	ID       ChannelID
	GuildID  GuildID
	Name     string
	Role     ChannelRole
	Position int
}

// NodeKind separates folders from files.
type NodeKind string

const (
	KindFolder NodeKind = "folder"
	KindFile   NodeKind = "file"
)

// Node is a folder or file in a user's tree inside a guild. A user's root
// folder has no parent.
type Node struct {
	ID         NodeID
	GuildID    GuildID
	OwnerID    UserID
	ParentID   *NodeID
	Name       string
	Kind       NodeKind
	Size       int64
	ChunkCount int
	Mime       string
	// WrappedKey is the file's content key, encrypted with the master key.
	WrappedKey []byte
	Damaged    bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
	TrashedAt  *time.Time
}

// IsRoot reports whether n is a user's root folder.
func (n Node) IsRoot() bool { return n.ParentID == nil }

// ChunkRef points at the Discord message holding one chunk.
type ChunkRef struct {
	ChannelID ChannelID
	MessageID MessageID
}

// Chunk is one encrypted piece of a file.
type Chunk struct {
	NodeID NodeID
	Index  int
	// Size is the plaintext size of this chunk.
	Size    int64
	Ref     ChunkRef
	Missing bool
}

// Share is a public, expiring link to a file.
type Share struct {
	Token     string
	NodeID    NodeID
	ExpiresAt time.Time
	CreatedAt time.Time
}

// GuildStats summarise what a guild stores.
type GuildStats struct {
	Files  int
	Bytes  int64
	Chunks int
}

// Crumb is one step in a folder path.
type Crumb struct {
	ID   NodeID
	Name string
}

// Upload is a resumable upload in progress. Its ID becomes the file's node
// ID on completion, so the content key is wrapped for that ID up front.
type Upload struct {
	ID         NodeID
	GuildID    GuildID
	OwnerID    UserID
	ParentID   NodeID
	Name       string
	Size       int64
	ChunkSize  int
	ChunkCount int
	WrappedKey []byte
	CreatedAt  time.Time
}

// ChunkLen is the exact plaintext length chunk index must have.
func (u Upload) ChunkLen(index int) int64 {
	start := int64(index) * int64(u.ChunkSize)
	return max(min(int64(u.ChunkSize), u.Size-start), 0)
}
