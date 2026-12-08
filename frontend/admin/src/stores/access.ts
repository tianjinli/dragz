import { create } from 'zustand';
import { persist } from 'zustand/middleware';
import type { AdminUserInfo, MenuRoute } from '@/types';
import { postAuthMessage } from '@/utils/auth-sync';
import { storageKey } from './storage';

interface AccessStore {
  accessCodes: string[]; accessToken: string | null; checked: boolean;
  menus: MenuRoute[]; tenantId: number | null; userInfo: AdminUserInfo | null;
  clear: () => void; setAccessCodes: (value: string[]) => void; setAccessToken: (value: string | null) => void;
  /** Adopt a token another tab broadcast, without re-broadcasting it. */
  adoptAccessToken: (value: string | null) => void;
  setChecked: (value: boolean) => void; setMenus: (value: MenuRoute[]) => void; setTenantId: (value: number | null) => void;
  setUserInfo: (value: AdminUserInfo | null) => void;
}

export const useAccessStore = create<AccessStore>()(persist((set) => ({
  accessCodes: [], accessToken: null, checked: false, menus: [], tenantId: null, userInfo: null,
  // Signing out (or losing the session) has to reach the other tabs; the token
  // itself no longer travels through localStorage, so the old storage-event
  // handshake is gone.
  clear: () => {
    set({ accessCodes: [], accessToken: null, checked: false, menus: [], tenantId: null, userInfo: null });
    postAuthMessage({ type: 'logout' });
  },
  setAccessCodes: (accessCodes) => set({ accessCodes }),
  // The access token lives in memory only: persisting it to localStorage would
  // hand it to any same-origin XSS. Sibling tabs get it over BroadcastChannel
  // (see utils/auth-sync) so they do not each rotate the refresh cookie.
  setAccessToken: (accessToken) => {
    set({ accessToken });
    if (accessToken) postAuthMessage({ type: 'token', token: accessToken });
  },
  adoptAccessToken: (accessToken) => set({ accessToken }),
  setChecked: (checked) => set({ checked }), setMenus: (menus) => set({ menus }),
  setTenantId: (tenantId) => set({ tenantId }), setUserInfo: (userInfo) => set({ userInfo }),
}), {
  name: storageKey('access'),
  partialize: (state) => ({ accessCodes: state.accessCodes }),
  // v2 drops the persisted access token. Without the bump, an upgraded browser
  // would rehydrate the old token from localStorage through the default merge
  // and keep it there.
  version: 2,
  migrate: (persisted) => ({ accessCodes: (persisted as { accessCodes?: string[] } | undefined)?.accessCodes ?? [] }),
}));

/**
 * UI gate only — the backend guard is the real boundary. Super admins see every
 * button; there is no wildcard code (the API never issues one), so a stray '*'
 * in a role's grant list cannot silently unlock the whole console.
 */
export function hasAccessByCodes(codes: string[]) {
  const { accessCodes, userInfo } = useAccessStore.getState();
  if (userInfo?.isSuperAdmin) return true;
  return codes.some((code) => accessCodes.includes(code));
}
