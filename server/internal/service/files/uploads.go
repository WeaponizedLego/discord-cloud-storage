package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/chunk"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/crypt"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// UploadTTL is how long a session may stay unfinished before the janitor
// discards it.
const UploadTTL = 24 * time.Hour

// UploadSession is a resumable upload and the chunks it has received.
type UploadSession struct {
	domain.Upload
	Received  []int
	ExpiresAt time.Time
}

// ChunkReceipt confirms a chunk is stored in Discord.
type ChunkReceipt struct {
	Index       int
	Size        int64
	ChannelName string
}

// StartUpload opens a resumable upload of size bytes into folder parent (the
// root when nil). The client then sends each chunk with PutChunk, in any
// order, and finishes with CompleteUpload. Each request carries at most one
// chunk, which keeps request bodies small (Cloudflare caps them at 100 MB).
func (s *Service) StartUpload(ctx context.Context, user domain.UserID, guild domain.GuildID, parent *domain.NodeID, name string, size int64) (UploadSession, error) {
	if err := domain.ValidateName(name); err != nil {
		return UploadSession{}, err
	}
	if size < 0 {
		return UploadSession{}, fmt.Errorf("size must not be negative: %w", domain.ErrInvalid)
	}
	if _, err := s.chunkChannels(ctx, user, guild); err != nil {
		return UploadSession{}, err
	}
	folder, err := s.liveFolder(ctx, user, guild, parent)
	if err != nil {
		return UploadSession{}, err
	}
	id := domain.NodeID(s.cfg.NewID())
	_, wrapped, err := s.keys.NewFileKey(string(id))
	if err != nil {
		return UploadSession{}, err
	}
	u := domain.Upload{
		ID: id, GuildID: guild, OwnerID: user, ParentID: folder.ID, Name: name, Size: size,
		ChunkSize: s.cfg.ChunkSize, ChunkCount: chunk.Count(size, int64(s.cfg.ChunkSize)),
		WrappedKey: wrapped, CreatedAt: s.cfg.Now(),
	}
	if err := s.store.CreateUpload(ctx, u); err != nil {
		return UploadSession{}, err
	}
	return s.session(u, nil), nil
}

func (s *Service) session(u domain.Upload, chunks []domain.Chunk) UploadSession {
	received := make([]int, len(chunks))
	for i, c := range chunks {
		received[i] = c.Index
	}
	return UploadSession{Upload: u, Received: received, ExpiresAt: u.CreatedAt.Add(UploadTTL)}
}

// ownedUpload loads a live session the user owns; anything else is NotFound.
func (s *Service) ownedUpload(ctx context.Context, user domain.UserID, id domain.NodeID) (domain.Upload, error) {
	u, err := s.store.GetUpload(ctx, id)
	if err != nil {
		return u, err
	}
	if u.OwnerID != user || !s.cfg.Now().Before(u.CreatedAt.Add(UploadTTL)) {
		return domain.Upload{}, fmt.Errorf("upload %s: %w", id, domain.ErrNotFound)
	}
	return u, nil
}

// GetUpload returns a session and the chunks it has, so a client can resume.
func (s *Service) GetUpload(ctx context.Context, user domain.UserID, id domain.NodeID) (UploadSession, error) {
	u, err := s.ownedUpload(ctx, user, id)
	if err != nil {
		return UploadSession{}, err
	}
	chunks, err := s.store.UploadChunks(ctx, id)
	if err != nil {
		return UploadSession{}, err
	}
	return s.session(u, chunks), nil
}

// PutChunk seals one chunk and posts it to Discord. body must hold exactly
// the chunk's length. Sending an index again replaces it, so retries are safe.
func (s *Service) PutChunk(ctx context.Context, user domain.UserID, id domain.NodeID, index int, body io.Reader) (ChunkReceipt, error) {
	u, err := s.ownedUpload(ctx, user, id)
	if err != nil {
		return ChunkReceipt{}, err
	}
	if index < 0 || index >= u.ChunkCount {
		return ChunkReceipt{}, fmt.Errorf("chunk %d is outside 0..%d: %w", index, u.ChunkCount-1, domain.ErrInvalid)
	}
	want := u.ChunkLen(index)
	data, err := readExactly(body, want)
	if err != nil {
		return ChunkReceipt{}, fmt.Errorf("chunk %d: %w", index, err)
	}
	chans, err := s.chunkChannels(ctx, user, u.GuildID)
	if err != nil {
		return ChunkReceipt{}, err
	}
	key, err := s.keys.UnwrapFileKey(string(u.ID), u.WrappedKey)
	if err != nil {
		return ChunkReceipt{}, fmt.Errorf("unwrap file key: %w", err)
	}
	sealed, err := crypt.SealChunk(key, string(u.ID), index, data)
	if err != nil {
		return ChunkReceipt{}, err
	}
	ch := chans[index%len(chans)]
	msg, err := s.blobs.Put(ctx, ch.ID, fmt.Sprintf("dcs-%s-%05d.bin", u.ID, index), sealed)
	if err != nil {
		return ChunkReceipt{}, fmt.Errorf("store chunk %d: %w", index, err)
	}
	c := domain.Chunk{NodeID: u.ID, Index: index, Size: want, Ref: domain.ChunkRef{ChannelID: ch.ID, MessageID: msg}}
	if err := s.store.PutUploadChunk(ctx, c); err != nil {
		s.discard(ctx, []domain.Chunk{c})
		return ChunkReceipt{}, err
	}
	return ChunkReceipt{Index: index, Size: want, ChannelName: ch.Name}, nil
}

// readExactly reads exactly n bytes and rejects bodies of any other length.
func readExactly(r io.Reader, n int64) ([]byte, error) {
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("body is shorter than %d bytes: %w", n, domain.ErrInvalid)
		}
		return nil, fmt.Errorf("read body: %w", err)
	}
	var extra [1]byte
	if m, _ := io.ReadFull(r, extra[:]); m > 0 {
		return nil, fmt.Errorf("body is longer than %d bytes: %w", n, domain.ErrInvalid)
	}
	return buf, nil
}

// CompleteUpload turns a session whose chunks have all arrived into a file.
// If the target folder was trashed meanwhile, the file lands in the root.
func (s *Service) CompleteUpload(ctx context.Context, user domain.UserID, id domain.NodeID) (Entry, error) {
	u, err := s.ownedUpload(ctx, user, id)
	if err != nil {
		return Entry{}, err
	}
	chunks, err := s.store.UploadChunks(ctx, id)
	if err != nil {
		return Entry{}, err
	}
	if missing := missingIndexes(chunks, u.ChunkCount); len(missing) > 0 {
		return Entry{}, fmt.Errorf("%d of %d chunks have not arrived (first missing: %d): %w", len(missing), u.ChunkCount, missing[0], domain.ErrConflict)
	}
	folder, err := s.liveFolder(ctx, user, u.GuildID, &u.ParentID)
	if errors.Is(err, domain.ErrNotFound) {
		folder, err = s.root(ctx, user, u.GuildID)
	}
	if err != nil {
		return Entry{}, err
	}
	now := s.cfg.Now()
	n := domain.Node{
		ID: u.ID, GuildID: u.GuildID, OwnerID: user, ParentID: &folder.ID, Kind: domain.KindFile,
		Size: u.Size, ChunkCount: u.ChunkCount, Mime: detectMime(u.Name, nil), WrappedKey: u.WrappedKey,
		CreatedAt: now, UpdatedAt: now,
	}
	for attempt := 0; ; attempt++ {
		taken, err := s.store.ChildNames(ctx, folder.ID)
		if err != nil {
			return Entry{}, err
		}
		n.Name = uniqueName(u.Name, taken)
		err = s.store.CompleteUpload(ctx, n)
		if err == nil {
			break
		}
		if !errors.Is(err, domain.ErrConflict) || attempt > 0 {
			return Entry{}, err
		}
	}
	s.cfg.Log.Info("file stored", "node", n.ID, "bytes", n.Size, "chunks", n.ChunkCount, "via", "upload session")
	return s.entry(ctx, n)
}

func missingIndexes(chunks []domain.Chunk, count int) []int {
	have := make([]bool, count)
	for _, c := range chunks {
		if c.Index < count {
			have[c.Index] = true
		}
	}
	var missing []int
	for i, ok := range have {
		if !ok {
			missing = append(missing, i)
		}
	}
	return missing
}

// AbortUpload cancels a session; its chunks are deleted by the janitor.
func (s *Service) AbortUpload(ctx context.Context, user domain.UserID, id domain.NodeID) error {
	if _, err := s.ownedUpload(ctx, user, id); err != nil {
		return err
	}
	return s.store.DeleteUpload(ctx, id)
}
