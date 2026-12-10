import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';
import type { ApiGuild, ApiUser } from '../api/client';
import { guild, me } from './fixtures';

/** Handlers every screen needs; tests add their own with server.use(). */
export const baseHandlers = [
  http.get<never, never, ApiUser>('/api/me', () => HttpResponse.json(me)),
  http.get<{ guildId: string }, never, ApiGuild>('/api/guilds/:guildId', () => HttpResponse.json(guild)),
];

export const server = setupServer(...baseHandlers);
