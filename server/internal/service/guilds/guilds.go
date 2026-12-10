// Package guilds connects Discord servers to Shardbox: inviting the bot,
// provisioning its private channels, and deciding who may use them.
package guilds

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
)

// Discord permission bits.
const (
	PermManageChannels     = 1 << 4
	PermViewChannel        = 1 << 10
	PermSendMessages       = 1 << 11
	PermManageMessages     = 1 << 13
	PermAttachFiles        = 1 << 15
	PermReadMessageHistory = 1 << 16
	PermManageRoles        = 1 << 28

	// botChannelPerms is what the bot needs inside its channels.
	botChannelPerms = PermViewChannel | PermSendMessages | PermManageMessages | PermAttachFiles | PermReadMessageHistory
	// BotPermissions is what the invite asks for.
	BotPermissions = botChannelPerms | PermManageChannels | PermManageRoles
)

// Channel names the bot provisions.
const (
	CategoryName = "shardbox"
	ManifestName = "dcs-manifest"
)

// ChunkChannelName is the name of chunk channel i.
func ChunkChannelName(i int) string { return fmt.Sprintf("shard-%02d", i) }

// Config tunes the service.
type Config struct {
	ClientID       string
	AuthorizeURL   string
	BotRedirectURI string
	ChunkChannels  int
	Now            func() time.Time
}

// Service manages connected guilds.
type Service struct {
	store   Store
	discord Discord
	cfg     Config
}

// New returns a Service.
func New(store Store, discord Discord, cfg Config) *Service {
	if cfg.ChunkChannels <= 0 {
		cfg.ChunkChannels = 4
	}
	return &Service{store: store, discord: discord, cfg: cfg}
}

// Summary is one of the user's guilds and whether Shardbox runs there.
type Summary struct {
	domain.UserGuild
	Connected bool
}

// Overview is a connected guild with its channels and what it stores.
type Overview struct {
	Guild    domain.Guild
	Channels []domain.Channel
	Stats    domain.GuildStats
}

// List returns the user's guilds.
func (s *Service) List(ctx context.Context, user domain.UserID) ([]Summary, error) {
	ugs, err := s.store.UserGuilds(ctx, user)
	if err != nil {
		return nil, err
	}
	connected, err := s.store.ConnectedGuildIDs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, len(ugs))
	for i, g := range ugs {
		out[i] = Summary{UserGuild: g, Connected: connected[g.GuildID]}
	}
	return out, nil
}

func (s *Service) manageable(ctx context.Context, user domain.UserID, guild domain.GuildID) error {
	ug, err := s.store.UserGuild(ctx, user, guild)
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("you are not in guild %s: %w", guild, domain.ErrForbidden)
	}
	if err != nil {
		return err
	}
	if !ug.CanManage {
		return fmt.Errorf("you need Manage Server in %s: %w", ug.Name, domain.ErrForbidden)
	}
	return nil
}

// InviteURL is where the user adds the bot to a guild they manage. state is
// echoed back to the bot callback.
func (s *Service) InviteURL(ctx context.Context, user domain.UserID, guild domain.GuildID, state string) (string, error) {
	if err := s.manageable(ctx, user, guild); err != nil {
		return "", err
	}
	q := url.Values{
		"client_id":            {s.cfg.ClientID},
		"scope":                {"bot"},
		"permissions":          {strconv.FormatUint(BotPermissions, 10)},
		"guild_id":             {string(guild)},
		"disable_guild_select": {"true"},
		"response_type":        {"code"},
		"redirect_uri":         {s.cfg.BotRedirectURI},
		"state":                {state},
	}
	return s.cfg.AuthorizeURL + "?" + q.Encode(), nil
}

// Provision makes sure the bot's category, chunk channels and manifest
// channel exist, creating what is missing. It is idempotent.
func (s *Service) Provision(ctx context.Context, user domain.UserID, guildID domain.GuildID) (Overview, error) {
	if err := s.manageable(ctx, user, guildID); err != nil {
		return Overview{}, err
	}
	info, err := s.discord.Guild(ctx, guildID)
	if err != nil {
		return Overview{}, fmt.Errorf("the bot is not in this server yet: %w", err)
	}
	g, err := s.store.GetGuild(ctx, guildID)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		g = domain.Guild{ID: guildID, ConnectedBy: user, CreatedAt: s.cfg.Now()}
	case err != nil:
		return Overview{}, err
	}
	g.Name, g.IconURL = info.Name, info.IconURL
	if g.Status != domain.GuildReady {
		g.Status = domain.GuildProvisioning
	}
	if err := s.store.UpsertGuild(ctx, g); err != nil {
		return Overview{}, err
	}

	chs, catID, err := s.ensureChannels(ctx, guildID)
	if err != nil {
		g.Status = domain.GuildError
		_ = s.store.UpsertGuild(ctx, g)
		return Overview{}, fmt.Errorf("provision channels: %w", err)
	}
	g.Status, g.CategoryID = domain.GuildReady, catID
	if err := s.store.ReplaceChannels(ctx, guildID, chs); err != nil {
		return Overview{}, err
	}
	if err := s.store.UpsertGuild(ctx, g); err != nil {
		return Overview{}, err
	}
	return s.overview(ctx, g)
}

func (s *Service) ensureChannels(ctx context.Context, guild domain.GuildID) ([]domain.Channel, domain.ChannelID, error) {
	bot, err := s.discord.BotUser(ctx)
	if err != nil {
		return nil, "", err
	}
	existing, err := s.discord.GuildChannels(ctx, guild)
	if err != nil {
		return nil, "", err
	}
	// Nobody but the bot can see the storage channels.
	overwrites := []Overwrite{
		{ID: string(guild), Type: OverwriteRole, Deny: PermViewChannel},
		{ID: string(bot), Type: OverwriteMember, Allow: botChannelPerms},
	}
	find := func(name string, typ int, parent domain.ChannelID) (ChannelInfo, bool) {
		for _, c := range existing {
			if c.Name == name && c.Type == typ && (parent == "" || c.ParentID == parent) {
				return c, true
			}
		}
		return ChannelInfo{}, false
	}
	ensure := func(spec ChannelSpec) (ChannelInfo, error) {
		if c, ok := find(spec.Name, spec.Type, spec.ParentID); ok {
			return c, nil
		}
		c, err := s.discord.CreateChannel(ctx, guild, spec)
		if err != nil {
			return ChannelInfo{}, err
		}
		existing = append(existing, c)
		return c, nil
	}

	cat, err := ensure(ChannelSpec{Name: CategoryName, Type: ChannelCategory, Overwrites: overwrites})
	if err != nil {
		return nil, "", err
	}
	var out []domain.Channel
	for i := range s.cfg.ChunkChannels {
		c, err := ensure(ChannelSpec{
			Name: ChunkChannelName(i), Type: ChannelText, ParentID: cat.ID, Overwrites: overwrites,
			Topic: "Shardbox chunk storage. Every message is an encrypted piece of a file: do not post or delete here.",
		})
		if err != nil {
			return nil, "", err
		}
		out = append(out, domain.Channel{ID: c.ID, GuildID: guild, Name: c.Name, Role: domain.RoleChunks, Position: i})
	}
	m, err := ensure(ChannelSpec{
		Name: ManifestName, Type: ChannelText, ParentID: cat.ID, Overwrites: overwrites,
		Topic: "Shardbox encrypted metadata backups. Needed to recover files if the server loses its database.",
	})
	if err != nil {
		return nil, "", err
	}
	out = append(out, domain.Channel{ID: m.ID, GuildID: guild, Name: m.Name, Role: domain.RoleManifest})
	return out, cat.ID, nil
}

// Get returns a connected guild the user may use.
func (s *Service) Get(ctx context.Context, user domain.UserID, guild domain.GuildID) (Overview, error) {
	if err := s.member(ctx, user, guild); err != nil {
		return Overview{}, err
	}
	g, err := s.store.GetGuild(ctx, guild)
	if err != nil {
		return Overview{}, err
	}
	return s.overview(ctx, g)
}

func (s *Service) overview(ctx context.Context, g domain.Guild) (Overview, error) {
	chs, err := s.store.Channels(ctx, g.ID)
	if err != nil {
		return Overview{}, err
	}
	stats, err := s.store.GuildStats(ctx, g.ID)
	if err != nil {
		return Overview{}, err
	}
	return Overview{Guild: g, Channels: chs, Stats: stats}, nil
}

func (s *Service) member(ctx context.Context, user domain.UserID, guild domain.GuildID) error {
	_, err := s.store.UserGuild(ctx, user, guild)
	if errors.Is(err, domain.ErrNotFound) {
		return fmt.Errorf("you are not in guild %s: %w", guild, domain.ErrForbidden)
	}
	return err
}

// Authorize lets a guild member store files in a ready guild. Everyone in
// the guild may use it; each person's files are namespaced to them.
func (s *Service) Authorize(ctx context.Context, user domain.UserID, guild domain.GuildID) (domain.Guild, []domain.Channel, error) {
	if err := s.member(ctx, user, guild); err != nil {
		return domain.Guild{}, nil, err
	}
	g, err := s.store.GetGuild(ctx, guild)
	if err != nil {
		return domain.Guild{}, nil, err
	}
	if g.Status != domain.GuildReady {
		return domain.Guild{}, nil, fmt.Errorf("guild %s is %s, not ready: %w", g.Name, g.Status, domain.ErrConflict)
	}
	chs, err := s.store.Channels(ctx, guild)
	return g, chs, err
}
