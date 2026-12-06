import { beforeEach, describe, expect, it } from 'vitest';
import { usePreferencesStore } from './preferences';
import { useTabsStore } from './tabs';

const tab = (key: string) => ({ key, path: key, title: key });

describe('tabs store', () => {
  beforeEach(() => {
    useTabsStore.setState({ activeKey: '', maximized: false, refreshKeys: {}, suppressRebuild: false, tabs: [], visitHistory: [] });
    usePreferencesStore.getState().update({
      tabbar: { ...usePreferencesStore.getState().preferences.tabbar, visitHistory: false },
      app: { ...usePreferencesStore.getState().preferences.app, defaultHomePath: '/analytics' },
    });
  });

  it('adds, de-duplicates and tracks history', () => {
    const s = useTabsStore.getState();
    s.add(tab('/a'));
    s.add(tab('/b'));
    s.add({ ...tab('/a'), title: 'A' });
    expect(useTabsStore.getState().tabs).toHaveLength(2);
    expect(useTabsStore.getState().activeKey).toBe('/a');
    expect(useTabsStore.getState().visitHistory.at(-1)).toBe('/a');
  });

  it('keeps one tab per pathname while updating its query string', () => {
    const s = useTabsStore.getState();
    s.add({ ...tab('/messages/mine'), path: '/messages/mine?tab=notification' });
    s.add({ ...tab('/messages/mine'), path: '/messages/mine?tab=notice' });
    expect(useTabsStore.getState().tabs).toEqual([
      { ...tab('/messages/mine'), path: '/messages/mine?tab=notice' },
    ]);
  });

  it('closes every tab but keeps the last tab', () => {
    const s = useTabsStore.getState();
    s.add(tab('/home'));
    s.add(tab('/a'));
    s.add(tab('/b'));
    expect(s.close('/home')).toBe('/b');
    expect(useTabsStore.getState().tabs.map((t) => t.key)).toEqual(['/a', '/b']);
    expect(s.closeOthers('/a')).toBe('/a');
    expect(useTabsStore.getState().tabs.map((t) => t.key)).toEqual(['/a']);
    expect(s.close('/a')).toBe('/a');
    expect(useTabsStore.getState().tabs.map((t) => t.key)).toEqual(['/a']);
  });

  it('close-all keeps only the first tab', () => {
    const s = useTabsStore.getState();
    s.add(tab('/home'));
    s.add(tab('/a'));
    s.add(tab('/b'));
    expect(s.closeAll()).toBe('/home');
    expect(useTabsStore.getState().tabs.map((t) => t.key)).toEqual(['/home']);
    expect(useTabsStore.getState().activeKey).toBe('/home');
  });

  it('navigates after bulk close removes the active tab', () => {
    const s = useTabsStore.getState();
    s.add(tab('/a'));
    s.add(tab('/b'));
    s.add(tab('/c'));
    expect(useTabsStore.getState().activeKey).toBe('/c');
    expect(s.closeLeft('/c')).toBe('/c');
    expect(useTabsStore.getState().tabs.map((t) => t.key)).toEqual(['/c']);

    s.add(tab('/a'));
    s.add(tab('/b'));
    expect(s.closeRight('/a')).toBe('/a');
    expect(useTabsStore.getState().activeKey).toBe('/a');
  });

  it('uses visit history when closing the active tab', () => {
    usePreferencesStore.getState().update({
      tabbar: { ...usePreferencesStore.getState().preferences.tabbar, visitHistory: true },
    });
    const s = useTabsStore.getState();
    s.add(tab('/a'));
    s.add(tab('/b'));
    s.add(tab('/c'));
    s.add(tab('/a'));
    expect(s.close('/a')).toBe('/c');
  });

  it('refreshes only the selected cache instance and reorders', () => {
    const s = useTabsStore.getState();
    s.add(tab('/a'));
    s.add(tab('/b'));
    s.refresh('/a');
    expect(useTabsStore.getState().refreshKeys).toEqual({ '/a': 1 });
    s.reorder(1, 0);
    expect(useTabsStore.getState().tabs[0]?.key).toBe('/b');
    s.reorder(-1, 0);
    expect(useTabsStore.getState().tabs[0]?.key).toBe('/b');
  });

  it('retitles open tabs from the menu tree and leaves unknown paths alone', () => {
    const s = useTabsStore.getState();
    s.add({ ...tab('/a'), title: '旧名' });
    s.add({ ...tab('/b'), title: '旧名二' });
    s.retitles({ '/a': 'New name', '/c': 'irrelevant' });
    expect(useTabsStore.getState().tabs.map((item) => item.title)).toEqual(['New name', '旧名二']);
  });

  it('keeps the existing title when add passes an empty title', () => {
    const s = useTabsStore.getState();
    s.add({ ...tab('/a'), title: '用户管理' });
    s.add({ ...tab('/a'), title: '' });
    expect(useTabsStore.getState().tabs[0]?.title).toBe('用户管理');
  });

  it('clears tabs and bumps the reset epoch', () => {
    const s = useTabsStore.getState();
    s.add(tab('/a'));
    s.add(tab('/b'));
    s.refresh('/b');
    s.setMaximized(true);
    const before = useTabsStore.getState().resetEpoch;
    s.reset();
    const after = useTabsStore.getState();
    expect(after.resetEpoch).toBe(before + 1);
    expect(after.tabs).toEqual([]);
    expect(after.activeKey).toBe('');
    expect(after.visitHistory).toEqual([]);
    expect(after.refreshKeys).toEqual({});
    expect(after.maximized).toBe(false);
    expect(after.suppressRebuild).toBe(false);
  });

  it('clears tabs for a tenant switch without rebuilding the current route', () => {
    const s = useTabsStore.getState();
    s.add(tab('/a'));
    s.add(tab('/b'));
    s.refresh('/b');
    s.setMaximized(true);
    const before = useTabsStore.getState().resetEpoch;
    s.clearForTenantSwitch();
    const after = useTabsStore.getState();
    expect(after.resetEpoch).toBe(before + 1);
    expect(after.suppressRebuild).toBe(true);
    expect(after.tabs).toEqual([]);
    expect(after.activeKey).toBe('');
    expect(after.visitHistory).toEqual([]);
    expect(after.refreshKeys).toEqual({});
    expect(after.maximized).toBe(false);

    // Invite accept still uses reset(), which must clear the one-shot flag.
    s.reset();
    expect(useTabsStore.getState().suppressRebuild).toBe(false);
  });

  it('bumps the locale epoch without touching tabs', () => {
    const s = useTabsStore.getState();
    s.add(tab('/a'));
    const before = useTabsStore.getState();
    s.bumpLocaleEpoch();
    const after = useTabsStore.getState();
    expect(after.localeEpoch).toBe(before.localeEpoch + 1);
    expect(after.tabs).toBe(before.tabs);
  });

  it('enforces maximum tab count and clears refresh keys on close', () => {
    const s = useTabsStore.getState();
    s.add(tab('/home', true), 2);
    s.add(tab('/a'), 2);
    s.refresh('/a');
    s.add(tab('/b'), 2);
    expect(useTabsStore.getState().tabs.map((t) => t.key)).toEqual(['/a', '/b']);
    expect(useTabsStore.getState().refreshKeys['/a']).toBe(1);
    expect(s.close('/a')).toBe('/b');
    expect(useTabsStore.getState().refreshKeys['/a']).toBeUndefined();
  });
});
