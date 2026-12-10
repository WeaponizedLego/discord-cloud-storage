// Command fakediscord serves the in-memory fake Discord for the offline
// compose stack (compose.fake.yaml). Never point real users at it.
package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/testkit/fakediscord"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	addr := env("FAKE_ADDR", ":8081")
	fake := fakediscord.New(fakediscord.Options{
		PublicURL:    env("FAKE_PUBLIC_URL", "http://localhost:8081"),
		InternalURL:  env("FAKE_INTERNAL_URL", "http://localhost:8081"),
		ClientID:     env("FAKE_CLIENT_ID", "100000000000000001"),
		ClientSecret: env("FAKE_CLIENT_SECRET", "fake-client-secret"),
		BotToken:     env("FAKE_BOT_TOKEN", "fake-bot-token"),
		// The real limit is 20 MiB; keep the fake honest.
		MaxAttachment: 20 << 20,
	})
	slog.Info("fake discord listening", "addr", addr)
	srv := &http.Server{Addr: addr, Handler: fake, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		slog.Error("fake discord stopped", "err", err)
		os.Exit(1)
	}
}
