package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// CreateUpload stores a new upload session.
func (d *DB) CreateUpload(ctx context.Context, u domain.Upload) error {
	_, err := d.db.ExecContext(ctx, `INSERT INTO uploads (id, guild_id, owner_id, parent_id, name, size, chunk_size, chunk_count, wrapped_key, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.GuildID, u.OwnerID, u.ParentID, u.Name, u.Size, u.ChunkSize, u.ChunkCount, u.WrappedKey, ms(u.CreatedAt))
	return conflict(err, "upload")
}

// GetUpload loads an upload session.
func (d *DB) GetUpload(ctx context.Context, id domain.NodeID) (domain.Upload, error) {
	var u domain.Upload
	var created int64
	err := d.db.QueryRowContext(ctx, `SELECT id, guild_id, owner_id, parent_id, name, size, chunk_size, chunk_count, wrapped_key, created_at
		FROM uploads WHERE id = ?`, id).
		Scan(&u.ID, &u.GuildID, &u.OwnerID, &u.ParentID, &u.Name, &u.Size, &u.ChunkSize, &u.ChunkCount, &u.WrappedKey, &created)
	u.CreatedAt = fromMS(created)
	return u, notFound(err, "upload")
}

// UploadChunks lists the chunks an upload has received, in order.
func (d *DB) UploadChunks(ctx context.Context, id domain.NodeID) ([]domain.Chunk, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT upload_id, idx, size, channel_id, message_id FROM upload_chunks WHERE upload_id = ? ORDER BY idx`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Chunk
	for rows.Next() {
		var c domain.Chunk
		if err := rows.Scan(&c.NodeID, &c.Index, &c.Size, &c.Ref.ChannelID, &c.Ref.MessageID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// PutUploadChunk records a received chunk. If the index was already stored
// (a retry), the old message is queued for deletion in the same transaction.
func (d *DB) PutUploadChunk(ctx context.Context, c domain.Chunk) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		var prev domain.ChunkRef
		err := tx.QueryRowContext(ctx, `SELECT channel_id, message_id FROM upload_chunks WHERE upload_id = ? AND idx = ?`, c.NodeID, c.Index).
			Scan(&prev.ChannelID, &prev.MessageID)
		switch {
		case err == nil:
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO gc_queue (channel_id, message_id, enqueued_at) VALUES (?, ?, ?)`,
				prev.ChannelID, prev.MessageID, ms(time.Now())); err != nil {
				return err
			}
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO upload_chunks (upload_id, idx, size, channel_id, message_id) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (upload_id, idx) DO UPDATE SET size = excluded.size, channel_id = excluded.channel_id, message_id = excluded.message_id`,
			c.NodeID, c.Index, c.Size, c.Ref.ChannelID, c.Ref.MessageID)
		if err != nil {
			return fmt.Errorf("record chunk %d: %w", c.Index, notFound(err, "upload"))
		}
		return nil
	})
}

// CompleteUpload turns a session into the file n, moving its chunks over,
// and deletes the session, atomically.
func (d *DB) CompleteUpload(ctx context.Context, n domain.Node) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		if err := insertNode(ctx, tx, n); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO chunks (node_id, idx, size, channel_id, message_id, missing)
			SELECT upload_id, idx, size, channel_id, message_id, 0 FROM upload_chunks WHERE upload_id = ?`, n.ID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM uploads WHERE id = ?`, n.ID)
		return err
	})
}

// DeleteUpload removes a session and queues its chunk messages for deletion.
func (d *DB) DeleteUpload(ctx context.Context, id domain.NodeID) error {
	return d.purgeUploads(ctx, `SELECT id FROM uploads WHERE id = ?`, id)
}

// PurgeStaleUploads discards sessions started before cutoff, queueing their
// chunks for deletion. It returns how many went.
func (d *DB) PurgeStaleUploads(ctx context.Context, cutoff time.Time) (int, error) {
	var n int
	if err := d.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM uploads WHERE created_at < ?`, ms(cutoff)).Scan(&n); err != nil || n == 0 {
		return 0, err
	}
	return n, d.purgeUploads(ctx, `SELECT id FROM uploads WHERE created_at < ?`, ms(cutoff))
}

func (d *DB) purgeUploads(ctx context.Context, selectIDs string, arg any) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO gc_queue (channel_id, message_id, enqueued_at)
			SELECT channel_id, message_id, ? FROM upload_chunks WHERE upload_id IN (`+selectIDs+`)`, ms(time.Now()), arg); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM uploads WHERE id IN (`+selectIDs+`)`, arg)
		return err
	})
}
