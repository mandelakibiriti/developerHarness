// Copies the static export into the Go store, which embeds it (store/planner).
import { cpSync, rmSync } from 'node:fs';
const dest = new URL('../../store/planner/', import.meta.url);
rmSync(dest, { recursive: true, force: true });
cpSync(new URL('../out/', import.meta.url), dest, { recursive: true });
console.log('planner: copied out/ to store/planner/');
