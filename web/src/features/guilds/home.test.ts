import { describe, expect, it } from 'vitest';
import { homePath, sortGuilds } from './home';

const g = (id: string, connected: boolean, canManage = true, name = id) => ({ id, name, connected, canManage });

describe('homePath', () => {
  it('reopens the vault used last', () => {
    expect(homePath([g('a', true), g('b', true)], 'b')).toBe('/g/b');
  });
  it('falls back to the only connected vault', () => {
    expect(homePath([g('a', false), g('b', true)], null)).toBe('/g/b');
    expect(homePath([g('a', false), g('b', true)], 'a')).toBe('/g/b'); // remembered one is no longer connected
  });
  it('asks when there is nothing or too much to guess from', () => {
    expect(homePath([g('a', false)], null)).toBe('/connect');
    expect(homePath([g('a', true), g('b', true)], null)).toBe('/connect');
    expect(homePath([g('a', true), g('b', true)], 'gone')).toBe('/connect');
  });
});

describe('sortGuilds', () => {
  it('puts connected servers first, then manageable ones, then the rest', () => {
    const sorted = sortGuilds([g('3', false, false, 'Alpha'), g('2', false, true, 'Zulu'), g('1', true, true, 'Mike'), g('4', false, true, 'bravo')]);
    expect(sorted.map((x) => x.name)).toEqual(['Mike', 'bravo', 'Zulu', 'Alpha']);
  });
});
