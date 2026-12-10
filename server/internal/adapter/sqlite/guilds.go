package sqlite

import (
	"context"
	"database/sql"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/backup"
)

const guildCols = `id, name, icon_url, status, category_id, connected_by, created_at`

func scanGuild(s interface{ Scan(...any) error }) (domain.Guild, error) {
	var g domain.Guild
	var created int64
	err := s.Scan(&g.ID, &g.Name, &g.IconURL, &g.Status, &g.CategoryID, &g.ConnectedBy, &created)
	g.CreatedAt = fromMS(created)
	return g, err
}

// GetGuild loads a connected guild.
func (d *DB) GetGuild(ctx context.Context, id domain.GuildID) (domain.Guild, error) {
	g, err := scanGuild(d.db.QueryRowContext(ctx, `SELECT `+guildCols+` FROM guilds WHERE id = ?`, id))
	return g, notFound(err, "guild")
}

// UpsertGuild creates or updates a guild.
func (d *DB) UpsertGuild(ctx context.Context, g domain.Guild) error {
	_, err := d.db.ExecContext(ctx, `
		INSERT INTO guilds (`+guildCols+`) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, icon_url = excluded.icon_url, status = excluded.status,
			category_id = excluded.category_id`,
		g.ID, g.Name, g.IconURL, g.Status, g.CategoryID, g.ConnectedBy, ms(g.CreatedAt))
	return err
}

// Channels lists a guild's provisioned channels in position order.
func (d *DB) Channels(ctx context.Context, guild domain.GuildID) ([]domain.Channel, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT id, guild_id, name, role, position FROM channels WHERE guild_id = ? ORDER BY role, position`, guild)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Channel
	for rows.Next() {
		var c domain.Channel
		if err := rows.Scan(&c.ID, &c.GuildID, &c.Name, &c.Role, &c.Position); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ReplaceChannels swaps a guild's channel list.
func (d *DB) ReplaceChannels(ctx context.Context, guild domain.GuildID, chs []domain.Channel) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM channels WHERE guild_id = ?`, guild); err != nil {
			return err
		}
		for _, c := range chs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO channels (id, guild_id, name, role, position) VALUES (?, ?, ?, ?, ?)`,
				c.ID, guild, c.Name, c.Role, c.Position); err != nil {
				return err
			}
		}
		return nil
	})
}

// ConnectedGuildIDs returns every guild Shardbox knows.
func (d *DB) ConnectedGuildIDs(ctx context.Context) (map[domain.GuildID]bool, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT id FROM guilds`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[domain.GuildID]bool{}
	for rows.Next() {
		var id domain.GuildID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// ReadyGuilds lists fully provisioned guilds.
func (d *DB) ReadyGuilds(ctx context.Context) ([]domain.Guild, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT `+guildCols+` FROM guilds WHERE status = ? ORDER BY id`, domain.GuildReady)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Guild
	for rows.Next() {
		g, err := scanGuild(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// GuildStats sums the live files stored in a guild.
func (d *DB) GuildStats(ctx context.Context, guild domain.GuildID) (domain.GuildStats, error) {
	var s domain.GuildStats
	err := d.db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(size), 0), COALESCE(SUM(chunk_count), 0)
		FROM nodes WHERE guild_id = ? AND kind = ? AND trashed_at IS NULL`, guild, domain.KindFile).
		Scan(&s.Files, &s.Bytes, &s.Chunks)
	return s, err
}

// LastBackup returns the last backup posted to a guild.
func (d *DB) LastBackup(ctx context.Context, guild domain.GuildID) (backup.Record, error) {
	var r backup.Record
	var created int64
	err := d.db.QueryRowContext(ctx, `SELECT guild_id, index_message_id, sha256, created_at FROM backups WHERE guild_id = ?`, guild).
		Scan(&r.GuildID, &r.IndexMessageID, &r.Digest, &created)
	r.CreatedAt = fromMS(created)
	return r, notFound(err, "backup")
}

// SaveBackup records the latest backup of a guild.
func (d *DB) SaveBackup(ctx context.Context, r backup.Record) error {
	_, err := d.db.ExecContext(ctx, `
		INSERT INTO backups (guild_id, index_message_id, sha256, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (guild_id) DO UPDATE SET index_message_id = excluded.index_message_id, sha256 = excluded.sha256, created_at = excluded.created_at`,
		r.GuildID, r.IndexMessageID, r.Digest, ms(r.CreatedAt))
	return err
}
