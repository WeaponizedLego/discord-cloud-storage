/** Remembers which vault (guild) this browser used last, so "/" can reopen it. */
const KEY = 'shardbox.lastVault';

export function lastVault(): string | null {
  try {
    return localStorage.getItem(KEY);
  } catch {
    return null; // storage blocked (private mode): just don't remember
  }
}

export function rememberVault(guildId: string): void {
  try {
    localStorage.setItem(KEY, guildId);
  } catch {
    // storage blocked: nothing to do
  }
}
