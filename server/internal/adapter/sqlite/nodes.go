package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

const nodeCols = `id, guild_id, owner_id, parent_id, name, kind, size, chunk_count, mime, wrapped_key, damaged, created_at, updated_at, trashed_at`

// nodeColsN is nodeCols qualified with the alias n.
var nodeColsN = "n." + strings.ReplaceAll(nodeCols, ", ", ", n.")

func scanNode(s interface{ Scan(...any) error }) (domain.Node, error) {
	var n domain.Node
	var parent sql.NullString
	var created, updated int64
	var trashed sql.NullInt64
	err := s.Scan(&n.ID, &n.GuildID, &n.OwnerID, &parent, &n.Name, &n.Kind, &n.Size, &n.ChunkCount, &n.Mime,
		&n.WrappedKey, &n.Damaged, &created, &updated, &trashed)
	if parent.Valid {
		p := domain.NodeID(parent.String)
		n.ParentID = &p
	}
	n.CreatedAt, n.UpdatedAt, n.TrashedAt = fromMS(created), fromMS(updated), ptrMS(trashed)
	return n, err
}

func (d *DB) queryNodes(ctx context.Context, query string, args ...any) ([]domain.Node, error) {
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Node{}
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func parentArg(p *domain.NodeID) any {
	if p == nil {
		return nil
	}
	return string(*p)
}

// GetNode loads any node, live or trashed.
func (d *DB) GetNode(ctx context.Context, id domain.NodeID) (domain.Node, error) {
	n, err := scanNode(d.db.QueryRowContext(ctx, `SELECT `+nodeCols+` FROM nodes WHERE id = ?`, id))
	return n, notFound(err, "node")
}

// RootFolder returns the user's root folder in a guild.
func (d *DB) RootFolder(ctx context.Context, guild domain.GuildID, owner domain.UserID) (domain.Node, error) {
	n, err := scanNode(d.db.QueryRowContext(ctx, `SELECT `+nodeCols+` FROM nodes WHERE guild_id = ? AND owner_id = ? AND parent_id IS NULL`, guild, owner))
	return n, notFound(err, "root folder")
}

func insertNode(ctx context.Context, x interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, n domain.Node,
) error {
	_, err := x.ExecContext(ctx, `INSERT INTO nodes (`+nodeCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.ID, n.GuildID, n.OwnerID, parentArg(n.ParentID), n.Name, n.Kind, n.Size, n.ChunkCount, n.Mime,
		n.WrappedKey, boolInt(n.Damaged), ms(n.CreatedAt), ms(n.UpdatedAt), nullMS(n.TrashedAt))
	return conflict(err, "node name")
}

// CreateNode inserts a folder (or an empty file).
func (d *DB) CreateNode(ctx context.Context, n domain.Node) error {
	return insertNode(ctx, d.db, n)
}

// CreateFile inserts a file with all its chunks in one transaction.
func (d *DB) CreateFile(ctx context.Context, n domain.Node, chunks []domain.Chunk) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		if err := insertNode(ctx, tx, n); err != nil {
			return err
		}
		for _, c := range chunks {
			if _, err := tx.ExecContext(ctx, `INSERT INTO chunks (node_id, idx, size, channel_id, message_id, missing) VALUES (?, ?, ?, ?, ?, 0)`,
				n.ID, c.Index, c.Size, c.Ref.ChannelID, c.Ref.MessageID); err != nil {
				return fmt.Errorf("insert chunk %d: %w", c.Index, err)
			}
		}
		return nil
	})
}

// UpdateNode saves the mutable fields of a node.
func (d *DB) UpdateNode(ctx context.Context, n domain.Node) error {
	res, err := d.db.ExecContext(ctx, `UPDATE nodes SET parent_id = ?, name = ?, damaged = ?, updated_at = ? WHERE id = ?`,
		parentArg(n.ParentID), n.Name, boolInt(n.Damaged), ms(n.UpdatedAt), n.ID)
	if err != nil {
		return conflict(err, "node name")
	}
	if c, _ := res.RowsAffected(); c == 0 {
		return fmt.Errorf("node %s: %w", n.ID, domain.ErrNotFound)
	}
	return nil
}

// Children lists live children, folders first, then by name.
func (d *DB) Children(ctx context.Context, parent domain.NodeID) ([]domain.Node, error) {
	return d.queryNodes(ctx, `SELECT `+nodeCols+` FROM nodes WHERE parent_id = ? AND trashed_at IS NULL
		ORDER BY kind = 'file', name COLLATE NOCASE`, parent)
}

// ChildNames returns the names of live children.
func (d *DB) ChildNames(ctx context.Context, parent domain.NodeID) (map[string]bool, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT name FROM nodes WHERE parent_id = ? AND trashed_at IS NULL`, parent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out[name] = true
	}
	return out, rows.Err()
}

// Ancestors returns root → id.
func (d *DB) Ancestors(ctx context.Context, id domain.NodeID) ([]domain.Crumb, error) {
	rows, err := d.db.QueryContext(ctx, `
		WITH RECURSIVE up(id, parent_id, name, depth) AS (
			SELECT id, parent_id, name, 0 FROM nodes WHERE id = ?
			UNION ALL
			SELECT n.id, n.parent_id, n.name, up.depth + 1 FROM nodes n JOIN up ON n.id = up.parent_id
		)
		SELECT id, name FROM up ORDER BY depth DESC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Crumb
	for rows.Next() {
		var c domain.Crumb
		if err := rows.Scan(&c.ID, &c.Name); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("node %s: %w", id, domain.ErrNotFound)
	}
	return out, nil
}

// Search finds live nodes whose name contains query (case-insensitive for ASCII).
func (d *DB) Search(ctx context.Context, guild domain.GuildID, owner domain.UserID, query string, limit int) ([]domain.Node, error) {
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query)
	return d.queryNodes(ctx, `SELECT `+nodeCols+` FROM nodes
		WHERE guild_id = ? AND owner_id = ? AND parent_id IS NOT NULL AND trashed_at IS NULL AND name LIKE ? ESCAPE '\'
		ORDER BY kind = 'file', name COLLATE NOCASE LIMIT ?`, guild, owner, "%"+esc+"%", limit)
}

// Recent lists the most recently changed live files.
func (d *DB) Recent(ctx context.Context, guild domain.GuildID, owner domain.UserID, limit int) ([]domain.Node, error) {
	return d.queryNodes(ctx, `SELECT `+nodeCols+` FROM nodes
		WHERE guild_id = ? AND owner_id = ? AND kind = 'file' AND trashed_at IS NULL
		ORDER BY updated_at DESC, id LIMIT ?`, guild, owner, limit)
}

// Trashed lists the top node of each trashed subtree, newest first.
func (d *DB) Trashed(ctx context.Context, guild domain.GuildID, owner domain.UserID) ([]domain.Node, error) {
	return d.queryNodes(ctx, `SELECT `+nodeColsN+` FROM nodes n LEFT JOIN nodes p ON p.id = n.parent_id
		WHERE n.guild_id = ? AND n.owner_id = ? AND n.trashed_at IS NOT NULL
		  AND (p.trashed_at IS NULL OR p.trashed_at <> n.trashed_at)
		ORDER BY n.trashed_at DESC, n.name`, guild, owner)
}

// TrashSubtree marks id and its live descendants as trashed at at.
func (d *DB) TrashSubtree(ctx context.Context, id domain.NodeID, at time.Time) error {
	_, err := d.db.ExecContext(ctx, `
		WITH RECURSIVE sub(id) AS (
			SELECT id FROM nodes WHERE id = ? AND trashed_at IS NULL
			UNION ALL
			SELECT n.id FROM nodes n JOIN sub ON n.parent_id = sub.id WHERE n.trashed_at IS NULL
		)
		UPDATE nodes SET trashed_at = ?, updated_at = ? WHERE id IN (SELECT id FROM sub)`, id, ms(at), ms(at))
	return err
}

// RestoreSubtree un-trashes id and the descendants trashed together with it.
func (d *DB) RestoreSubtree(ctx context.Context, id domain.NodeID) error {
	_, err := d.db.ExecContext(ctx, `
		WITH RECURSIVE sub(id, at) AS (
			SELECT id, trashed_at FROM nodes WHERE id = ? AND trashed_at IS NOT NULL
			UNION ALL
			SELECT n.id, sub.at FROM nodes n JOIN sub ON n.parent_id = sub.id WHERE n.trashed_at = sub.at
		)
		UPDATE nodes SET trashed_at = NULL WHERE id IN (SELECT id FROM sub)`, id)
	return conflict(err, "node name")
}

// FolderTotals sums live file sizes and chunk counts under a folder.
func (d *DB) FolderTotals(ctx context.Context, id domain.NodeID) (int64, int, error) {
	var bytes int64
	var chunks int
	err := d.db.QueryRowContext(ctx, `
		WITH RECURSIVE sub(id) AS (
			SELECT id FROM nodes WHERE id = ?
			UNION ALL
			SELECT n.id FROM nodes n JOIN sub ON n.parent_id = sub.id WHERE n.trashed_at IS NULL
		)
		SELECT COALESCE(SUM(size), 0), COALESCE(SUM(chunk_count), 0) FROM nodes
		WHERE id IN (SELECT id FROM sub) AND kind = 'file' AND trashed_at IS NULL`, id).Scan(&bytes, &chunks)
	return bytes, chunks, err
}

// PurgeTrash deletes subtrees trashed before cutoff and queues their chunk
// messages for deletion.
func (d *DB) PurgeTrash(ctx context.Context, cutoff time.Time) (int, error) {
	const purge = `
		WITH RECURSIVE sub(id) AS (
			SELECT id FROM nodes WHERE trashed_at IS NOT NULL AND trashed_at < ?
			UNION
			SELECT n.id FROM nodes n JOIN sub ON n.parent_id = sub.id
		)`
	var count int
	err := d.tx(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(ctx, purge+` SELECT COUNT(*) FROM sub`, ms(cutoff)).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			return nil
		}
		if _, err := tx.ExecContext(ctx, purge+`
			INSERT OR IGNORE INTO gc_queue (channel_id, message_id, enqueued_at)
			SELECT channel_id, message_id, ? FROM chunks WHERE node_id IN (SELECT id FROM sub)`, ms(cutoff), ms(time.Now())); err != nil {
			return fmt.Errorf("queue chunks: %w", err)
		}
		_, err := tx.ExecContext(ctx, purge+` DELETE FROM nodes WHERE id IN (SELECT id FROM sub)`, ms(cutoff))
		return err
	})
	return count, err
}
