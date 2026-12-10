// Fronts the Go server (server/Dockerfile) running in a Cloudflare Container.
//
// One Durable Object instance owns one container: SQLite has a single writer.
// The container's disk is thrown away whenever it sleeps, so the server is
// told to rebuild its metadata from the backup in Discord on every boot
// (DCS_RESTORE_ON_BOOT) and to back up within 30 s of any change.
import { DurableObject } from "cloudflare:workers";

const PORT = 8080;
/** Stop the container after this long without requests (it costs nothing asleep). */
const IDLE_MS = 10 * 60 * 1000;
/** A cold start downloads and decrypts the metadata backup first. */
const BOOT_TIMEOUT_MS = 90 * 1000;
const INSTANCE = "singleton";

export class ShardboxServer extends DurableObject<Env> {
  private starting: Promise<void> | undefined;

  constructor(ctx: DurableObjectState, env: Env) {
    super(ctx, env);
    const c = ctx.container;
    if (c?.running) {
      void ctx.blockConcurrencyWhile(() => c.setInactivityTimeout(IDLE_MS));
    }
  }

  override async fetch(request: Request): Promise<Response> {
    this.starting ??= this.ensureRunning().finally(() => {
      this.starting = undefined;
    });
    try {
      await this.starting;
    } catch (err) {
      console.error("shardbox server failed to start", err);
      return Response.json({ code: "upstream", message: "the server is starting or failed to start; try again" }, { status: 503 });
    }
    const url = new URL(request.url);
    url.protocol = "http:";
    url.host = "container";
    return this.container().getTcpPort(PORT).fetch(new Request(url, request));
  }

  private container(): Container {
    const c = this.ctx.container;
    if (!c) throw new Error("this Durable Object has no container configured");
    return c;
  }

  private async ensureRunning(): Promise<void> {
    const c = this.container();
    if (!c.running) {
      c.start({ enableInternet: true, env: serverEnv(this.env) });
    }
    await c.setInactivityTimeout(IDLE_MS);
    const port = c.getTcpPort(PORT);
    const deadline = Date.now() + BOOT_TIMEOUT_MS;
    while (Date.now() < deadline) {
      try {
        const res = await port.fetch("http://container/healthz", { signal: AbortSignal.timeout(2000) });
        await res.body?.cancel();
        if (res.ok) return;
      } catch {
        // not listening yet
      }
      await scheduler.wait(250);
    }
    throw new Error(`server not healthy after ${BOOT_TIMEOUT_MS / 1000}s`);
  }
}

/** The container's environment: secrets plus settings for an ephemeral host. */
function serverEnv(env: Env): Record<string, string> {
  return {
    DISCORD_CLIENT_ID: env.DISCORD_CLIENT_ID,
    DISCORD_CLIENT_SECRET: env.DISCORD_CLIENT_SECRET,
    DISCORD_BOT_TOKEN: env.DISCORD_BOT_TOKEN,
    DCS_MASTER_KEY: env.DCS_MASTER_KEY,
    DCS_PUBLIC_URL: env.DCS_PUBLIC_URL,
    DCS_DB_PATH: "/data/dcs.db",
    DCS_RESTORE_ON_BOOT: "true",
    DCS_BACKUP_INTERVAL: "30s",
    DCS_UPLOAD_CONCURRENCY: "2",
    DCS_LOG_FORMAT: "json",
  };
}

export default {
  fetch(request, env) {
    return env.SHARDBOX.getByName(INSTANCE).fetch(request);
  },
  // The daily cron just wakes the server; its janitor runs on start.
  async scheduled(_controller, env, ctx) {
    ctx.waitUntil(
      env.SHARDBOX.getByName(INSTANCE)
        .fetch("https://shardbox.internal/healthz")
        .then((res) => res.body?.cancel()),
    );
  },
} satisfies ExportedHandler<Env>;
