import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { AdminUserInfo, MenuRoute } from '@/types';
import { storageKey } from './storage';

const mocks = vi.hoisted(() => ({
  postAuthMessage: vi.fn(),
}));

vi.mock('@/utils/auth-sync', () => mocks);

// Seed a legacy persisted snapshot (v1 kept the token in localStorage) before
// the store module is evaluated, so persist rehydrates through the v2 migrate
// path instead of the initial empty state.
localStorage.setItem(storageKey('access'), JSON.stringify({
  state: {
    accessCodes: ['legacy:code'],
    accessToken: 'legacy-token',
    userInfo: { username: 'ghost' },
  },
  version: 1,
}));

const { hasAccessByCodes, useAccessStore } = await import('./access');

// Capture right after import: any beforeEach reset must not erase what the
// persist middleware rehydrated at module evaluation time.
const rehydratedState = useAccessStore.getState();

function user(isSuperAdmin = false): AdminUserInfo {
  return {
    avatar: '', departmentName: '', email: '', homePath: '/analytics',
    isSuperAdmin, mobile: '', mustChangePassword: false, passwordMinLength: 8,
    permissions: [], nickname: '', roleNames: [], roles: [], tenantId: 1,
    tenants: [{ id: 1, code: 'a', name: 'A' }],
    userId: '1', username: 'tester',
  };
}

function menu(path: string): MenuRoute {
  return { path, meta: { title: path } } as MenuRoute;
}

describe('access store', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useAccessStore.setState({
      accessCodes: [], accessToken: null, checked: false, menus: [],
      tenantId: null, userInfo: null,
    });
  });

  it('rehydrates access codes from a legacy snapshot but drops the token', () => {
    expect(rehydratedState.accessCodes).toEqual(['legacy:code']);
    // v2 migrate must never resurrect a persisted token (XSS safety).
    expect(rehydratedState.accessToken).toBeNull();
    expect(rehydratedState.userInfo).toBeNull();
    expect(rehydratedState.checked).toBe(false);
  });

  it('persists access codes only, never the token or user info', () => {
    useAccessStore.setState({ accessCodes: ['a', 'b'], accessToken: 'tok', userInfo: user() });

    const raw = localStorage.getItem(storageKey('access'));
    expect(raw).not.toBeNull();
    const persisted = JSON.parse(raw as string) as { state: Record<string, unknown>; version: number };
    expect(persisted.version).toBe(2);
    expect(persisted.state.accessCodes).toEqual(['a', 'b']);
    expect(persisted.state).not.toHaveProperty('accessToken');
    expect(persisted.state).not.toHaveProperty('userInfo');
    expect(persisted.state).not.toHaveProperty('menus');
  });

  it('setters update their own slice', () => {
    useAccessStore.getState().setAccessCodes(['code:1']);
    useAccessStore.getState().setAccessToken('tok-1');
    useAccessStore.getState().setChecked(true);
    useAccessStore.getState().setMenus([menu('/a')]);
    useAccessStore.getState().setTenantId(7);
    useAccessStore.getState().setUserInfo(user());

    const state = useAccessStore.getState();
    expect(state.accessCodes).toEqual(['code:1']);
    expect(state.accessToken).toBe('tok-1');
    expect(state.checked).toBe(true);
    expect(state.menus.map((m) => m.path)).toEqual(['/a']);
    expect(state.tenantId).toBe(7);
    expect(state.userInfo?.username).toBe('tester');
  });

  it('setAccessToken broadcasts the token to sibling tabs, null does not', () => {
    useAccessStore.getState().setAccessToken('tok-2');
    expect(mocks.postAuthMessage).toHaveBeenCalledWith({ type: 'token', token: 'tok-2' });

    mocks.postAuthMessage.mockClear();
    useAccessStore.getState().setAccessToken(null);
    expect(mocks.postAuthMessage).not.toHaveBeenCalled();
    expect(useAccessStore.getState().accessToken).toBeNull();
  });

  it('adoptAccessToken takes a peer token without re-broadcasting', () => {
    useAccessStore.getState().adoptAccessToken('peer-tok');

    expect(useAccessStore.getState().accessToken).toBe('peer-tok');
    expect(mocks.postAuthMessage).not.toHaveBeenCalled();
  });

  it('clear resets every field and broadcasts logout', () => {
    useAccessStore.setState({
      accessCodes: ['c'], accessToken: 'tok', checked: true,
      menus: [menu('/a')], tenantId: 3, userInfo: user(),
    });

    useAccessStore.getState().clear();

    expect(useAccessStore.getState()).toMatchObject({
      accessCodes: [], accessToken: null, checked: false, menus: [],
      tenantId: null, userInfo: null,
    });
    expect(mocks.postAuthMessage).toHaveBeenCalledWith({ type: 'logout' });
  });
});

describe('hasAccessByCodes', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useAccessStore.setState({ accessCodes: ['system:user:add', 'system:user:edit'], userInfo: null });
  });

  it('grants super admins everything without any code check', () => {
    useAccessStore.setState({ userInfo: user(true), accessCodes: [] });
    expect(hasAccessByCodes(['system:anything'])).toBe(true);
    expect(hasAccessByCodes([])).toBe(true);
  });

  it('accepts when any requested code is granted', () => {
    expect(hasAccessByCodes(['system:user:add'])).toBe(true);
    expect(hasAccessByCodes(['system:role:del', 'system:user:add'])).toBe(true);
  });

  it('rejects when no requested code is granted', () => {
    expect(hasAccessByCodes(['system:user:del'])).toBe(false);
    expect(hasAccessByCodes([])).toBe(false);
  });

  it('never treats a stray wildcard as a grant-all', () => {
    // The API never issues '*', so a '*' in a role's grant list must not
    // unlock buttons it was never asked about.
    useAccessStore.setState({ accessCodes: ['*'] });
    expect(hasAccessByCodes(['system:user:add'])).toBe(false);
    useAccessStore.setState({ accessCodes: ['system:user:add'] });
    expect(hasAccessByCodes(['*'])).toBe(false);
  });
});
