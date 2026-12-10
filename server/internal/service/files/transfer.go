package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"slices"
	"sync"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/chunk"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/crypt"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// Upload streams body into encrypted chunks, posts them round-robin across
// the guild's chunk channels, and records the file. Memory stays bounded at
// about Concurrency+1 chunks. If anything fails, chunks already posted are
// queued for deletion and nothing is recorded.
func (s *Service) Upload(ctx context.Context, user domain.UserID, guild domain.GuildID, parent *domain.NodeID, name string, body io.Reader) (Entry, error) {
	if err := domain.ValidateName(name); err != nil {
		return Entry{}, err
	}
	chunkChans, err := s.chunkChannels(ctx, user, guild)
	if err != nil {
		return Entry{}, err
	}
	folder, err := s.liveFolder(ctx, user, guild, parent)
	if err != nil {
		return Entry{}, err
	}

	id := domain.NodeID(s.cfg.NewID())
	key, wrapped, err := s.keys.NewFileKey(string(id))
	if err != nil {
		return Entry{}, err
	}
	chunks, size, head, err := s.storeChunks(ctx, id, key, body, chunkChans)
	if err != nil {
		s.discard(ctx, chunks)
		return Entry{}, err
	}

	now := s.cfg.Now()
	n := domain.Node{
		ID: id, GuildID: guild, OwnerID: user, ParentID: &folder.ID, Kind: domain.KindFile,
		Size: size, ChunkCount: len(chunks), Mime: detectMime(name, head), WrappedKey: wrapped,
		CreatedAt: now, UpdatedAt: now,
	}
	// Pick a free name; retry once if another upload took it meanwhile.
	for attempt := 0; ; attempt++ {
		taken, err := s.store.ChildNames(ctx, folder.ID)
		if err != nil {
			s.discard(ctx, chunks)
			return Entry{}, err
		}
		n.Name = uniqueName(name, taken)
		err = s.store.CreateFile(ctx, n, chunks)
		if err == nil {
			break
		}
		if !errors.Is(err, domain.ErrConflict) || attempt > 0 {
			s.discard(ctx, chunks)
			return Entry{}, err
		}
	}
	s.cfg.Log.Info("file stored", "node", n.ID, "bytes", size, "chunks", len(chunks))
	return s.entry(ctx, n)
}

type job struct {
	index int
	data  []byte
}

// storeChunks reads, seals and posts chunks with a small worker pool. It
// returns every chunk it managed to post, even on error, so they can be
// cleaned up.
func (s *Service) storeChunks(ctx context.Context, id domain.NodeID, key crypt.FileKey, body io.Reader, chans []domain.Channel) ([]domain.Chunk, int64, []byte, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	var (
		mu     sync.Mutex
		stored []domain.Chunk
		wg     sync.WaitGroup
	)
	jobs := make(chan job)
	for range s.cfg.Concurrency {
		wg.Go(func() {
			for j := range jobs {
				if ctx.Err() != nil {
					continue
				}
				sealed, err := crypt.SealChunk(key, string(id), j.index, j.data)
				if err != nil {
					cancel(err)
					continue
				}
				ch := chans[j.index%len(chans)]
				msg, err := s.blobs.Put(ctx, ch.ID, fmt.Sprintf("dcs-%s-%05d.bin", id, j.index), sealed)
				if err != nil {
					cancel(fmt.Errorf("store chunk %d: %w", j.index, err))
					continue
				}
				mu.Lock()
				stored = append(stored, domain.Chunk{NodeID: id, Index: j.index, Size: int64(len(j.data)), Ref: domain.ChunkRef{ChannelID: ch.ID, MessageID: msg}})
				mu.Unlock()
			}
		})
	}

	var size int64
	var head []byte
	split := chunk.NewSplitter(body, s.cfg.ChunkSize)
	var readErr error
produce:
	for i := 0; ; i++ {
		data, err := split.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			readErr = fmt.Errorf("read upload: %w", err)
			cancel(readErr)
			break
		}
		if i == 0 {
			head = data[:min(len(data), 512)]
		}
		size += int64(len(data))
		select {
		case jobs <- job{index: i, data: data}:
		case <-ctx.Done():
			break produce
		}
	}
	close(jobs)
	wg.Wait()

	slices.SortFunc(stored, func(a, b domain.Chunk) int { return a.Index - b.Index })
	if err := context.Cause(ctx); err != nil {
		return stored, 0, nil, err
	}
	return stored, size, head, nil
}

// discard queues posted chunks for deletion, even if ctx was cancelled.
func (s *Service) discard(ctx context.Context, chunks []domain.Chunk) {
	if len(chunks) == 0 {
		return
	}
	refs := make([]domain.ChunkRef, len(chunks))
	for i, c := range chunks {
		refs[i] = c.Ref
	}
	if err := s.store.EnqueueGC(context.WithoutCancel(ctx), refs); err != nil {
		s.cfg.Log.Error("could not queue orphaned chunks", "count", len(refs), "err", err)
	}
}

// chunkChannels returns the guild's chunk channels if the user may store files there.
func (s *Service) chunkChannels(ctx context.Context, user domain.UserID, guild domain.GuildID) ([]domain.Channel, error) {
	_, chans, err := s.access.Authorize(ctx, user, guild)
	if err != nil {
		return nil, err
	}
	var out []domain.Channel
	for _, c := range chans {
		if c.Role == domain.RoleChunks {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("guild has no chunk channels; provision it again: %w", domain.ErrConflict)
	}
	return out, nil
}

// detectMime guesses a type from the name, then from the first bytes if any.
func detectMime(name string, head []byte) string {
	if t := mime.TypeByExtension(path.Ext(name)); t != "" {
		return t
	}
	if len(head) == 0 {
		return "application/octet-stream"
	}
	return http.DetectContentType(head)
}

// OpenFile returns a live file the user owns, ready for WriteRange.
func (s *Service) OpenFile(ctx context.Context, user domain.UserID, id domain.NodeID) (domain.Node, error) {
	n, err := s.owned(ctx, user, id)
	if err != nil {
		return n, err
	}
	if n.Kind != domain.KindFile || n.TrashedAt != nil {
		return domain.Node{}, fmt.Errorf("file %s: %w", id, domain.ErrNotFound)
	}
	return n, nil
}

// WriteRange decrypts bytes [from, to] of a file into w, fetching the next
// chunk while the current one is being written.
func (s *Service) WriteRange(ctx context.Context, n domain.Node, from, to int64, w io.Writer) error {
	if n.Size == 0 {
		return nil
	}
	if from < 0 || to < from || to >= n.Size {
		return fmt.Errorf("bytes %d-%d of %d: %w", from, to, n.Size, domain.ErrRangeNotSatisfiable)
	}
	chunks, err := s.store.Chunks(ctx, n.ID)
	if err != nil {
		return err
	}
	sizes := make([]int64, len(chunks))
	for i, c := range chunks {
		sizes[i] = c.Size
	}
	key, err := s.keys.UnwrapFileKey(string(n.ID), n.WrappedKey)
	if err != nil {
		return fmt.Errorf("unwrap file key: %w", err)
	}
	pieces := chunk.Locate(sizes, from, to)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type fetched struct {
		data []byte
		err  error
	}
	ahead := make(chan fetched, 1)
	go func() {
		defer close(ahead)
		for _, p := range pieces {
			data, err := s.fetchChunk(ctx, key, n, chunks[p.Index])
			select {
			case ahead <- fetched{data: data, err: err}:
			case <-ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	i := 0
	for f := range ahead {
		if f.err != nil {
			return f.err
		}
		p := pieces[i]
		if _, err := w.Write(f.data[p.Lo:p.Hi]); err != nil {
			return err
		}
		i++
	}
	return ctx.Err()
}

func (s *Service) fetchChunk(ctx context.Context, key crypt.FileKey, n domain.Node, c domain.Chunk) ([]byte, error) {
	sealed, err := s.blobs.Get(ctx, c.Ref)
	if errors.Is(err, domain.ErrNotFound) {
		s.markMissing(ctx, n.ID, c.Index)
		return nil, fmt.Errorf("chunk %d of %q is gone from Discord: %w", c.Index, n.Name, domain.ErrUpstream)
	}
	if err != nil {
		return nil, fmt.Errorf("fetch chunk %d: %w", c.Index, err)
	}
	plain, err := crypt.OpenChunk(key, string(n.ID), c.Index, sealed)
	if err != nil {
		return nil, fmt.Errorf("chunk %d of %q failed its integrity check: %w", c.Index, n.Name, domain.ErrUpstream)
	}
	if int64(len(plain)) != c.Size {
		return nil, fmt.Errorf("chunk %d is %d bytes, want %d: %w", c.Index, len(plain), c.Size, domain.ErrUpstream)
	}
	return plain, nil
}

func (s *Service) markMissing(ctx context.Context, id domain.NodeID, index int) {
	ctx = context.WithoutCancel(ctx)
	cs, err := s.store.Chunks(ctx, id)
	if err != nil {
		return
	}
	missing := []int{index}
	for _, c := range cs {
		if c.Missing && c.Index != index {
			missing = append(missing, c.Index)
		}
	}
	if err := s.store.SetMissing(ctx, id, missing); err != nil {
		s.cfg.Log.Error("could not record missing chunk", "node", id, "chunk", index, "err", err)
	}
}
