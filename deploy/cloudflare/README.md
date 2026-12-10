# Hosting: Cloudflare Pages + a backend

```
browser ──▶ https://shardbox.soop.dk  (Cloudflare Pages, built from web/)
              ├─ every page: the static build (web/dist)
              └─ /api/*, /auth/* ──▶ Pages Function (web/functions) ──▶ BACKEND_URL ──▶ Discord
```

The browser only ever talks to `shardbox.soop.dk`. A tiny Pages Function
forwards `/api` and `/auth` to the Go server, so the session cookie and the
Discord OAuth redirects work exactly as they do locally.
`web/public/_routes.json` limits the function to those two prefixes, so page
loads stay free static files.

The backend can run anywhere that runs `server/Dockerfile`. Today that's
DigitalOcean App Platform (option A). Cloudflare Containers is an alternative
(option B).

## Frontend: Cloudflare Pages (from GitHub)

In the Cloudflare dashboard, go to Workers & Pages → Create application →
"Need to use the legacy Pages workflow? **Continue to Pages**" → Import an
existing Git repository → `WeaponizedLego/discord-cloud-storage`.

| Setting | Value |
|---|---|
| Production branch | `main` |
| Framework preset | None |
| Build command | `pnpm run build` |
| Build output directory | `dist` |
| Root directory | `web` |
| Variable `NODE_VERSION` | `24` |
| Variable `BACKEND_URL` | the backend's own address, e.g. `https://shardbox-7pnyx.ondigitalocean.app` (no trailing slash) |

Neither variable is secret: Pages holds no secrets at all. Every push to
`main` redeploys.

**Custom domain:** Pages project → Custom domains → add `shardbox.soop.dk`.
Then, where `soop.dk`'s DNS lives (DigitalOcean), add
`CNAME shardbox → <project>.pages.dev.`

## Backend option A: DigitalOcean App Platform (current)

One **web service** component, and nothing else (no static site: Pages serves
the pages):

| Setting | Value |
|---|---|
| Source directory | `/server` (Dockerfile build) |
| HTTP port / health check | `8080` / `/healthz` |
| Instances | exactly **1** (SQLite has a single writer); no autoscaling |
| Route | `/` (only Pages talks to it) |

Environment variables (mark the secret ones *Encrypt*, scope *Run time*):

| Variable | Value |
|---|---|
| `DISCORD_CLIENT_ID` | `1580538253826723881` |
| `DISCORD_CLIENT_SECRET` | Discord portal → OAuth2 → Reset Secret (encrypt) |
| `DISCORD_BOT_TOKEN` | Discord portal → Bot → Reset Token (encrypt) |
| `DCS_MASTER_KEY` | `openssl rand -base64 32`, with a copy kept safe (encrypt) |
| `DCS_PUBLIC_URL` | `https://shardbox.soop.dk` (the Pages domain, not the DigitalOcean one) |
| `DCS_RESTORE_ON_BOOT` | `true` (App Platform's disk resets on every deploy) |
| `DCS_BACKUP_INTERVAL` | `30s` |

On a deploy, the server rebuilds its metadata from the newest encrypted
backup in `#dcs-manifest`. It backs up within 30 s of any change and once
more on shutdown.

The DigitalOcean address stays publicly reachable, but that's harmless.
Cookies are issued for `shardbox.soop.dk`, and OAuth always returns there.

## Backend option B: Cloudflare Containers (needs Workers Paid, $5/month)

`backend/` holds a Worker plus a Durable Object that runs exactly one
container from `server/Dockerfile`. It sleeps after 10 idle minutes,
restores from Discord on wake, and a daily cron runs the janitor.

```bash
cd deploy/cloudflare
npx --yes pnpm@11.28.3 install
npx --yes pnpm@11.28.3 exec wrangler login
npx --yes pnpm@11.28.3 run deploy:backend   # needs Docker running (builds linux/amd64)
npx --yes pnpm@11.28.3 run secrets          # DISCORD_CLIENT_ID, DISCORD_CLIENT_SECRET, DISCORD_BOT_TOKEN, DCS_MASTER_KEY
```

Then set the Pages project's `BACKEND_URL` to the Worker's
`https://shardbox-backend.<subdomain>.workers.dev` address. Settings for an
ephemeral host (restore on boot, 30 s backups) are built into the Worker.

## Rules that apply either way

- **Run exactly one backend.** Two servers on the same bot would each back up
  their own database to the same Discord servers and overwrite each other.
  Delete the old one before starting another.
- **Discord redirects** (already set on the "Shardbox" app):
  `https://shardbox.soop.dk/auth/callback` and `/auth/bot-callback`, plus the
  `http://localhost:3000` pair for `make up`.
- **Secrets only live on the backend**, never on Pages. The web app reads no
  environment variables, and the build contains none.
- **Uploads** use one request per 15 MiB chunk, which stays under Cloudflare's
  100 MB request limit.
- **Never lose `DCS_MASTER_KEY`.** Without it, every file and every backup is
  unreadable.
