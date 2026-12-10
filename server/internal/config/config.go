// Package config reads and validates settings from the environment, once.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/chunk"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/crypt"
)

// maxChunkSize keeps a sealed chunk plus multipart framing under Discord's
// 20 MiB attachment limit.
const maxChunkSize = 20<<20 - 64<<10

// Config is every setting the server reads.
type Config struct {
	HTTPAddr  string
	DBPath    string
	PublicURL string
	MasterKey []byte

	DiscordClientID     string
	DiscordClientSecret string
	DiscordBotToken     string
	DiscordAPIBase      string
	DiscordAuthorizeURL string

	ChunkSize         int
	ChunkChannels     int
	UploadConcurrency int
	TrashRetention    time.Duration
	JanitorInterval   time.Duration
	BackupInterval    time.Duration
	// RestoreOnBoot rebuilds a missing database from the newest backup in
	// Discord at startup (for hosts with ephemeral disks).
	RestoreOnBoot bool

	LogLevel slog.Level
	LogJSON  bool
}

// FromEnv reads the configuration using getenv (os.Getenv in production).
func FromEnv(getenv func(string) string) (Config, error) {
	r := reader{getenv: getenv}
	c := Config{
		HTTPAddr:            r.str("DCS_HTTP_ADDR", ":8080"),
		DBPath:              r.str("DCS_DB_PATH", "data/dcs.db"),
		PublicURL:           strings.TrimRight(r.str("DCS_PUBLIC_URL", "http://localhost:3000"), "/"),
		DiscordClientID:     r.required("DISCORD_CLIENT_ID"),
		DiscordClientSecret: r.required("DISCORD_CLIENT_SECRET"),
		DiscordBotToken:     r.required("DISCORD_BOT_TOKEN"),
		DiscordAPIBase:      strings.TrimRight(r.str("DISCORD_API_BASE", "https://discord.com/api/v10"), "/"),
		DiscordAuthorizeURL: r.str("DISCORD_AUTHORIZE_URL", "https://discord.com/oauth2/authorize"),
		ChunkSize:           r.int("DCS_CHUNK_SIZE", chunk.DefaultSize),
		ChunkChannels:       r.int("DCS_CHUNK_CHANNELS", 4),
		UploadConcurrency:   r.int("DCS_UPLOAD_CONCURRENCY", 3),
		TrashRetention:      r.duration("DCS_TRASH_RETENTION", 7*24*time.Hour),
		JanitorInterval:     r.duration("DCS_JANITOR_INTERVAL", time.Minute),
		BackupInterval:      r.duration("DCS_BACKUP_INTERVAL", 15*time.Minute),
		LogJSON:             r.str("DCS_LOG_FORMAT", "text") == "json",
		RestoreOnBoot:       r.str("DCS_RESTORE_ON_BOOT", "false") == "true",
	}
	if err := c.LogLevel.UnmarshalText([]byte(r.str("DCS_LOG_LEVEL", "info"))); err != nil {
		r.errs = append(r.errs, fmt.Errorf("DCS_LOG_LEVEL: %w", err))
	}
	if key := r.required("DCS_MASTER_KEY"); key != "" {
		mk, err := crypt.ParseMasterKey(key)
		if err != nil {
			r.errs = append(r.errs, fmt.Errorf("DCS_MASTER_KEY: %w (make one with: openssl rand -base64 32)", err))
		}
		c.MasterKey = mk
	}
	if u, err := url.Parse(c.PublicURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		r.errs = append(r.errs, fmt.Errorf("DCS_PUBLIC_URL %q must be an absolute http(s) URL", c.PublicURL))
	}
	if c.ChunkSize < 1<<20 || c.ChunkSize > maxChunkSize {
		r.errs = append(r.errs, fmt.Errorf("DCS_CHUNK_SIZE must be between 1 MiB and %d bytes", maxChunkSize))
	}
	if c.ChunkChannels < 1 || c.ChunkChannels > 40 {
		r.errs = append(r.errs, errors.New("DCS_CHUNK_CHANNELS must be between 1 and 40"))
	}
	if c.UploadConcurrency < 1 || c.UploadConcurrency > 16 {
		r.errs = append(r.errs, errors.New("DCS_UPLOAD_CONCURRENCY must be between 1 and 16"))
	}
	return c, errors.Join(r.errs...)
}

type reader struct {
	getenv func(string) string
	errs   []error
}

func (r *reader) str(key, def string) string {
	if v := strings.TrimSpace(r.getenv(key)); v != "" {
		return v
	}
	return def
}

func (r *reader) required(key string) string {
	v := strings.TrimSpace(r.getenv(key))
	if v == "" {
		r.errs = append(r.errs, fmt.Errorf("%s is required", key))
	}
	return v
}

func (r *reader) int(key string, def int) int {
	v := r.getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s: %w", key, err))
	}
	return n
}

func (r *reader) duration(key string, def time.Duration) time.Duration {
	v := r.getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s: %w", key, err))
	}
	return d
}
