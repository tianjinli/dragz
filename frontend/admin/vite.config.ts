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

// An HTTP probe, not a bare TCP connect: WSL's relay can keep accepting
// connections on localhost:5280 while forwarding nothing, so a TCP probe
// reports a dead backend as reachable and the proxy then hangs on every call.
function isPortOpen(host: string, port: number): boolean {
  const script = `const http=require('http');`
    + `const r=http.get({host:${JSON.stringify(host)},port:${port},path:'/api/health',timeout:400},`
    + `res=>{res.resume();process.exit(res.statusCode===200?0:1)});`
    + `r.on('timeout',()=>{r.destroy();process.exit(1)});`
    + `r.on('error',()=>process.exit(1));`;
  const result = spawnSync(process.execPath, ['-e', script], { timeout: 1500 });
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
      if (ip && isPortOpen(ip, 5280)) return `http://${ip}:5280`;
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
