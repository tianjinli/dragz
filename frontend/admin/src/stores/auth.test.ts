import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { AdminUserInfo } from '@/types';

const mocks = vi.hoisted(() => ({
  getUserInfoApi: vi.fn(),
  getAccessCodesApi: vi.fn(),
  getMenusApi: vi.fn(),
  getEnabledPluginsApi: vi.fn(),
  loginApi: vi.fn(),
  logoutApi: vi.fn(),
  refreshTokenApi: vi.fn(),
  switchTenantApi: vi.fn(),
}));

vi.mock('@/api/auth', () => mocks);

import { useAccessStore } from './access';
import { useAuthStore } from './auth';
import { usePluginsStore } from './plugins';
import { useTabsStore } from './tabs';

function user(tenantId: number): AdminUserInfo {
  return {
    avatar: '', departmentName: '', email: '', homePath: '/analytics',
    isSuperAdmin: false, mobile: '', mustChangePassword: false, passwordMinLength: 8,
    permissions: [], nickname: '', roleNames: [], roles: [], tenantId,
    tenants: [{ id: 1, code: 'a', name: 'A' }, { id: 2, code: 'b', name: 'B' }],
    userId: '1', username: 'tester',
  };
}

describe('auth store tenant switch', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useAccessStore.setState({
      accessCodes: [], accessToken: 'old-token', checked: true, menus: [],
      tenantId: 1, userInfo: user(1),
    });
    useTabsStore.setState({
      activeKey: '/analytics', tabs: [{ key: '/analytics', path: '/analytics', title: 'Workbench' }],
      visitHistory: ['/analytics'], refreshKeys: {}, maximized: false, resetEpoch: 0,
    });
    mocks.switchTenantApi.mockResolvedValue({ accessToken: 'new-token' });
    mocks.getUserInfoApi.mockResolvedValue(user(2));
    mocks.getAccessCodesApi.mockResolvedValue([]);
    mocks.getMenusApi.mockResolvedValue([]);
    mocks.getEnabledPluginsApi.mockResolvedValue([]);
  });

  it('clears stale tabs and refreshes access for the new tenant', async () => {
    await useAuthStore.getState().switchTenant(2);

    expect(mocks.switchTenantApi).toHaveBeenCalledWith(2);
    expect(useAccessStore.getState().accessToken).toBe('new-token');
    expect(useAccessStore.getState().tenantId).toBe(2);
    expect(useAccessStore.getState().userInfo?.tenantId).toBe(2);
    expect(useTabsStore.getState().tabs).toEqual([]);
    // The store clears tabs eagerly but leaves resetEpoch/suppressRebuild to
    // callers, so the layout does not re-add the previous route's tab early.
    expect(useTabsStore.getState().resetEpoch).toBe(0);
    expect(useTabsStore.getState().suppressRebuild).toBe(false);
  });

  it('syncs enabled plugin IDs with the server on every access load', async () => {
    mocks.getEnabledPluginsApi.mockResolvedValueOnce(['system', 'notice']);
    await useAuthStore.getState().loadAccess();
    expect(usePluginsStore.getState().enabled).toEqual(['system', 'notice']);

    mocks.getEnabledPluginsApi.mockResolvedValueOnce(['system']);
    await useAuthStore.getState().loadAccess();
    expect(usePluginsStore.getState().enabled).toEqual(['system']);
  });

  it('rebuilds the current tab after a reset (invite accept)', () => {
    const before = useTabsStore.getState().resetEpoch;
    useTabsStore.getState().reset();
    // AdminLayout's addTab effect observes resetEpoch and re-adds /analytics.
    useTabsStore.getState().add({ key: '/analytics', path: '/analytics', title: 'Workbench' });

    expect(useTabsStore.getState().resetEpoch).toBe(before + 1);
    expect(useTabsStore.getState().tabs.map((tab) => tab.key)).toEqual(['/analytics']);
    expect(useTabsStore.getState().activeKey).toBe('/analytics');
  });
});
