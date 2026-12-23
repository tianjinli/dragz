import type { ComponentType } from 'react';
import noticePluginUI from '@/pages/system/notice/plugin-ui';
import { usePluginsStore } from '@/stores/plugins';
import type { WidgetKey } from '@/types';
// scaffold:imports

/**
 * Frontend contributions of backend plugins.
 *
 * A plugin's admin UI lives entirely under its page directory
 * (src/pages/<plugin>/...): pages, tests, API wrappers, stores and components.
 * Pages are wired through router/page-map.tsx; everything else a plugin adds
 * to the core shell is declared here and patched in by assemble-plugin when
 * the plugin's page directory contains a `plugin-ui.tsx` (default export).
 *
 * The core shell renders these slots and nothing plugin-specific:
 *   - HeaderWidgets  → headerWidgets / widgetActions
 *   - ListPagePanel  → listBanners
 *   - AdminLayout    → onSessionStart / onSessionStop
 *
 * When a plugin is removed from the tree (clean host) its import and entry are
 * gone, so the shell simply renders no contribution. When a plugin is present
 * but disabled on the server, the registry filters out its contributions using
 * the login-only enablement list in usePluginsStore; the backend's 404 gate
 * remains the final boundary.
 */
export interface PluginUI {
  id: string;
  /** Header widgets, keyed by the core WidgetKey they provide (e.g. 'notification'). */
  headerWidgets?: Partial<Record<WidgetKey, ComponentType>>;
  /** Actions for the same keys when the widget is placed in the user dropdown. */
  widgetActions?: Partial<Record<WidgetKey, () => void>>;
  /** Components rendered above list-page search panels (e.g. the urgent marquee). */
  listBanners?: ComponentType[];
  /** Called once after sign-in to start plugin-owned realtime/polling work. */
  onSessionStart?: () => void;
  /** Called on sign-out / token loss. */
  onSessionStop?: () => void;
  /** Called when the UI language changes so plugin-owned caches can re-localize. */
  onLocaleChange?: () => void;
}

/** Widget keys whose implementation lives in a plugin; core has no fallback. */
const pluginOwnedWidgetKeys: WidgetKey[] = ['notification'];

export const pluginUI: PluginUI[] = [
  noticePluginUI,
  // scaffold:insert
];

/** Only contributions from plugins currently enabled on the server are live. */
function activePluginUI(): PluginUI[] {
  const enabled = usePluginsStore.getState().enabled;
  return pluginUI.filter((plugin): plugin is PluginUI => !!plugin && enabled.includes(plugin.id));
}

export function headerWidgetFor(key: WidgetKey): ComponentType | null {
  for (const plugin of activePluginUI()) {
    const widget = plugin.headerWidgets?.[key];
    if (widget) return widget;
  }
  return null;
}

export function widgetActionFor(key: WidgetKey): (() => void) | null {
  for (const plugin of activePluginUI()) {
    const action = plugin.widgetActions?.[key];
    if (action) return action;
  }
  return null;
}

/** True when the widget key is available in this build AND enabled on the server. */
export function widgetAvailable(key: WidgetKey): boolean {
  if (!pluginOwnedWidgetKeys.includes(key)) return true;
  return headerWidgetFor(key) !== null;
}

export function listBanners(): ComponentType[] {
  return activePluginUI().flatMap((plugin) => plugin.listBanners ?? []);
}

const runningSessions = new Set<string>();

/** Reconcile long-lived plugin sessions (realtime, polling) with enablement. */
export function syncPluginSession(): void {
  const active = activePluginUI();
  const activeIds = new Set(active.map((plugin) => plugin.id));
  for (const plugin of pluginUI) {
    if (!plugin) continue;
    if (activeIds.has(plugin.id)) {
      if (!runningSessions.has(plugin.id)) {
        plugin.onSessionStart?.();
        runningSessions.add(plugin.id);
      }
    } else if (runningSessions.delete(plugin.id)) {
      plugin.onSessionStop?.();
    }
  }
}

export function startPluginSession(): void {
  syncPluginSession();
}

export function stopPluginSession(): void {
  runningSessions.clear();
  for (const plugin of pluginUI) plugin?.onSessionStop?.();
}

export function refreshPluginSession(): void {
  for (const plugin of activePluginUI()) plugin.onLocaleChange?.();
}
