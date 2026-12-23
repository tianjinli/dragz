/**
 * Reconcile plugin enablement with the server.
 *
 * The shell caches `/auth/plugins` in `usePluginsStore` at login. That cache
 * goes stale when another administrator (or another admin-api replica) toggles
 * a plugin, or when a plugin route starts returning 404 in an already-open tab.
 * This module is the single reconciliation entry point:
 *
 *  - `syncPluginAccess()` does a lightweight `/auth/plugins` read and only
 *    reloads the full access bundle when the enabled set actually changed.
 *  - A throttled 404 hook is registered on the HTTP client so the first
 *    plugin-route 404 converges the shell immediately.
 *  - `registerPluginSync` is called once from the auth store to supply the
 *    access loader, avoiding a circular import between stores and the client.
 */
import { registerNotFoundHandler } from '@/api/request';
import { usePluginsStore } from '@/stores/plugins';

type AccessLoader = () => Promise<void>;

let accessLoader: AccessLoader | null = null;
let syncPromise: Promise<boolean> | null = null;
let lastSyncAt = 0;
const SYNC_THROTTLE_MS = 2_000;

function sameList(a: string[], b: string[]) {
  return a.length === b.length && a.every((id, index) => b[index] === id);
}

export function syncPluginAccess(): Promise<boolean> {
  if (syncPromise) return syncPromise;
  lastSyncAt = Date.now();
  const before = usePluginsStore.getState().enabled;
  syncPromise = usePluginsStore
    .getState()
    .refresh()
    .then(async (after) => {
      if (sameList(before, after)) return false;
      if (accessLoader) await accessLoader();
      return true;
    })
    .catch(() => false)
    .finally(() => {
      syncPromise = null;
    });
  return syncPromise;
}

export function registerPluginSync(loader: AccessLoader) {
  accessLoader = loader;
  registerNotFoundHandler(() => {
    if (Date.now() - lastSyncAt < SYNC_THROTTLE_MS) return;
    void syncPluginAccess();
  });
}
