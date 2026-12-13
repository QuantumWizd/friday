import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { fileURLToPath } from 'node:url';
import { readFileSync } from 'node:fs';

// The Go server embeds the built UI from apps/server/internal/webui/dist
// (see internal/webui/webui.go), so `npm run build` writes straight there.
const outDir = fileURLToPath(new URL('../server/internal/webui/dist', import.meta.url));

// Friday uses the 7000 range: Go server on SERVER_PORT (default 7080), Vite on 7173.
// In `npm run dev`, API calls are proxied to the Go server; its port is read
// from apps/server/.env so the two never drift apart.
function serverPort(): string {
  try {
    const env = readFileSync(new URL('../server/.env', import.meta.url), 'utf8');
    const m = env.match(/^\s*SERVER_PORT\s*=\s*["']?(\d+)/m);
    if (m) return m[1];
  } catch {}
  return '7080';
}
const api = process.env.FRIDAY_API ?? `http://localhost:${serverPort()}`;

export default defineConfig({
  plugins: [svelte()],
  build: { outDir, emptyOutDir: true, sourcemap: false, chunkSizeWarningLimit: 900 },
  server: {
    port: 7173,
    strictPort: true,
    proxy: {
      '/v1': { target: api, changeOrigin: false },
      '/auth': { target: api, changeOrigin: false },
      '/reminders': { target: api, changeOrigin: false },
      '/health': { target: api, changeOrigin: false },
      '/ws': { target: api.replace(/^http/, 'ws'), ws: true },
    },
  },
  preview: { port: 7174, strictPort: true },
});
