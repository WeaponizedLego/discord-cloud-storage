# Discord policy risk

Checked 2026-12-10 against Discord's current documents. This is a plain
reading of the text, not legal advice. Re-check before relying on it, because
the terms change. A new Terms of Service takes effect on 15 December 2026.

| Document | Version read |
|---|---|
| [Terms of Service](https://discord.com/terms) | effective 15 Dec 2026 (updated 23 Nov 2026) |
| [Developer Terms of Service](https://support-dev.discord.com/hc/en-us/articles/8562894815383-Discord-Developer-Terms-of-Service) | effective 8 Jul 2024 |
| [Developer Policy](https://support-dev.discord.com/hc/en-us/articles/8563934450327-Discord-Developer-Policy) | effective 8 Jul 2024 |
| [Community Guidelines](https://discord.com/guidelines) | effective 29 Sep 2025 |

## Bottom line

Nothing explicitly bans what Shardbox does: a bot posting encrypted file chunks
into bot-only channels of the owner's own server. It is a grey area, though,
and **enforcement can reach the personal account that owns the app**, not just
the bot.

## What works in our favour

- **No rule mentions file storage.** None of the documents address using
  Discord, its attachments or its CDN as storage.
- **Self-hosted bots are expected.** The Developer Terms (§3a) anticipate bots
  hosted and deployed by the developer.
- **Encryption is expected.** The Developer Terms (§5c) ask apps to encrypt
  the data they keep at rest.
- **The spam rules don't fit.** The ToS rule against auto-messaging and
  Community Guidelines §13 on bulk messages are about messaging *people*;
  Shardbox only posts to its own channels.
- **It's a real bot.** Community Guidelines §14 bans automating user accounts
  ("self-bots"); Shardbox uses a bot token.
- **We stay inside the stated limits.** The Developer Terms (§2) forbid
  exceeding rate or usage limits and circumventing technical measures; the
  Developer Policy (API Limits) says the same. Shardbox follows Discord's
  rate-limit headers and every attachment is under the size limit.

## What's grey

- **Spirit versus letter.** The ToS requires use for authorized and
  acceptable purposes, as Discord judges them. Splitting large files into many
  15 MiB attachments arguably works around the upload limits Nitro sells, even
  though each attachment is within the rules. Upload limits and Nitro are not
  addressed directly. The Paid Services Terms were not read.
- **Hosting content is named as a risk.** ToS §10 lists hosting content that
  creates risk for Discord among its grounds for termination.
- **Decryption.** Developer Policy §19 forbids unencrypting API Data from the
  form in which it was obtained. It is aimed at other people's data, but it
  does not explicitly exempt decrypting your own uploads.
- **Opaque content.** Nothing addresses encrypted content that moderation
  can't inspect. The Community Guidelines allow action against anything that
  breaks their spirit.

## What enforcement can look like

- **The owner's account.** Developer Terms §9a let Discord terminate, suspend
  or limit *your user or developer account*, and remove or limit the app and
  its content. Our app ("Shardbox", ID `1580538253826723881`) is owned by a
  personal account, so that is the account at risk.
- **Discretion.** Under ToS §5 and §10, content can be deleted, and accounts
  terminated, at Discord's discretion, with or without notice. Enforcement may
  be automated or manual (Developer Terms §9a).
- **Monitoring.** Discord may monitor API use, and App Review can start when
  an app's use passes certain thresholds (Developer Terms §6).
- **After enforcement:** stored API data must be deleted (Developer Terms §5b,
  §9b), and a substantially similar app may not be recreated (Developer
  Policy §14).
- **Inactivity:** bot tokens unused for 30 days may be revoked (Developer
  Terms §9a), and accounts inactive for two years may be terminated (ToS §10).
- **Appeals:** available under ToS §11 and through the developer appeal form.
  US and Canadian disputes go to individual arbitration (ToS §16).
- **Lost content:** Discord takes no responsibility for user content and says
  it may not be retrievable (ToS §3, §5).

## Responsibility for content

The developer is solely responsible for the app and the content processed
through it (Developer Terms §3b, §4), and must make sure the app isn't used to
break the terms (Developer Policy §10). With "Public Bot" on, anyone could
route content through our app.

## What we do about it

1. **Own the app from a separate Discord account (or a Team),** not a personal
   one, so enforcement against the app is one step removed from the main
   account. After moving it, update the client ID, secret and bot token on the
   backend and invite the new bot.
2. **Turn off "Public Bot"** (Developer Portal → Bot), so only the owner can
   add the bot to servers.
3. **Stay small and quiet:** personal volume, one private server
   (`glen-shardbox`), and no advertising it as unlimited free storage.
4. **Never keep the only copy of anything here.** Discord disclaims liability
   for lost content.
5. **Keep secrets out of the repo.** It's public, and the Developer Terms
   (§2d) forbid embedding developer credentials in open-source projects. The
   client ID is public; the secret, token and master key never go in the repo.
6. **For certainty, ask Discord** through developer support
   (support-dev.discord.com). Their answer is the only one that settles it.

## Open questions

- Is chunked storage considered circumventing upload limits? Not addressed;
  ask developer support.
- Does Developer Policy §19 cover an app decrypting its own uploads? The
  wording is ambiguous.
- Sections of the Developer Terms past §12 were only read in summary; re-read
  them verbatim before relying on them.
