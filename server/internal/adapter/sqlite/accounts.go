package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// UpsertUser creates the user or refreshes their profile.
func (d *DB) UpsertUser(ctx context.Context, u domain.User) error {
	_, err := d.db.ExecContext(ctx, `
		INSERT INTO users (id, username, display_name, avatar_url, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET username = excluded.username, display_name = excluded.display_name, avatar_url = excluded.avatar_url`,
		u.ID, u.Username, u.DisplayName, u.AvatarURL, ms(u.CreatedAt))
	return err
}

// GetUser loads a user.
func (d *DB) GetUser(ctx context.Context, id domain.UserID) (domain.User, error) {
	var u domain.User
	var created int64
	err := d.db.QueryRowContext(ctx, `SELECT id, username, display_name, avatar_url, created_at FROM users WHERE id = ?`, id).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.AvatarURL, &created)
	u.CreatedAt = fromMS(created)
	return u, notFound(err, "user")
}

// ReplaceUserGuilds swaps the user's guild list for gs.
func (d *DB) ReplaceUserGuilds(ctx context.Context, user domain.UserID, gs []domain.UserGuild) error {
	return d.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM user_guilds WHERE user_id = ?`, user); err != nil {
			return err
		}
		for _, g := range gs {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO user_guilds (user_id, guild_id, name, icon_url, can_manage, approx_members) VALUES (?, ?, ?, ?, ?, ?)`,
				user, g.GuildID, g.Name, g.IconURL, boolInt(g.CanManage), g.ApproximateMemberCount); err != nil {
				return err
			}
		}
		return nil
	})
}

const userGuildCols = `user_id, guild_id, name, icon_url, can_manage, approx_members`

func scanUserGuild(s interface{ Scan(...any) error }) (domain.UserGuild, error) {
	var g domain.UserGuild
	err := s.Scan(&g.UserID, &g.GuildID, &g.Name, &g.IconURL, &g.CanManage, &g.ApproximateMemberCount)
	return g, err
}

// UserGuilds lists the guilds the user is in, by name.
func (d *DB) UserGuilds(ctx context.Context, user domain.UserID) ([]domain.UserGuild, error) {
	rows, err := d.db.QueryContext(ctx, `SELECT `+userGuildCols+` FROM user_guilds WHERE user_id = ? ORDER BY name COLLATE NOCASE`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.UserGuild
	for rows.Next() {
		g, err := scanUserGuild(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// UserGuild returns ErrNotFound if the user is not in the guild.
func (d *DB) UserGuild(ctx context.Context, user domain.UserID, guild domain.GuildID) (domain.UserGuild, error) {
	g, err := scanUserGuild(d.db.QueryRowContext(ctx, `SELECT `+userGuildCols+` FROM user_guilds WHERE user_id = ? AND guild_id = ?`, user, guild))
	return g, notFound(err, "user guild")
}

// CreateSession stores a session.
func (d *DB) CreateSession(ctx context.Context, s domain.Session) error {
	_, err := d.db.ExecContext(ctx, `INSERT INTO sessions (id, user_id, expires_at) VALUES (?, ?, ?)`, s.ID, s.UserID, ms(s.ExpiresAt))
	return err
}

// GetSession loads a session, expired or not.
func (d *DB) GetSession(ctx context.Context, id string) (domain.Session, error) {
	var s domain.Session
	var exp int64
	err := d.db.QueryRowContext(ctx, `SELECT id, user_id, expires_at FROM sessions WHERE id = ?`, id).Scan(&s.ID, &s.UserID, &exp)
	s.ExpiresAt = fromMS(exp)
	return s, notFound(err, "session")
}

// DeleteSession removes a session. Deleting a missing session is fine.
func (d *DB) DeleteSession(ctx context.Context, id string) error {
	_, err := d.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, id)
	return err
}

// DeleteExpiredSessions removes sessions that expired before now.
func (d *DB) DeleteExpiredSessions(ctx context.Context, now time.Time) error {
	_, err := d.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, ms(now))
	return err
}
