# Deploying to Cloudflare (~$5/month)

```
browser ──▶ Cloudflare Pages (web/dist)
              └─ /api/*, /auth/*  ──service binding──▶  Worker "shardbox-backend"
                                                          └─ Durable Object ──▶ Container (server/Dockerfile)
                                                                                   └─▶ Discord
```

- **Pages** serves the web app. Two tiny Pages Functions forward `/api/*` and
  `/auth/*` to the backend Worker, so everything is one origin: cookies and
  OAuth work unchanged.
- **The backend Worker** keeps exactly one container running the Go server
  (SQLite has a single writer). The container sleeps after 10 idle minutes and
  wakes on the next request.
- **Nothing is kept on Cloudflare's disks.** A container's disk is wiped
  whenever it sleeps. On every boot the server rebuilds its metadata from the
  newest encrypted backup in `#dcs-manifest`, and it backs up again within
  30 seconds of any change. File contents only ever live in Discord.

## Cost

The Workers Paid plan ($5/month) is needed for Containers. It includes
25 GiB-hours of memory, 375 vCPU-minutes, 200 GB-hours of disk and 1 TB of
egress (NA/EU) a month. The `basic` instance (1 GiB) only bills while awake,
so light use stays inside the plan. A daily cron wakes it so the janitor can
empty the trash.

## One-time setup

You need a Cloudflare account on Workers Paid, Docker running locally (wrangler
builds the linux/amd64 image), and a Discord application with a bot.

```bash
cd deploy/cloudflare
npx --yes pnpm@11.28.3 install
npx --yes pnpm@11.28.3 exec wrangler login
```

1. **Create the Pages project** (if `shardbox` is taken, pick another name
   and change `name` in `pages/wrangler.jsonc` to match):

   ```bash
   npx --yes pnpm@11.28.3 exec wrangler pages project create shardbox --production-branch main
   ```

2. **Custom domain.** The site lives at `https://shardbox.soop.dk`
   (`DCS_PUBLIC_URL` in `backend/wrangler.jsonc`). In the Cloudflare
   dashboard: Workers & Pages → shardbox → Custom domains → add
   `shardbox.soop.dk`. If `soop.dk` is a Cloudflare zone the DNS record is
   created for you; otherwise add a `CNAME shardbox → shardbox.pages.dev` at
   your DNS host.

3. **Discord application** "Shardbox" (application ID `1580538253826723881`)
   already has these OAuth2 redirects:
   - `https://shardbox.soop.dk/auth/callback` and `/auth/bot-callback`
   - `http://localhost:3000/auth/callback` and `/auth/bot-callback` (for
     `make up`)

   If the domain ever changes, update both `DCS_PUBLIC_URL` and these.

4. **Secrets.** This prompts for `DISCORD_CLIENT_ID`,
   `DISCORD_CLIENT_SECRET`, `DISCORD_BOT_TOKEN` and `DCS_MASTER_KEY`:

   ```bash
   npx --yes pnpm@11.28.3 run secrets
   ```

   Make the master key with `openssl rand -base64 32` and keep a copy
   somewhere safe. **If you lose it, every file and every backup becomes
   unreadable.**

## Deploy

From the repository root:

```bash
make deploy-backend
```

```bash
make deploy-web
```

The first backend deploy pushes the image, and the container can take a few
minutes to be ready. Open the site, sign in with Discord, pick a server and
invite the bot.

## Good to know

- **Cold starts.** The first request after a sleep waits while the server
  downloads and decrypts its metadata from Discord, usually a few seconds.
- **What a crash can lose.** Up to the last ~30 seconds of metadata changes
  (renames, new folders, finished uploads) if the container dies before its
  next backup. Chunks already in Discord are not lost; an upload that was not
  completed is simply gone.
- **Uploads** use one request per 15 MiB chunk, because Cloudflare caps
  request bodies at 100 MB.
- **Rotating a secret** needs a fresh container: run
  `make deploy-backend` again after changing it.
- **Discord may block Cloudflare IPs.** Discord's API sits behind Cloudflare,
  and hosts with shared outbound IPs have seen bots blocked with "Error 1015".
  If the logs (`npx --yes pnpm@11.28.3 exec wrangler tail -c backend/wrangler.jsonc`)
  show that, this host may not work for the bot.
- **Restoring elsewhere.** The same backups work with `dcs restore` (see the
  root README) if you ever move off Cloudflare.
