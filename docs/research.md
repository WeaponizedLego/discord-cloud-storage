# Discord Cloud Storage: research notes

Researched 2026-12-10. The goal: a Dropbox-like web app where you sign in with Discord, connect a Discord server, and a bot stores your files as chunked message attachments in that server.

**Short version:** it works technically, and people have built it before. The real risks are Discord's terms (you could lose the bot, and with it the data) and getting bytes through Discord fast enough. Build it as a fun, self-hosted toy, not as your only copy of anything important.

---

## 1. Discord facts that shape the design

| Thing | Value | Source / confidence |
|---|---|---|
| Upload limit per file (bot) | **20 MiB** default; higher on boosted servers (about 50 MB at Level 2 and 100 MB at Level 3, per user-facing docs) | Official API reference: "The default limit is 20 MiB for all users". Raised from 10 MiB in Aug 2026 |
| Attachments per message | 10 | Long-standing limit. Not re-confirmed this session |
| Max total request size | **Unknown**: test it | Not stated on the pages read |
| Global rate limit | 50 req/s per bot | Official rate-limits doc |
| Per-route limits | Dynamic, per channel. Read the `X-RateLimit-*` headers and never hard-code them | Official rate-limits doc |
| Invalid request limit | 10,000 per 10 min (401/403/429), then a temporary IP ban | Official rate-limits doc |
| Channels per guild | 500 (50 per category) | Long-standing limit. Not in the docs page read |
| Messages per channel | Unlimited | — |
| Message lifetime | Forever, until deleted | — |
| Attachment URLs | **Signed and expiring** (`ex`, `is`, `hm` params, about 24h). Re-fetching the message returns fresh URLs | Official reference, "Signed Attachment CDN URLs" |
| URL refresh endpoint | `POST /attachments/refresh-urls` exists and third-party tools use it, but it is **undocumented**. Don't depend on it | Third-party only |
| Bulk delete | Up to 100 messages at a time, only for messages under 14 days old. Older ones are deleted one by one | Long-standing limit |
| Editing attachments | A PATCH that leaves an attachment out of `attachments` **removes** it | Official reference |

### What this means
- **Chunk size about 19 MiB** (under 20 MiB, leaving room for encryption overhead). Read the guild's boost tier and use bigger chunks when allowed.
- **Never store CDN URLs.** Store `(channel_id, message_id, attachment index)`, and get a fresh URL by fetching the message when you need one. Cache it until `ex`.
- "Lifetime of messages" is really about **garbage collection**: messages never expire, so deleted files need a background job that deletes their messages.
- Several channels are useful for **parallel uploads** (per-channel rate buckets), not for capacity. Capacity is effectively unlimited.

## 2. Terms of Service: the elephant in the room

> **Updated 2026-12-10:** a fuller reading of the current terms, with section
> references and what we do about it, is in [discord-policy.md](discord-policy.md).

- The Developer Policy has **no explicit ban** on using Discord as storage.
- It does forbid circumventing API limits ("will not attempt to circumvent, such limitations we set for each API"). Chunking files to get around the upload limit is arguably exactly that.
- Discord made CDN links expire in late 2023 specifically to stop people using it as a file host. The intent is clear.
- Discord can act against an app "for any reason" it suspects is a violation.
- **Consequence:** the bot token, the app, or the server could be banned or deleted, and the files go with them. Discord also scans uploads for malware and CSAM. Encrypted blobs look opaque, which helps privacy but may look suspicious.

**Mitigations:** self-host and keep it single-tenant or friends-only, don't offer it as a public service, encrypt everything, keep upload volume reasonable, and make metadata exportable.

## 3. Prior art (worth reading before building)

- **[forscht/ddrive](https://github.com/forscht/ddrive)** (Node). Chunks of about 24 MB uploaded via webhooks, metadata in Postgres, a web panel and REST API. It reports a 5 GB upload in about 85 s with 3 concurrent uploads. Lessons: keep metadata in a real database (an older version took 30+ minutes to rebuild 3 TB of metadata from Discord), and delete files in the database first, then clean up Discord lazily.
- **[forscht/ddrv](https://pkg.go.dev/github.com/forscht/ddrv)** (Go). HTTP, WebDAV and FTP frontends.
- **[DisboxApp/web](https://github.com/DisboxApp/web)**. A browser-side virtual file system with chunking.

Your twist, which none of these focus on: **Discord login, a user-chosen server, and a bot that manages the whole server** (channels, permissions, cleanup).

## 4. Proposed architecture

```
Browser (web UI)
   │  HTTPS: upload/download streams, REST API
   ▼
Server (API + bot in one process to start)
   ├─ Auth: Discord OAuth2 → session cookie
   ├─ Metadata DB (SQLite → Postgres later)
   ├─ Chunker / encryptor / stream stitcher
   ├─ Discord REST client with a rate-limit-aware queue
   └─ Background jobs: GC deletes, channel provisioning, integrity checks
   │
   ▼
Discord guild (one per user, chosen by them)
   └─ Category "📦 storage" (private: only the bot can see it)
       ├─ #store-000 … #store-00N  (chunk messages, used round-robin)
       └─ #manifest               (optional: periodic encrypted DB backup)
```

### Auth and onboarding
1. **Login:** OAuth2 code grant with scopes `identify guilds`. The `guilds` scope lists the user's servers and their permissions.
2. **Connect a server:** show the servers where the user has `MANAGE_GUILD`. "Add bot" sends them to OAuth2 with `scope=bot`, `guild_id=<id>`, `disable_guild_select=true` and the needed permissions (Manage Channels, Send Messages, Attach Files, Read Message History, Manage Messages).
3. On join, the bot creates the private category and channels and records the guild for that user.
4. Always re-check that the user still has rights to the guild before serving its files.

### Data model (first pass)
- `users(discord_id, …)`
- `guilds(id, owner_user_id, boost_tier, chunk_size, status)`
- `channels(id, guild_id, role, created_at)`
- `nodes(id, user_id, parent_id, name, kind[file|folder], size, mime, created_at, deleted_at)`, the file tree
- `file_versions(id, node_id, size, sha256, key_wrapped, chunk_count)`
- `chunks(file_version_id, idx, channel_id, message_id, attachment_idx, size, sha256)`
- `gc_queue(channel_id, message_id, reason, not_before)`

### Upload path
Browser → server (streamed, resumable via tus or our own chunked PUT) → split into chunks of about 19 MiB → **AES-256-GCM per chunk**, with a per-file key wrapped by a server master key → post to Discord with 1 chunk per message to start (simple deletes) → record the IDs → mark the file complete only once every chunk is confirmed.

### Download path
Look up the chunks → fetch each message (in batches, cached URLs) → stream from the CDN → decrypt → pipe to the browser. Support **HTTP Range** by mapping byte ranges to chunk indexes, so video seeking and resumable downloads work.

### Deletion and lifetime
Soft-delete in the DB (instant, and gives a trash bin with restore), then a GC job deletes the messages under the rate limits. Messages under 14 days old can be bulk-deleted. Optional extras: expiring share links and "auto-delete after N days" folders.

### Bandwidth reality
Every byte passes through your server twice (in from the user and out to Discord, and the reverse on download). Egress and hosting bandwidth will be the real cost and bottleneck, not Discord.

## 5. Open questions to settle before building

> **Answered 2026-12-10:** Go; Docker Compose; proof of concept for fun; server-side encryption; users manage guilds, but expect everyone on one; metadata backup to Discord: yes; chunks of 15 MiB. See [architecture.md](architecture.md).

1. **Stack.** My suggestion: TypeScript end to end. Hono or Fastify on the server, `@discordjs/rest` (handles rate-limit buckets), Drizzle with SQLite, and a SvelteKit or React frontend. Go (like ddrv) is the alternative if you want a single binary.
2. **Hosting model.** Self-hosted for you and friends, or a public instance? This changes the ToS risk, abuse handling and cost a lot.
3. **Encryption.** Server-side (simple, and the server can stream and preview) or client-side end-to-end (more private, but range requests and previews get much harder)?
4. **One server per user, or many?** And can several users share one guild (a family/team drive)?
5. **Disaster recovery.** Do we mirror an encrypted metadata backup into a `#manifest` channel so a lost DB can be rebuilt from Discord alone?
6. **Desktop sync client** (a real Dropbox feel) or web only? Web only to start; WebDAV gives "mount it as a drive" cheaply later.

## 6. Recommended first spike (half a day)

A throwaway script against a test guild that measures:
- the real max attachment size and max total request size for a bot (unboosted)
- how many attachments per message actually upload
- sustained upload throughput to 1 channel vs. 4 channels in parallel, and when 429s appear
- the URL expiry window and how quickly a message re-fetch returns a fresh URL
- delete throughput (bulk vs. single)

Those numbers settle chunk size, the channel count, and whether the UX feels like Dropbox or like a fax machine.

---

### Sources
- Discord API reference (uploading files, signed CDN URLs): https://docs.discord.com/developers/reference
- Rate limits: https://docs.discord.com/developers/topics/rate-limits
- OAuth2: https://docs.discord.com/developers/topics/oauth2
- Developer Policy: https://support-dev.discord.com/hc/en-us/articles/8563934450327-Discord-Developer-Policy
- 20 MB free upload limit (Aug 2026): https://www.dexerto.com/entertainment/discord-raises-free-upload-limit-to-20mb-after-lowering-it-two-years-ago-3398251/
- CDN link expiry, background: https://www.ghacks.net/?p=203841 and https://github.com/useapi/discord-cdn-proxy
- ddrive: https://github.com/forscht/ddrive · ddrv: https://pkg.go.dev/github.com/forscht/ddrv · Disbox: https://github.com/DisboxApp/web
- "Unlimited storage" blog (calls it abuse): https://dev.to/0xarnav/using-discord-as-an-unlimited-cloud-storage-service-1e7f
