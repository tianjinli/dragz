import type { PluginUI } from '@/plugins/registry';
import { NoticeHeaderBell } from './header-bell';
import { useMessagesStore } from './messages';
import { NoticeRealtimeAlerts } from './notice-realtime-alerts';

/**
 * The notice plugin's contribution to the admin shell.
 *
 * assemble-plugin patches `src/plugins/registry.tsx` with this default export
 * whenever the plugin's page directory is present, so removing the plugin
 * (clean host) removes the bell, the marquee and the realtime session hooks
 * with it. At runtime the registry also filters contributions by the server's
 * enabled-plugin list, so disabling the plugin hides them immediately.
 */
const noticePluginUI: PluginUI = {
  id: 'notice',
  headerWidgets: { notification: NoticeHeaderBell },
  widgetActions: {
    notification: () => useMessagesStore.getState().openInbox(),
  },
  listBanners: [NoticeRealtimeAlerts],
  onSessionStart: () => useMessagesStore.getState().startRealtime(),
  onSessionStop: () => useMessagesStore.getState().stopRealtime(),
  onLocaleChange: () => void useMessagesStore.getState().refresh(),
};

export default noticePluginUI;
