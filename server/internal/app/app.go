// Package app is the composition root: the only package that knows every
// concrete type. It wires adapters into services and runs them.
package app

import (
	"context"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/adapter/discord"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/adapter/discordoauth"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/adapter/httpapi"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/adapter/sqlite"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/config"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/crypt"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/auth"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/backup"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/files"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/guilds"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/janitor"
)

// App is a wired Shardbox server.
type App struct {
	cfg     config.Config
	log     *slog.Logger
	db      *sqlite.DB
	handler http.Handler
	janitor *janitor.Janitor
	backup  *backup.Service
}

// Deps lets tests swap the outside world.
type Deps struct {
	HTTPClient *http.Client
	Now        func() time.Time
}

// New wires everything. Close the App when done.
func New(ctx context.Context, cfg config.Config, log *slog.Logger, deps Deps) (*App, error) {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.HTTPClient == nil {
		deps.HTTPClient = &http.Client{Timeout: 2 * time.Minute}
	}
	bot := discord.New(cfg.DiscordAPIBase, cfg.DiscordBotToken,
		discord.WithHTTPClient(deps.HTTPClient), discord.WithLogger(log), discord.WithClock(deps.Now))
	keys, err := crypt.NewKeyring(cfg.MasterKey, rand.Reader)
	if err != nil {
		return nil, err
	}
	stateKey, err := hkdf.Key(sha256.New, cfg.MasterKey, nil, "shardbox/oauth-state/v1", 32)
	if err != nil {
		return nil, err
	}
	var restored []backup.Record
	if cfg.RestoreOnBoot {
		if restored, err = restoreIfMissing(ctx, cfg.DBPath, backup.New(nil, nil, bot, keys, backup.Config{Log: log}), log); err != nil {
			return nil, err
		}
	}
	db, err := sqlite.Open(ctx, cfg.DBPath)
	if err != nil {
		return nil, err
	}
	for _, r := range restored {
		if err := db.SaveBackup(ctx, r); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	oauth := discordoauth.New(cfg.DiscordAPIBase, cfg.DiscordClientID, cfg.DiscordClientSecret, deps.HTTPClient)

	authSvc := auth.New(oauth, db, auth.Config{Now: deps.Now, NewSessionID: NewSecret})
	guildSvc := guilds.New(db, bot, guilds.Config{
		ClientID: cfg.DiscordClientID, AuthorizeURL: cfg.DiscordAuthorizeURL,
		BotRedirectURI: cfg.PublicURL + "/auth/bot-callback", ChunkChannels: cfg.ChunkChannels, Now: deps.Now,
	})
	fileSvc := files.New(db, bot, guildSvc, keys, files.Config{
		ChunkSize: cfg.ChunkSize, Concurrency: cfg.UploadConcurrency, PublicURL: cfg.PublicURL,
		Now: deps.Now, NewID: NewID, NewToken: NewSecret, Log: log,
	})
	api := httpapi.New(authSvc, guildSvc, fileSvc, httpapi.Config{
		PublicURL: cfg.PublicURL, ClientID: cfg.DiscordClientID, AuthorizeURL: cfg.DiscordAuthorizeURL,
		StateKey: stateKey, Ping: db.Ping, Log: log, NewState: NewSecret,
	})

	return &App{
		cfg: cfg, log: log, db: db, handler: api.Handler(),
		janitor: janitor.New(db, bot, janitor.Config{Retention: cfg.TrashRetention, Interval: cfg.JanitorInterval, Now: deps.Now, Log: log}),
		backup:  backup.New(db, db, bot, keys, backup.Config{Interval: cfg.BackupInterval, Now: deps.Now, NewID: NewID, Log: log}),
	}, nil
}

// Handler is the HTTP handler (exposed for tests).
func (a *App) Handler() http.Handler { return a.handler }

// Janitor and Backup are exposed so tests can run passes on demand.
func (a *App) Janitor() *janitor.Janitor { return a.janitor }

// Backup returns the backup service.
func (a *App) Backup() *backup.Service { return a.backup }

// Close releases resources.
func (a *App) Close() error { return a.db.Close() }

// Run serves HTTP and runs background jobs until ctx ends, then shuts down
// gracefully.
func (a *App) Run(ctx context.Context) error {
	srv := &http.Server{
		Addr:              a.cfg.HTTPAddr,
		Handler:           a.handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No read/write timeouts: uploads and downloads of big files stream for a long time.
	}
	var wg sync.WaitGroup
	wg.Go(func() { a.janitor.Run(ctx) })
	wg.Go(func() { a.backup.Run(ctx) })

	errc := make(chan error, 1)
	go func() {
		a.log.Info("listening", "addr", a.cfg.HTTPAddr, "public_url", a.cfg.PublicURL)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
		close(errc)
	}()

	var err error
	select {
	case <-ctx.Done():
	case err = <-errc:
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if serr := srv.Shutdown(shutdownCtx); serr != nil {
		err = errors.Join(err, fmt.Errorf("shutdown: %w", serr))
	}
	wg.Wait()

	// Last word: back up whatever changed since the last pass, so a host that
	// stops idle containers (Cloudflare) loses nothing on a clean shutdown.
	bctx, bcancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer bcancel()
	if n, berr := a.backup.RunOnce(bctx); berr != nil {
		err = errors.Join(err, fmt.Errorf("final backup: %w", berr))
	} else if n > 0 {
		a.log.Info("final backup posted", "guilds", n)
	}
	return err
}

// restoreIfMissing rebuilds the database file from Discord when it does not
// exist. It refuses to continue if Discord could not be read, because
// starting empty would later overwrite the real backup.
func restoreIfMissing(ctx context.Context, path string, svc *backup.Service, log *slog.Logger) ([]backup.Record, error) {
	if _, err := os.Stat(path); err == nil {
		return nil, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	r, err := svc.RestoreLatest(ctx, guilds.ManifestName)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		log.Info("no metadata backup in Discord; starting with an empty database")
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("restore metadata from Discord (refusing to start empty and overwrite it later): %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, r.DB, 0o600); err != nil {
		return nil, err
	}
	log.Info("metadata restored from Discord", "guild", r.From, "bytes", len(r.DB))
	return r.Records, nil
}

var idEncoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// NewID returns a random 26-character lowercase ID.
func NewID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return idEncoding.EncodeToString(b)
}

// NewSecret returns 32 random bytes, URL-safe base64 (session IDs, tokens).
func NewSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return strings.TrimRight(base64.URLEncoding.EncodeToString(b), "=")
}
