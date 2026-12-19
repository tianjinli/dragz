import { Suspense, useEffect } from 'react';
import { KeepAlive, useKeepAliveRef } from 'keepalive-for-react';
import { useTranslation } from 'react-i18next';
import { dropPendingGetDedupes } from '@/api/request';
import { ForbiddenPage, NotFoundPage, UnknownComponentPage } from '@/pages/fallback/FallbackPages';
import { pageMap } from '@/router/page-map';
import { findMenu, isFixedAppRoute, menuTitlesByPath } from '@/router/menu-utils';
import { hasAccessByCodes, useAccessStore } from '@/stores/access';
import { useAuthStore } from '@/stores/auth';
import { usePreferencesStore } from '@/stores/preferences';
import { useTabsStore } from '@/stores/tabs';
import type { MenuRoute, TabDefinition } from '@/types';

function componentFor(path: string, menus: MenuRoute[]) {
  const pathname = path.split('?')[0]!;
  // Workbench is the default home for every signed-in account, even when the
  // role grant tree does not include the dashboard menu row.
  if (pathname === '/analytics') return pageMap['/dashboard/analytics/index'];
  // Inbox stays reachable from the header bell after 我的消息 left the sidebar.
  if (pathname === '/profile') return pageMap['/profile/index'];
  if (pathname === '/messages/mine') return pageMap['/system/message/index'];
  if (pathname === '/operations/job-logs') return pageMap['/system/job/log/index'];
  const menu = findMenu(menus, pathname);
  return menu?.component ? pageMap[menu.component] : undefined;
}

/**
 * Fixed app routes skip the menu tree, so they also skip its permission
 * implication. The job runtime log page is a platform console page whose API
 * requires system:job-log:query (Platform:true), so the shell must ask for the
 * same code instead of rendering for every signed-in account. The legacy
 * system:job:logs and system:job:manage codes stay accepted for roles
 * provisioned before the permission split.
 */
function isDeniedFixedRoute(pathname: string): boolean {
  return (
    pathname === '/operations/job-logs' &&
    !hasAccessByCodes(['system:job-log:query', 'system:job:logs', 'system:job:manage'])
  );
}

function PageNode({
  menus,
  refreshKey,
  tab,
}: {
  menus: MenuRoute[];
  refreshKey: number;
  tab: TabDefinition;
}) {
  const { t } = useTranslation();
  const transition = usePreferencesStore((state) => state.preferences.transition);
  const pathname = tab.path.split('?')[0]!;
  const Component = componentFor(tab.path, menus);
  const menu = findMenu(menus, pathname);
  const denied = isDeniedFixedRoute(pathname);

  return (
    <div className={transition.enable ? `transition-${transition.name}` : undefined} key={refreshKey}>
      <Suspense
        fallback={
          transition.loading ? (
            <div className="view-loading">
              {transition.progress ? <div className="route-progress" /> : null}
              {t('shell.loadingPage')}
            </div>
          ) : null
        }
      >
        {denied ? (
          <ForbiddenPage />
        ) : Component ? (
          <Component />
        ) : menu ? (
          <UnknownComponentPage component={menu.component} />
        ) : isFixedAppRoute(pathname) ? (
          <NotFoundPage />
        ) : (
          <ForbiddenPage />
        )}
      </Suspense>
    </div>
  );
}

export function CachedViews({
  activePath,
  menus,
  tabs,
}: {
  activePath: string;
  menus: MenuRoute[];
  tabs: TabDefinition[];
}) {
  const prefs = usePreferencesStore((state) => state.preferences);
  const refreshKeys = useTabsStore((state) => state.refreshKeys);
  const aliveRef = useKeepAliveRef();
  const activeTab = tabs.find((tab) => tab.key === activePath) || tabs.find((tab) => tab.path === activePath);
  const shouldCache = prefs.tabbar.keepAlive;
  const max = prefs.tabbar.maxCount > 0 ? prefs.tabbar.maxCount : 20;

  useEffect(() => {
    const unsubscribe = useTabsStore.subscribe((state, prev) => {
      if (state.localeEpoch === prev.localeEpoch) return;
      void (async () => {
        if (!useAccessStore.getState().accessToken) return;
        // Menus, permission codes and the profile are backend-rendered text:
        // refetch them under the new Accept-Language before the pages remount.
        dropPendingGetDedupes();
        await useAuthStore.getState().loadAccess().catch(() => undefined);
        // Cached pages hold strings resolved under the previous language, so
        // every open tab remounts (the active cache entry must survive, hence
        // refresh per key rather than destroyAll).
        for (const tab of useTabsStore.getState().tabs) aliveRef.current?.refresh(tab.key);
      })();
    });
    return unsubscribe;
  }, [aliveRef]);

  // Tab titles are plain strings snapshotted into storage, so they are renewed
  // from the (language-aware) menu tree rather than re-added per navigation.
  useEffect(() => {
    useTabsStore.getState().retitles(menuTitlesByPath(menus));
  }, [menus]);

  useEffect(() => {
    const unsubscribe = useTabsStore.subscribe((state, prev) => {
      const removed = prev.tabs.filter((tab) => !state.tabs.some((item) => item.key === tab.key)).map((tab) => tab.key);
      if (removed.length) void aliveRef.current?.destroy(removed);
      if (state.tabs.length === 0) void aliveRef.current?.destroyAll();
    });
    return unsubscribe;
  }, [aliveRef]);

  useEffect(() => {
    const key = activeTab?.key;
    if (!key) return;
    const version = refreshKeys[key];
    if (!version) return;
    aliveRef.current?.refresh(key);
  }, [activeTab?.key, aliveRef, refreshKeys]);

  if (!activeTab) {
    return <PageNode menus={menus} refreshKey={0} tab={{ key: activePath, path: activePath, title: '' }} />;
  }

  if (!shouldCache) {
    const node = (
      <PageNode menus={menus} refreshKey={refreshKeys[activeTab.key] || 0} tab={activeTab} />
    );
    return <div className="cached-view is-active">{node}</div>;
  }

  const node = (
    <PageNode menus={menus} refreshKey={0} tab={activeTab} />
  );

  return (
    <KeepAlive
      activeCacheKey={activeTab.key}
      aliveRef={aliveRef}
      cacheNodeClassName="cached-view"
      containerClassName="keepalive-container"
      max={max}
      transition={prefs.transition.enable}
    >
      {node}
    </KeepAlive>
  );
}
