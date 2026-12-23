import { beforeEach, describe, expect, it, vi } from 'vitest';
// Import the registry first: plugin-ui -> request -> auth -> registry is a
// cycle, so evaluating the registry first guarantees pluginUI is populated.
import {
  headerWidgetFor,
  listBanners,
  startPluginSession,
  stopPluginSession,
  syncPluginSession,
  widgetActionFor,
  widgetAvailable,
} from './registry';
import noticePluginUI from '@/pages/system/notice/plugin-ui';
import { usePluginsStore } from '@/stores/plugins';

describe('plugin registry enablement gate', () => {
  beforeEach(() => {
    stopPluginSession();
    usePluginsStore.setState({ enabled: [], loaded: true });
  });

  it('hides every notice contribution while the plugin is disabled', () => {
    expect(headerWidgetFor('notification')).toBeNull();
    expect(widgetActionFor('notification')).toBeNull();
    expect(widgetAvailable('notification')).toBe(false);
    expect(listBanners()).toEqual([]);
  });

  it('exposes notice contributions once the plugin is enabled', () => {
    usePluginsStore.setState({ enabled: ['notice'] });
    expect(headerWidgetFor('notification')).not.toBeNull();
    expect(typeof widgetActionFor('notification')).toBe('function');
    expect(widgetAvailable('notification')).toBe(true);
    expect(listBanners().length).toBe(1);
  });

  it('starts and stops plugin sessions when enablement flips', () => {
    const start = vi.fn();
    const stop = vi.fn();
    const originalStart = noticePluginUI.onSessionStart;
    const originalStop = noticePluginUI.onSessionStop;
    noticePluginUI.onSessionStart = start;
    noticePluginUI.onSessionStop = stop;
    try {
      startPluginSession();
      expect(start).not.toHaveBeenCalled();

      usePluginsStore.setState({ enabled: ['notice'] });
      syncPluginSession();
      expect(start).toHaveBeenCalledTimes(1);
      expect(stop).not.toHaveBeenCalled();

      // Repeated syncs must not restart a live session.
      syncPluginSession();
      expect(start).toHaveBeenCalledTimes(1);

      usePluginsStore.setState({ enabled: [] });
      syncPluginSession();
      expect(stop).toHaveBeenCalledTimes(1);

      stopPluginSession();
      expect(stop).toHaveBeenCalledTimes(2);
    } finally {
      noticePluginUI.onSessionStart = originalStart;
      noticePluginUI.onSessionStop = originalStop;
    }
  });
});
