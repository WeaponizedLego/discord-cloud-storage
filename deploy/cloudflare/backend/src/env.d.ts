// Bindings, vars and secrets from backend/wrangler.jsonc.
interface Env {
  SHARDBOX: DurableObjectNamespace<import("./index").ShardboxServer>;
  DCS_PUBLIC_URL: string;
  DISCORD_CLIENT_ID: string;
  DISCORD_CLIENT_SECRET: string;
  DISCORD_BOT_TOKEN: string;
  DCS_MASTER_KEY: string;
}
