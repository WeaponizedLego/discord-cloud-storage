// Package backup copies the encrypted metadata database into each guild's
// manifest channel, so a lost server can be rebuilt from Discord alone with
// the bot token and master key.
//
// A backup is N part messages (the sealed snapshot, split) followed by one
// index message listing them. Restore reads the newest index in the channel.
package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/chunk"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// IndexPrefix starts every index message.
const IndexPrefix = "dcs-backup-index v1\n"

// aad binds sealed snapshots to their purpose.
var aad = []byte("shardbox/metadata-backup/v1")

// Keys seals snapshots. *crypt.Keyring fits.
type Keys interface {
	SealBackup(plain, aad []byte) ([]byte, error)
	OpenBackup(sealed, aad []byte) ([]byte, error)
}

// Config tunes backups.
type Config struct {
	Interval time.Duration
	PartSize int
	Now      func() time.Time
	NewID    func() string
	Log      *slog.Logger
}

// Service runs backups and restores.
type Service struct {
	snap    Snapshotter
	store   Store
	discord Discord
	keys    Keys
	cfg     Config
}

// New returns a Service.
func New(snap Snapshotter, store Store, discord Discord, keys Keys, cfg Config) *Service {
	if cfg.Interval == 0 {
		cfg.Interval = 15 * time.Minute
	}
	if cfg.PartSize == 0 {
		cfg.PartSize = chunk.DefaultSize
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Service{snap: snap, store: store, discord: discord, keys: keys, cfg: cfg}
}

// index is the JSON body of an index message.
type index struct {
	ID        string             `json:"id"`
	CreatedAt time.Time          `json:"created_at"`
	SHA256    string             `json:"sha256"`
	Size      int                `json:"size"`
	Parts     []domain.MessageID `json:"parts"`
}

// RunOnce backs up to every ready guild whose last backup differs. It
// returns how many guilds received a new backup.
func (s *Service) RunOnce(ctx context.Context) (int, error) {
	guilds, err := s.store.ReadyGuilds(ctx)
	if err != nil || len(guilds) == 0 {
		return 0, err
	}
	plain, err := s.snap.Snapshot(ctx)
	if err != nil {
		return 0, fmt.Errorf("snapshot: %w", err)
	}
	sum := sha256.Sum256(plain)
	digest := hex.EncodeToString(sum[:])
	var sealed []byte
	done := 0
	var errs []error
	for _, g := range guilds {
		last, err := s.store.LastBackup(ctx, g.ID)
		if err == nil && last.SHA256 == digest {
			continue
		}
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			errs = append(errs, err)
			continue
		}
		if sealed == nil {
			if sealed, err = s.keys.SealBackup(plain, aad); err != nil {
				return done, err
			}
		}
		if err := s.backupGuild(ctx, g, sealed, digest, len(plain), last); err != nil {
			errs = append(errs, fmt.Errorf("guild %s: %w", g.ID, err))
			continue
		}
		done++
	}
	return done, errors.Join(errs...)
}

func (s *Service) manifest(ctx context.Context, guild domain.GuildID) (domain.ChannelID, error) {
	chs, err := s.store.Channels(ctx, guild)
	if err != nil {
		return "", err
	}
	for _, c := range chs {
		if c.Role == domain.RoleManifest {
			return c.ID, nil
		}
	}
	return "", fmt.Errorf("no manifest channel: %w", domain.ErrNotFound)
}

func (s *Service) backupGuild(ctx context.Context, g domain.Guild, sealed []byte, digest string, size int, last Record) error {
	ch, err := s.manifest(ctx, g.ID)
	if err != nil {
		return err
	}
	idx := index{ID: s.cfg.NewID(), CreatedAt: s.cfg.Now().UTC(), SHA256: digest, Size: size}
	parts := chunk.Count(int64(len(sealed)), int64(s.cfg.PartSize))
	var posted []domain.ChunkRef
	for i := range parts {
		lo := i * s.cfg.PartSize
		hi := min(lo+s.cfg.PartSize, len(sealed))
		msg, err := s.discord.PostFile(ctx, ch, fmt.Sprintf("dcs-backup %s part %d/%d", idx.ID, i+1, parts), fmt.Sprintf("dcs-backup-%s-%03d.bin", idx.ID, i), sealed[lo:hi])
		if err != nil {
			_ = s.store.EnqueueGC(context.WithoutCancel(ctx), posted)
			return err
		}
		posted = append(posted, domain.ChunkRef{ChannelID: ch, MessageID: msg})
		idx.Parts = append(idx.Parts, msg)
	}
	body, err := json.Marshal(idx)
	if err != nil {
		return err
	}
	indexID, err := s.discord.Post(ctx, ch, IndexPrefix+string(body))
	if err != nil {
		_ = s.store.EnqueueGC(context.WithoutCancel(ctx), posted)
		return err
	}
	if err := s.store.SaveBackup(ctx, Record{GuildID: g.ID, IndexMessageID: indexID, SHA256: digest, CreatedAt: idx.CreatedAt}); err != nil {
		return err
	}
	s.cfg.Log.Info("metadata backed up", "guild", g.ID, "bytes", size, "parts", parts)
	if last.IndexMessageID != "" {
		s.retire(ctx, ch, last.IndexMessageID)
	}
	return nil
}

// retire queues a superseded backup's messages for deletion.
func (s *Service) retire(ctx context.Context, ch domain.ChannelID, indexID domain.MessageID) {
	refs := []domain.ChunkRef{{ChannelID: ch, MessageID: indexID}}
	if m, err := s.discord.Message(ctx, ch, indexID); err == nil {
		if idx, err := parseIndex(m.Content); err == nil {
			for _, p := range idx.Parts {
				refs = append(refs, domain.ChunkRef{ChannelID: ch, MessageID: p})
			}
		}
	}
	if err := s.store.EnqueueGC(ctx, refs); err != nil {
		s.cfg.Log.Warn("could not retire old backup", "err", err)
	}
}

func parseIndex(content string) (index, error) {
	body, ok := strings.CutPrefix(content, IndexPrefix)
	if !ok {
		return index{}, errors.New("not a backup index")
	}
	var idx index
	if err := json.Unmarshal([]byte(body), &idx); err != nil {
		return index{}, fmt.Errorf("bad backup index: %w", err)
	}
	return idx, nil
}

// Restore rebuilds the metadata database from the newest backup in a
// guild's manifest channel. It needs only Discord access and the master key.
func (s *Service) Restore(ctx context.Context, guild domain.GuildID, manifestName string) ([]byte, error) {
	ch, err := s.discord.ChannelByName(ctx, guild, manifestName)
	if err != nil {
		return nil, fmt.Errorf("find manifest channel: %w", err)
	}
	msgs, err := s.discord.Recent(ctx, ch, 100)
	if err != nil {
		return nil, err
	}
	for _, m := range msgs {
		idx, err := parseIndex(m.Content)
		if err != nil {
			continue
		}
		var sealed bytes.Buffer
		for _, p := range idx.Parts {
			part, err := s.discord.Get(ctx, domain.ChunkRef{ChannelID: ch, MessageID: p})
			if err != nil {
				return nil, fmt.Errorf("fetch backup part %s: %w", p, err)
			}
			sealed.Write(part)
		}
		plain, err := s.keys.OpenBackup(sealed.Bytes(), aad)
		if err != nil {
			return nil, fmt.Errorf("decrypt backup (wrong master key?): %w", err)
		}
		sum := sha256.Sum256(plain)
		if hex.EncodeToString(sum[:]) != idx.SHA256 {
			return nil, fmt.Errorf("backup checksum mismatch: %w", domain.ErrUpstream)
		}
		return plain, nil
	}
	return nil, fmt.Errorf("no backup found in the newest 100 messages: %w", domain.ErrNotFound)
}

// Run backs up every Interval until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(s.cfg.Interval)
	defer t.Stop()
	for {
		if n, err := s.RunOnce(ctx); err != nil && ctx.Err() == nil {
			s.cfg.Log.Error("backup pass failed", "err", err)
		} else if n > 0 {
			s.cfg.Log.Info("backup pass", "guilds", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
