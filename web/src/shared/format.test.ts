import { describe, expect, it } from 'vitest';
import { formatBytes, formatWhen, pad3 } from './format';

describe('formatBytes', () => {
  it.each([
    [0, '0 B'],
    [-5, '0 B'],
    [999, '999 B'],
    [12_000, '12 KB'],
    [8_200_000, '8.20 MB'],
    [182_400_000, '182 MB'],
    [1_420_000_000, '1.42 GB'],
    [28_400_000_000, '28.4 GB'],
    [3e15, '3000 TB'],
  ])('%d → %s', (bytes, expected) => {
    expect(formatBytes(bytes)).toBe(expected);
  });
});

describe('formatWhen', () => {
  const now = new Date('2026-12-10T12:00:00Z');
  it('says just now for the last few seconds', () => {
    expect(formatWhen('2026-12-10T11:59:40Z', now)).toBe('just now');
  });
  it('uses minutes, hours and days when recent', () => {
    expect(formatWhen('2026-12-10T11:30:00Z', now)).toBe('30 minutes ago');
    expect(formatWhen('2026-12-10T07:00:00Z', now)).toBe('5 hours ago');
    expect(formatWhen('2026-12-09T12:00:00Z', now)).toBe('yesterday');
  });
  it('falls back to a short date', () => {
    expect(formatWhen('2026-10-01T12:00:00Z', now)).toBe('Oct 1');
    expect(formatWhen('2025-10-01T12:00:00Z', now)).toBe('Oct 1, 2025');
  });
  it('handles the future (share link expiry)', () => {
    expect(formatWhen('2026-12-13T12:00:00Z', now)).toBe('in 3 days');
  });
});

it('pads chunk indexes', () => {
  expect(pad3(7)).toBe('007');
  expect(pad3(1234)).toBe('1234');
});
