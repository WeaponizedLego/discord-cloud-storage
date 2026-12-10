package config_test

import (
	"strings"
	"testing"
	"time"

	"github.com/WeaponizedLego/discord-cloud-storage/server/internal/config"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func valid() map[string]string {
	return map[string]string{
		"DISCORD_CLIENT_ID":     "1",
		"DISCORD_CLIENT_SECRET": "s",
		"DISCORD_BOT_TOKEN":     "t",
		"DCS_MASTER_KEY":        "ZGV2LW9ubHktbWFzdGVyLWtleS0zMi1ieXRlcy0hISE=",
	}
}

func TestDefaults(t *testing.T) {
	t.Parallel()
	c, err := config.FromEnv(env(valid()))
	if err != nil {
		t.Fatal(err)
	}
	if c.ChunkSize != 15<<20 || c.ChunkChannels != 4 || c.TrashRetention != 7*24*time.Hour || len(c.MasterKey) != 32 {
		t.Fatalf("defaults = %+v", c)
	}
}

func TestReportsEveryProblemAtOnce(t *testing.T) {
	t.Parallel()
	m := map[string]string{"DCS_MASTER_KEY": "short", "DCS_CHUNK_SIZE": "999999999", "DCS_PUBLIC_URL": "nope"}
	_, err := config.FromEnv(env(m))
	if err == nil {
		t.Fatal("invalid config accepted")
	}
	for _, want := range []string{"DISCORD_CLIENT_ID", "DISCORD_BOT_TOKEN", "DCS_MASTER_KEY", "DCS_CHUNK_SIZE", "DCS_PUBLIC_URL"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %s: %v", want, err)
		}
	}
}
