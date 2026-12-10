// Forwards every method on this path prefix to the backend Worker.
import type { PagesEnv } from "../env";

export const onRequest: PagesFunction<PagesEnv> = (context) => context.env.BACKEND.fetch(context.request);
