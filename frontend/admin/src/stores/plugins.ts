import { create } from 'zustand';
import { getEnabledPluginsApi } from '@/api/auth';

/**
 * Runtime plugin enablement as seen by the admin shell.
 *
 * A plugin's code is compiled into the frontend, so its presence in the
 * registry cannot tell whether the server has it enabled. This store mirrors
 * the login-only `/auth/plugins` list and lets the shell hide every UI
 * contribution (header bell, user-menu entry, preferences row, list banners,
 * realtime session) as soon as the plugin is switched off.
 */
interface PluginsState {
  enabled: string[];
  loaded: boolean;
  setEnabled: (ids: string[]) => void;
  refresh: () => Promise<string[]>;
  clear: () => void;
}

let refreshPromise: Promise<string[]> | null = null;

export const usePluginsStore = create<PluginsState>((set, get) => ({
  enabled: [],
  loaded: false,
  setEnabled: (ids) => set({ enabled: Array.isArray(ids) ? ids : [], loaded: true }),
  refresh: () => {
    if (refreshPromise) return refreshPromise;
    refreshPromise = getEnabledPluginsApi()
      .then((ids) => {
        const enabled = Array.isArray(ids) ? ids : [];
        set({ enabled, loaded: true });
        return enabled;
      })
      .catch(() => {
        // Keep the last known state on a transient failure so a flaky request
        // does not make the UI flicker; the next access sync reconciles it.
        set({ loaded: true });
        return get().enabled;
      })
      .finally(() => {
        refreshPromise = null;
      });
    return refreshPromise;
  },
  clear: () => set({ enabled: [], loaded: false }),
}));

export function isPluginEnabled(id: string) {
  return usePluginsStore.getState().enabled.includes(id);
}
