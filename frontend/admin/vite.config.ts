import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { execSync, spawnSync } from 'node:child_process';
import react from '@vitejs/plugin-react';
import { defineConfig } from 'vitest/config';

const root = path.dirname(fileURLToPath(import.meta.url));

const isVitest =
  !!process.env.VITEST ||
  process.env.npm_lifecycle_event === 'test' ||
  process.argv.some((arg) => arg.includes('vitest'));

function isPortOpen(host: string, port: number): boolean {
  const script = `const s=require('net').connect({host:${JSON.stringify(host)},port:${port}});`
    + `s.setTimeout(250);s.once('connect',()=>process.exit(0));`
    + `s.once('timeout',()=>process.exit(1));s.once('error',()=>process.exit(1));`;
  const result = spawnSync(process.execPath, ['-e', script], { timeout: 2000 });
  return result.status === 0;
}

// Resolve the /api proxy target. VITE_API_TARGET always wins. On Windows the
// admin-api usually runs inside WSL, and WSL's localhost forwarding is not
// always present or always absent, so probe loopback first and only fall back
// to the WSL container IP when Windows cannot reach 127.0.0.1:5280 directly.
// Native-Windows-backend users and WSL users both work with plain `pnpm dev`.
// Never commit a remote address.
//
// `localhost` is probed separately from `127.0.0.1` on purpose: the WSL relay
// sometimes publishes a service only on the IPv6 loopback (::1), so a backend
// that is perfectly reachable via `localhost` still refuses `127.0.0.1`.
function resolveApiTarget(): string {
  if (process.env.VITE_API_TARGET) return process.env.VITE_API_TARGET;
  // Vitest workers each re-evaluate this config; never block them on WSL.
  if (isVitest) return 'http://127.0.0.1:5280';
  if (process.platform === 'win32') {
    if (isPortOpen('127.0.0.1', 5280)) return 'http://127.0.0.1:5280';
    if (isPortOpen('localhost', 5280)) return 'http://localhost:5280';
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
