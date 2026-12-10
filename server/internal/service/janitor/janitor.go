// Package janitor empties the trash and deletes orphaned chunk messages from
// Discord in the background.
package janitor

import (
	"context"
	"log/slog"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// Config tunes the janitor.
type Config struct {
	// Retention is how long trashed files wait before their chunks go.
	Retention time.Duration
	// UploadTTL is how long an unfinished upload session may live.
	UploadTTL time.Duration
	Interval  time.Duration
	// Batch caps how many messages one pass deletes.
	Batch int
	Now   func() time.Time
	Log   *slog.Logger
}

// Janitor runs cleanup passes.
type Janitor struct {
	store   Store
	deleter Deleter
	cfg     Config
}

// New returns a Janitor.
func New(store Store, deleter Deleter, cfg Config) *Janitor {
	if cfg.Retention == 0 {
		cfg.Retention = 7 * 24 * time.Hour
	}
	if cfg.UploadTTL == 0 {
		cfg.UploadTTL = 24 * time.Hour
	}
	if cfg.Interval == 0 {
		cfg.Interval = time.Minute
	}
	if cfg.Batch == 0 {
		cfg.Batch = 500
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Janitor{store: store, deleter: deleter, cfg: cfg}
}

// Result summarises one pass.
type Result struct {
	Purged    int
	Abandoned int
	Deleted   int
	Failed    int
}

// RunOnce purges expired trash and deletes queued messages.
func (j *Janitor) RunOnce(ctx context.Context) (Result, error) {
	var res Result
	purged, err := j.store.PurgeTrash(ctx, j.cfg.Now().Add(-j.cfg.Retention))
	if err != nil {
		return res, err
	}
	res.Purged = purged
	if res.Abandoned, err = j.store.PurgeStaleUploads(ctx, j.cfg.Now().Add(-j.cfg.UploadTTL)); err != nil {
		return res, err
	}
	refs, err := j.store.NextGC(ctx, j.cfg.Batch)
	if err != nil {
		return res, err
	}
	byChannel := map[domain.ChannelID][]domain.ChunkRef{}
	for _, r := range refs {
		byChannel[r.ChannelID] = append(byChannel[r.ChannelID], r)
	}
	for ch, rs := range byChannel {
		ids := make([]domain.MessageID, len(rs))
		for i, r := range rs {
			ids[i] = r.MessageID
		}
		if err := j.deleter.DeleteMessages(ctx, ch, ids); err != nil {
			j.cfg.Log.Warn("janitor could not delete messages", "channel", ch, "count", len(ids), "err", err)
			res.Failed += len(rs)
			if err := j.store.FailGC(ctx, rs); err != nil {
				return res, err
			}
			continue
		}
		res.Deleted += len(rs)
		if err := j.store.DoneGC(ctx, rs); err != nil {
			return res, err
		}
	}
	return res, nil
}

// Run passes every Interval until ctx ends.
func (j *Janitor) Run(ctx context.Context) {
	t := time.NewTicker(j.cfg.Interval)
	defer t.Stop()
	for {
		res, err := j.RunOnce(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			j.cfg.Log.Error("janitor pass failed", "err", err)
		case res != (Result{}):
			j.cfg.Log.Info("janitor pass", "purged_nodes", res.Purged, "abandoned_uploads", res.Abandoned, "deleted_messages", res.Deleted, "failed", res.Failed)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
