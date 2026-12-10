// Command dcs is the Shardbox server.
//
//	dcs                       serve (configured by environment, see .env.example)
//	dcs healthcheck           exit 0 if the local server answers /healthz
//	dcs restore -guild ID -out FILE
//	                          rebuild the metadata database from Discord
package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/adapter/discord"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/app"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/config"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/crypt"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/domain"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/backup"
	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/service/guilds"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "dcs:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		return serve()
	case "healthcheck":
		return healthcheck()
	case "restore":
		return restore(args)
	default:
		return fmt.Errorf("unknown command %q (want serve, healthcheck or restore)", cmd)
	}
}

func logger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogJSON {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

func serve() error {
	cfg, err := config.FromEnv(os.Getenv)
	if err != nil {
		return fmt.Errorf("configuration:\n%w", err)
	}
	log := logger(cfg)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a, err := app.New(ctx, cfg, log, app.Deps{})
	if err != nil {
		return err
	}
	defer a.Close()
	return a.Run(ctx)
}

func healthcheck() error {
	addr := os.Getenv("DCS_HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if strings.HasPrefix(addr, ":") {
		addr = "127.0.0.1" + addr
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("unhealthy: %s", resp.Status)
	}
	return nil
}

func restore(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	guild := fs.String("guild", "", "Discord guild (server) ID that holds the backup")
	out := fs.String("out", "", "where to write the restored database")
	force := fs.Bool("force", false, "overwrite -out if it exists")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *guild == "" || *out == "" {
		return errors.New("usage: dcs restore -guild ID -out FILE [-force]")
	}
	if _, err := os.Stat(*out); err == nil && !*force {
		return fmt.Errorf("%s exists; pass -force to overwrite it", *out)
	}
	key, err := crypt.ParseMasterKey(os.Getenv("DCS_MASTER_KEY"))
	if err != nil {
		return fmt.Errorf("DCS_MASTER_KEY: %w", err)
	}
	keys, err := crypt.NewKeyring(key, rand.Reader)
	if err != nil {
		return err
	}
	base := os.Getenv("DISCORD_API_BASE")
	if base == "" {
		base = discord.DefaultBaseURL
	}
	bot := discord.New(base, os.Getenv("DISCORD_BOT_TOKEN"))
	db, err := backup.New(nil, nil, bot, keys, backup.Config{}).Restore(context.Background(), domain.GuildID(*guild), guilds.ManifestName)
	if err != nil {
		return err
	}
	if err := os.WriteFile(*out, db, 0o600); err != nil {
		return err
	}
	fmt.Printf("restored %d bytes of metadata to %s\n", len(db), *out)
	return nil
}
