# Architecture & folder structure

Status: **built** (2026-12-10). The structure below is what exists; "Changes while building" lists where it differs from the signed-off draft.
Background: [research.md](research.md).

## Changes while building

- **No sqlc, no goose.** Queries are plain `database/sql` in `adapter/sqlite`, tested against a real SQLite file. Migrations are embedded `.sql` files applied by a small runner in `db.go`. Fewer tools, the same safety.
- **Compose overlay instead of a profile.** `compose.fake.yaml` swaps in the fake Discord (`make up-fake`); `make up` uses real Discord.
- **Byte ranges use stored chunk sizes** (`chunk.Locate`), so changing `DCS_CHUNK_SIZE` never breaks old files.
- **Backups don't use pins.** Each backup is N part messages plus one index message; restore reads the newest index in `#dcs-manifest`. Superseded backups go to the janitor's deletion queue. (Discord changed its pins API in 2025, so this avoids depending on it.)
- **No file versions yet.** Uploading a name that already exists creates `name (1).ext`.
- **Resumable uploads (added for Cloudflare).** Browsers start an upload session, PUT each 15 MiB chunk as its own request (any order, retries replace), then complete it. Cloudflare caps request bodies at 100 MB. The one-shot `POST /files` stays for scripts. The janitor discards sessions left unfinished for 24 hours.
- **Discord is also the database's durable home.** With `DCS_RESTORE_ON_BOOT=true`, a server without a database restores the newest backup found in any guild the bot is in. It refuses to start empty if Discord can't be read, so it never overwrites a good backup. "Has anything changed?" compares a digest of the rows, not the file bytes, which SQLite rewrites on reopen. Session IDs are stored hashed, so backups can include sessions and users stay signed in across restarts.
- **Hosting.** The SPA is on Cloudflare Pages, built from `web/`. `web/functions` proxies `/api` and `/auth` to `BACKEND_URL`, so everything stays on one origin. The backend runs on DigitalOcean App Platform, or optionally in a Cloudflare Container behind a Worker (`deploy/cloudflare/backend`). See `deploy/cloudflare/README.md`.
- **Guild provisioning** creates a `shardbox` category, `#shard-00`…`#shard-03` and `#dcs-manifest`, all hidden from `@everyone` and visible only to the bot.

## Decisions so far

| Topic | Decision |
|---|---|
| Purpose | Proof of concept, for fun |
| Server | Go (1.26), **headless**: JSON API plus OAuth redirects only, no HTML rendered by the server |
| Frontend | Separate SPA: Vite + React + TypeScript. It's one client of the API; others (CLI, WebDAV) could come later |
| Runtime | Docker Compose: `docker compose up --build` starts everything |
| Local state | One SQLite file (`/data/dcs.db` on a volume) for metadata only. **All file bytes live in Discord** |
| Chunks | **15 MiB** plaintext per chunk (configurable), one chunk per message |
| Encryption | Server-side AES-256-GCM, a per-file key wrapped by a master key from env, so previews work |
| Guilds | A user can connect guilds; expect everyone to share one. Files are namespaced per user; chunk channels are shared |
| Backup | Encrypted metadata snapshot uploaded to a `#dcs-manifest` channel in each guild, so a lost DB can be rebuilt |
| Discord integration | **REST only, no gateway.** The bot never needs to listen for events: the OAuth callback tells us which guild the bot joined |

---

## Folder structure

```
discord-cloud-storage/
├── compose.yaml                 # server + web
├── compose.fake.yaml            # overlay: adds fakediscord and points the server at it
├── .env.example                 # DISCORD_CLIENT_ID/SECRET, BOT_TOKEN, MASTER_KEY, …
├── Makefile                     # up, down, test, lint, gen: one entry point for humans and CI
├── api/
│   └── openapi.yaml             # THE contract. Go server interfaces and TS types are generated from it
├── docs/
│   ├── research.md
│   └── architecture.md
│
├── server/                      # Go module: github.com/WeaponizedLego/discord-cloud-storage/server
│   ├── Dockerfile               # multi-stage → distroless; targets: server, fakediscord
│   ├── go.mod
│   ├── .golangci.yml            # includes depguard rules that enforce the dependency rule below
│   ├── tools/go.mod             # oapi-codegen + golangci-lint as `go tool`s, kept out of go.mod
│   ├── cmd/
│   │   ├── dcs/main.go          # load config → app.New → app.Run. Nothing else
│   │   └── fakediscord/main.go  # runs testkit/fakediscord as a standalone server (local dev and e2e)
│   └── internal/
│       ├── app/                 # COMPOSITION ROOT: the only package that knows the concrete types.
│       │                        #   wires adapters into services, starts and stops HTTP and the jobs
│       ├── config/              # env → typed, validated Config
│       │
│       ├── domain/              # entities, value objects, domain errors. stdlib only, no I/O
│       │                        #   user.go guild.go node.go filever.go chunkref.go errors.go
│       ├── chunk/               # pure: split a stream into N-byte parts; byte range ↔ chunk math
│       ├── crypt/               # pure: seal/open chunks (AES-GCM), wrap/unwrap file keys
│       │
│       ├── service/             # USE CASES. Each package declares the interfaces it needs (ports.go)
│       │   ├── auth/            #   login via OAuth, sessions, current user
│       │   ├── guilds/          #   connect guild, provision channels, access checks, settings
│       │   ├── files/           #   tree ops, upload, download (with range), trash/restore, previews
│       │   ├── janitor/         #   background job: delete chunk messages of purged files
│       │   └── backup/          #   background job: snapshot metadata → Discord; restore from it
│       │
│       ├── adapter/             # implementations of the ports. Adapters never import each other
│       │   ├── discord/         #   bot REST client: rate-limit buckets, retries, channels, messages,
│       │   │                    #   streamed multipart uploads; implements the BlobStore port
│       │   ├── discordoauth/    #   OAuth2 code exchange, /users/@me, /users/@me/guilds
│       │   ├── sqlite/          #   repositories (plain database/sql) + embedded migrations
│       │   └── httpapi/         #   driving adapter: generated strict handlers, middleware,
│       │                        #   the single domain-error → HTTP-status mapping
│       │
│       └── testkit/             # test-only helpers (imported only from _test.go files and fakediscord)
│           ├── fakes/           #   in-memory BlobStore, repositories, fake clock, deterministic IDs
│           ├── contract/        #   shared test suites every port implementation must pass
│           └── fakediscord/     #   httptest server mimicking the Discord endpoints we use,
│                                #   including 429s, rate-limit headers and expiring signed URLs
│
└── web/
    ├── Dockerfile               # node build → nginx; nginx serves the SPA and proxies /api → server
    ├── nginx.conf
    ├── package.json
    ├── vite.config.ts
    ├── src/
    │   ├── main.tsx
    │   ├── app/                 # router, providers, layout shell
    │   ├── api/                 # generated types (openapi-typescript) + thin typed fetch client
    │   ├── features/            # vertical slices: each owns its components, hooks and tests
    │   │   ├── auth/
    │   │   ├── guilds/
    │   │   └── files/           #   browser, upload queue, previews
    │   └── shared/              # UI primitives, generic hooks, utilities (no feature logic)
    └── e2e/                     # Playwright against `make up-fake` (later)
```

### The dependency rule (enforced by lint, not just by convention)

```
cmd ──► app ──► adapter/* ──► service/* ──► domain, chunk, crypt
                    │              ▲
                    └──implements──┘ (the interfaces declared in service/*/ports.go)
```

- `domain`, `chunk` and `crypt` import only the standard library (plus `x/crypto` if needed).
- `service/*` imports `domain`, `chunk` and `crypt`, **never** `adapter/*`, and never another service's internals.
- `adapter/*` imports `domain` and the port types it implements. Adapters never import each other.
- `app` is the only package that sees everything. `cmd` only calls `app`.
- `testkit` is never imported by production code (except `cmd/fakediscord`).

The point: `service/files` doesn't know Discord exists. It talks to a `BlobStore` interface. In tests that's an in-memory map; in production it's `adapter/discord`. That's why the core logic is fast to test and the Discord-specific parts stay contained.

### Example port (illustrative)

```go
// service/files/ports.go
type BlobStore interface {
    Put(ctx context.Context, name string, size int64, r io.Reader) (domain.ChunkRef, error)
    Open(ctx context.Context, ref domain.ChunkRef) (io.ReadCloser, error)
    Delete(ctx context.Context, refs []domain.ChunkRef) error
}
```

---

## Coding principles

1. **Dependencies point inward.** See the rule above, enforced with `depguard`.
2. **Small interfaces, declared by the consumer.** Accept interfaces, return concrete structs.
3. **No global state.** Everything is injected through constructors, and config is parsed once in `app`.
4. **Stream, don't buffer.** Use `io.Reader`/`io.Writer` end to end. Memory per transfer stays bounded at about one chunk.
5. **`context.Context` first** on everything that does I/O, and cancellation is honoured.
6. **Errors carry meaning.** Wrap with `%w`; domain sentinels (`ErrNotFound`, `ErrForbidden`, `ErrConflict`, …) are mapped to HTTP status in exactly one place.
7. **Time, randomness and IDs are injected** (`Clock`, `IDGen`), so tests are deterministic.
8. **Contract-first API.** Edit `api/openapi.yaml`, then generate the Go server interface (oapi-codegen) and the TS types. No hand-written drift.
9. **SQL is SQL.** Plain `database/sql` queries in one adapter, tested against a real SQLite file. Migrations are embedded and run at startup.
10. **Structured logging** with `log/slog`. No `fmt.Println`, and no secrets or file keys in logs.
11. **Minimal dependencies.** stdlib `net/http` router (Go 1.22+ patterns), pure-Go SQLite (`modernc.org/sqlite`, so no CGO and the image can be distroless), and a hand-rolled Discord REST client (we use about 10 endpoints and need streaming multipart plus our own rate-limit control).

## Testing strategy

| Layer | What | How |
|---|---|---|
| Pure packages | `chunk`, `crypt`, `domain` | Table-driven tests plus **Go fuzzing** (chunk/range math, encrypt round-trips, tamper detection) |
| Services | Use cases | Real logic + `testkit/fakes`. Fast, no I/O, `t.Parallel()` |
| Port contracts | Every `BlobStore` and repository implementation | One shared suite in `testkit/contract`, run against the fake *and* the real adapter, so fakes can't lie |
| Adapters | `sqlite` | A real SQLite DB in `t.TempDir()` |
| | `discord` | Against `fakediscord`: uploads, 429/backoff, expired URLs → re-fetch, deletes |
| HTTP | `httpapi` | `httptest` against the fully wired app with fakes: auth, uploads, range downloads, error mapping |
| Live | Real Discord | Build tag `live` with a test bot token and guild. Never in the default run. The research spike becomes these tests |
| Frontend | Components, features | Vitest + Testing Library, with the API mocked by MSW using the generated types |
| End to end | Whole stack | Playwright against `make up-fake` (the server talks to fakediscord). Added later. Today `internal/app/app_test.go` runs the same flow through the real HTTP stack in Go |

Gate (`make test lint`): `go vet`, `golangci-lint`, `go test -race ./...`, `tsc --noEmit`, `eslint`, `vitest run`.

## Compose shape

```yaml
services:
  server:      # Go API on :8080, SQLite on volume dcs-data:/data, secrets from .env
  web:         # nginx on host :3000, serves the SPA, proxies /api and /auth → server:8080
  fakediscord: # in compose.fake.yaml: server gets DISCORD_API_BASE=http://fakediscord:8081
volumes:
  dcs-data:
```

The browser only ever talks to `web`, so everything is same-origin: session cookies just work, with no CORS.

