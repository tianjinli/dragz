import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { execSync } from 'node:child_process';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vitest/config';

const root = path.dirname(fileURLToPath(import.meta.url));

const isVitest =
  !!process.env.VITEST ||
  process.env.npm_lifecycle_event === 'test' ||
  process.argv.some((arg) => arg.includes('vitest'));

// Resolve the /api proxy target. VITE_API_TARGET always wins. On Windows the
// admin-api usually runs inside WSL and Windows→WSL localhost forwarding may be
// disabled, so the default 127.0.0.1:5280 is dead here — auto-point at the WSL
// container IP so plain `pnpm dev` works with no extra env var (and adapts when
// the WSL IP changes). Native-Windows-backend users: set
// VITE_API_TARGET=http://127.0.0.1:5280. Never commit a remote address.
function resolveApiTarget(): string {
  if (process.env.VITE_API_TARGET) return process.env.VITE_API_TARGET;
  // Vitest workers each re-evaluate this config; never block them on WSL.
  if (isVitest) return 'http://127.0.0.1:5280';
  if (process.platform === 'win32') {
    try {
      const ip = execSync('wsl hostname -I', { encoding: 'utf8', timeout: 5000 })
        .trim()
        .split(/\s+/)[0];
      if (ip) return `http://${ip}:5280`;
    } catch {
      /* wsl unavailable → fall back to loopback */
    }
  }
  return 'http://127.0.0.1:5280';
}

export default defineConfig({
  plugins: [react()],
  resolve: { alias: { '@': path.resolve(root, 'src') } },
  server: {
    allowedHosts: true,
    host: '0.0.0.0',
    port: 5279,
    proxy: {
      '/api': {
        target: resolveApiTarget(),
        changeOrigin: true,
        ws: true,
      },
    },
  },
  test: {
    environment: 'jsdom',
    pool: 'forks',
    maxWorkers: 1,
    fileParallelism: false,
    setupFiles: './src/test/setup.ts',
    testTimeout: 60000,
  },
});
