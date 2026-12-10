# Shardbox (discord-cloud-storage)

A super silly, ineffective use of Discord as cloud storage. You sign in with
Discord and pick a server. Every file you upload is split into 15 MiB chunks,
each chunk is encrypted (AES-256-GCM), and each one is posted as a message
attachment in bot-only channels. The server keeps only a small SQLite file of
metadata, and backs that up into Discord too.

> A proof of concept, for fun. Discord's developer policy forbids getting
> around API limits, and this is arguably exactly that. The bot (and your
> files) can be banned at any time. Never keep the only copy of anything here.
> See [docs/discord-policy.md](docs/discord-policy.md) for what Discord's
> terms say and how we limit the risk, and [docs/research.md](docs/research.md).

## Run it

**Offline, with a fake Discord (no setup):**

```bash
make up-fake
```

Then open http://localhost:3000. The fake Discord at :8081 signs you in as
`@you`, with four servers to pick from. Files live in its memory, so they're
gone when it restarts.

**Against real Discord:**

1. Create an application at https://discord.com/developers/applications, add a
   bot, and add these OAuth2 redirects: `http://localhost:3000/auth/callback`
   and `http://localhost:3000/auth/bot-callback`.
2. `cp .env.example .env` and fill it in. Generate the master key with
   `openssl rand -base64 32`, and keep it safe: without it every file is
   unreadable.
3. `make up`, then open http://localhost:3000.

`make down` stops everything. The metadata lives in the `dcs-data` volume.

**Hosted:** the web app is on Cloudflare Pages (built from `web/`), and a
Pages Function forwards `/api` and `/auth` to the Go server on DigitalOcean
App Platform, or on Cloudflare Containers. Both hosts wipe the disk on
redeploy, so the server rebuilds its metadata from the encrypted backup in
Discord on every boot. See [deploy/cloudflare/README.md](deploy/cloudflare/README.md).

## Develop

| | |
|---|---|
| `make test` | Go tests (with `-race`) and web tests |
| `make lint` | golangci-lint (including the dependency rule), ESLint and tsc |
| `make gen` | regenerate the Go server and TS types from `api/openapi.yaml` |
| `cd web && npx pnpm@11.28.3 dev` | Vite on :5173, proxying to a server on :8080 |

pnpm only installs packages that have been published for at least 7 days
(`web/pnpm-workspace.yaml`).

## Recover from a lost database

All metadata is backed up, encrypted, to each server's `#dcs-manifest`
channel (by default every 15 minutes, only when it has changed, and once more
on shutdown). Set `DCS_RESTORE_ON_BOOT=true` and a server with no database
rebuilds itself from the newest backup automatically. To do it by hand, with
the bot token and the master key:

```bash
DCS_MASTER_KEY=... DISCORD_BOT_TOKEN=... docker compose run --rm server restore -guild <server id> -out /data/dcs.db -force
```

## Layout

```
api/openapi.yaml   the HTTP contract (Go server and TS types are generated from it)
deploy/cloudflare/ hosting guide, plus the optional Cloudflare Containers backend
server/            Go: domain, chunk, crypt → services → adapters → app → cmd
web/               React + Vite SPA (three.js and anime.js for the flashy bits)
docs/              research and architecture notes
```

[docs/architecture.md](docs/architecture.md) explains the dependency rule,
which linting enforces, and the testing strategy.
