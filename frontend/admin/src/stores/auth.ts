import { create } from 'zustand';
import { getAccessCodesApi, getEnabledPluginsApi, getMenusApi, getUserInfoApi, loginApi, logoutApi, refreshTokenApi, switchTenantApi, type LoginInput } from '@/api/auth';
import i18n from '@/i18n';
import type { MenuRoute } from '@/types';
import { acquireAccessToken, postAuthMessage } from '@/utils/auth-sync';
import { registerPluginSync } from '@/utils/plugin-sync';
import { menuLabel } from '@/utils/preset-labels';
import { workspaceHomePath } from '@/utils/workspace';
import { stopPluginSession } from '@/plugins/registry';
import { useAccessStore } from './access';
import { useLockScreenStore } from './lock-screen';
import { usePluginsStore } from './plugins';
import { useTabsStore } from './tabs';

export const LOGOUT_REDIRECT_FLAG = 'admin:intentional-logout';

let loadAccessPromise: Promise<void> | null = null;
let bootstrapPromise: Promise<boolean> | null = null;

/**
 * Overlay the sidebar / tab titles with the locale pack's `menu.<code>` label,
 * keeping the backend's stored Chinese name as the fallback. The backend no
 * longer localizes: the route name carries sys_menu.code, so the shell
 * resolves the request language here, in one place.
 */
function localizeMenuTitles(menus: MenuRoute[]): MenuRoute[] {
  return menus.map((menu) => ({
    ...menu,
    meta: menu.meta
      ? { ...menu.meta, title: menuLabel(menu.name, menu.meta.title ?? '') }
      : menu.meta,
    children: menu.children ? localizeMenuTitles(menu.children) : menu.children,
  }));
}

// Menu titles are resolved client-side now, so a language switch re-labels the
// already-loaded tree immediately — no re-login or reload needed.
i18n.on('languageChanged', () => {
  const access = useAccessStore.getState();
  if (access.menus.length > 0) {
    access.setMenus(localizeMenuTitles(access.menus));
  }
});

interface AuthStore {
  loading: boolean;
  bootstrap: () => Promise<boolean>;
  login: (input: LoginInput) => Promise<string>;
  logout: () => Promise<void>;
  loadAccess: () => Promise<void>;
  switchTenant: (tenantId: number) => Promise<void>;
}

export const useAuthStore = create<AuthStore>((set, get) => ({
  loading: false,
  loadAccess: async () => {
    if (loadAccessPromise) return loadAccessPromise;
    loadAccessPromise = Promise.all([
      getUserInfoApi(),
      getAccessCodesApi(),
      getMenusApi(),
      getEnabledPluginsApi(),
    ])
      .then(([userInfo, accessCodes, menus, enabledPlugins]) => {
        const access = useAccessStore.getState();
        access.setUserInfo(userInfo);
        access.setTenantId(userInfo.tenantId ?? null);
        access.setAccessCodes(accessCodes);
        access.setMenus(localizeMenuTitles(menus));
        usePluginsStore.getState().setEnabled(enabledPlugins);
        access.setChecked(true);
      })
      .finally(() => {
        loadAccessPromise = null;
      });
    return loadAccessPromise;
  },
  bootstrap: async () => {
    if (bootstrapPromise) return bootstrapPromise;
    if (sessionStorage.getItem(LOGOUT_REDIRECT_FLAG)) {
      useAccessStore.setState({
        accessCodes: [],
        accessToken: null,
        checked: true,
        menus: [],
        tenantId: null,
        userInfo: null,
      });
      usePluginsStore.getState().clear();
      return false;
    }
    set({ loading: true });
    bootstrapPromise = (async () => {
      try {
        if (!useAccessStore.getState().accessToken) {
          // Cross-tab: adopt an existing tab's token if there is one, otherwise
          // take the shared refresh lock. /auth/refresh rotates the cookie
          // strictly and revokes the family on reuse, so two tabs refreshing at
          // once would log each other out.
          const acquired = await acquireAccessToken(async () => (await refreshTokenApi()).accessToken);
          if (acquired.fromPeer) useAccessStore.getState().adoptAccessToken(acquired.token);
          else useAccessStore.getState().setAccessToken(acquired.token);
        }
        await get().loadAccess();
        return true;
      } catch {
        useAccessStore.getState().clear();
        usePluginsStore.getState().clear();
        return false;
      } finally {
        set({ loading: false });
        bootstrapPromise = null;
      }
    })();
    return bootstrapPromise;
  },
  login: async (input) => {
    set({ loading: true });
    try {
      sessionStorage.removeItem(LOGOUT_REDIRECT_FLAG);
      const token = await loginApi(input);
      useAccessStore.getState().setAccessToken(token.accessToken);
      await get().loadAccess();
      return workspaceHomePath(useAccessStore.getState().userInfo);
    } finally {
      set({ loading: false });
    }
  },
  switchTenant: async (tenantId) => {
    const token = await switchTenantApi(tenantId);
    useAccessStore.getState().setAccessToken(token.accessToken);
    useAccessStore.getState().setTenantId(tenantId);
    // Drop stale tabs immediately. Callers decide what happens next: HeaderWidgets
    // clears with clearForTenantSwitch mid-switch, then reset() after navigating
    // home so the layout rebuilds the workbench tab (same as invite accept).
    useTabsStore.setState({ activeKey: '', tabs: [], visitHistory: [], refreshKeys: {}, maximized: false });
    await get().loadAccess();
  },
  logout: async () => {
    try {
      await logoutApi();
    } finally {
      sessionStorage.setItem(LOGOUT_REDIRECT_FLAG, '1');
      // Keep checked=true so Protected does not re-bootstrap via refresh cookie.
      useAccessStore.setState({
        accessCodes: [],
        accessToken: null,
        checked: true,
        menus: [],
        tenantId: null,
        userInfo: null,
      });
      // End the session in the other tabs too (the token no longer lives in
      // localStorage, so there is no storage event to lean on).
      postAuthMessage({ type: 'logout' });
      useTabsStore.setState({ activeKey: '', tabs: [], visitHistory: [], refreshKeys: {}, maximized: false });
      useLockScreenStore.getState().logoutUnlock();
      usePluginsStore.getState().clear();
      stopPluginSession();
    }
  },
}));

registerPluginSync(() => useAuthStore.getState().loadAccess());
