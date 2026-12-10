package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// Chunks lists a file's chunks in order.
func (d *DB) Chunks(ctx context.Context, node domain.NodeID) ([]domain.Chunk, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT node_id, idx, size, channel_id, message_id, missing FROM chunks WHERE node_id = ? ORDER BY idx`, node)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Chunk
	for rows.Next() {
		var c domain.Chunk
		if err := rows.Scan(&c.NodeID, &c.Index, &c.Size, &c.Ref.ChannelID, &c.Ref.MessageID, &c.Missing); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SetMissing records exactly which chunks are missing and flags the node.
func (d *DB) SetMissing(ctx context.Context, node domain.NodeID, missing []int) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE chunks SET missing = 0 WHERE node_id = ?`, node); err != nil {
			return err
		}
		for _, i := range missing {
			if _, err := tx.ExecContext(ctx, `UPDATE chunks SET missing = 1 WHERE node_id = ? AND idx = ?`, node, i); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, `UPDATE nodes SET damaged = ? WHERE id = ?`, boolInt(len(missing) > 0), node)
		return err
	})
}

// EnqueueGC schedules chunk messages for deletion.
func (d *DB) EnqueueGC(ctx context.Context, refs []domain.ChunkRef) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		now := ms(time.Now())
		for _, r := range refs {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO gc_queue (channel_id, message_id, enqueued_at) VALUES (?, ?, ?)`,
				r.ChannelID, r.MessageID, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// NextGC returns up to limit queued messages, fewest attempts first.
func (d *DB) NextGC(ctx context.Context, limit int) ([]domain.ChunkRef, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT channel_id, message_id FROM gc_queue
		WHERE attempts < 10 ORDER BY attempts, channel_id, enqueued_at LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.ChunkRef
	for rows.Next() {
		var r domain.ChunkRef
		if err := rows.Scan(&r.ChannelID, &r.MessageID); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DoneGC removes deleted messages from the queue.
func (d *DB) DoneGC(ctx context.Context, refs []domain.ChunkRef) error {
	return d.gcEach(ctx, refs, `DELETE FROM gc_queue WHERE channel_id = ? AND message_id = ?`)
}

// FailGC records a failed attempt; entries are given up on after 10.
func (d *DB) FailGC(ctx context.Context, refs []domain.ChunkRef) error {
	return d.gcEach(ctx, refs, `UPDATE gc_queue SET attempts = attempts + 1 WHERE channel_id = ? AND message_id = ?`)
}

func (d *DB) gcEach(ctx context.Context, refs []domain.ChunkRef, stmt string) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		for _, r := range refs {
			if _, err := tx.ExecContext(ctx, stmt, r.ChannelID, r.MessageID); err != nil {
				return err
			}
		}
		return nil
	})
}

// PutShare creates or replaces the node's share.
func (d *DB) PutShare(ctx context.Context, s domain.Share) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM shares WHERE node_id = ?`, s.NodeID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO shares (token, node_id, expires_at, created_at) VALUES (?, ?, ?, ?)`,
			s.Token, s.NodeID, ms(s.ExpiresAt), ms(s.CreatedAt))
		return err
	})
}

func scanShare(row *sql.Row) (domain.Share, error) {
	var s domain.Share
	var exp, created int64
	err := row.Scan(&s.Token, &s.NodeID, &exp, &created)
	s.ExpiresAt, s.CreatedAt = fromMS(exp), fromMS(created)
	return s, notFound(err, "share")
}

// ShareByNode loads a node's share, expired or not.
func (d *DB) ShareByNode(ctx context.Context, node domain.NodeID) (domain.Share, error) {
	return scanShare(d.db.QueryRowContext(ctx, `SELECT token, node_id, expires_at, created_at FROM shares WHERE node_id = ?`, node))
}

// ShareByToken loads a share by its token, expired or not.
func (d *DB) ShareByToken(ctx context.Context, token string) (domain.Share, error) {
	return scanShare(d.db.QueryRowContext(ctx, `SELECT token, node_id, expires_at, created_at FROM shares WHERE token = ?`, token))
}

// DeleteShare revokes a node's share.
func (d *DB) DeleteShare(ctx context.Context, node domain.NodeID) error {
	_, err := d.db.ExecContext(ctx, `DELETE FROM shares WHERE node_id = ?`, node)
	return err
}

// SharedNodes lists live files with an unexpired share.
func (d *DB) SharedNodes(ctx context.Context, guild domain.GuildID, owner domain.UserID, now time.Time) ([]domain.Node, error) {
	return d.queryNodes(ctx, `SELECT `+nodeColsN+` FROM nodes n JOIN shares s ON s.node_id = n.id
		WHERE n.guild_id = ? AND n.owner_id = ? AND n.trashed_at IS NULL AND s.expires_at > ?
		ORDER BY s.created_at DESC`, guild, owner, ms(now))
}

// ActiveShares reports which of ids have an unexpired share.
func (d *DB) ActiveShares(ctx context.Context, ids []domain.NodeID, now time.Time) (map[domain.NodeID]bool, error) {
	out := map[domain.NodeID]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(ids)+1)
	args = append(args, ms(now))
	for _, id := range ids {
		args = append(args, id)
	}
	rows, err := d.db.QueryContext(ctx, `SELECT node_id FROM shares WHERE expires_at > ? AND node_id IN (?`+
		strings.Repeat(", ?", len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id domain.NodeID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
