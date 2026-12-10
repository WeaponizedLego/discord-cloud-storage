/**
 * Full-page navigation (leaving the SPA: OAuth, bot invite, sign-out).
 * Wrapped so tests can mock it; jsdom's window.location can't be stubbed.
 */
export function redirectTo(url: string): void {
  window.location.assign(url);
}
