import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { TippedDropdown } from '@/components/TippedPopover';
import { useAccessStore } from '@/stores/access';
import { useAuthStore } from '@/stores/auth';
import { usePluginsStore } from '@/stores/plugins';
import { defaultPreferences, usePreferencesStore } from '@/stores/preferences';
import { useTabsStore } from '@/stores/tabs';
import { HeaderWidgets, shouldShowPreferencesFloat } from './HeaderWidgets';

// antd v6 Trigger measures its popup through rc-resize-observer, which jsdom
// does not implement; without the stub the trigger throws before rendering.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
Object.defineProperty(globalThis, 'ResizeObserver', { writable: true, value: ResizeObserverStub });

const items = [
  { key: 'zh-CN', label: '简体中文' },
  { key: 'en-US', label: 'English' },
];

function renderDropdown() {
  const onSelect = vi.fn();
  render(
    <TippedDropdown items={items} onSelect={onSelect} selectedKeys={['zh-CN']} title="语言切换">
      <button type="button">lang</button>
    </TippedDropdown>,
  );
  return { onSelect };
}

function renderWidgets() {
  return render(
    <MemoryRouter>
      <HeaderWidgets onPreferences={() => undefined} onSearch={() => undefined} />
    </MemoryRouter>,
  );
}

describe('HeaderWidgets user menu', () => {
  beforeEach(() => {
    usePreferencesStore.setState({ preferences: structuredClone(defaultPreferences) });
    useAccessStore.setState({
      userInfo: {
        avatar: '',
        departmentName: '',
        email: 'admin@example.com',
        homePath: '/analytics',
        isSuperAdmin: true,
        mobile: '',
        mustChangePassword: false,
        passwordMinLength: 8,
        permissions: [],
        nickname: '管理员',
        roleNames: [],
        roles: [],
        tenantId: 1,
        tenants: [],
        userId: '1',
        username: 'admin',
      },
    });
  });

  afterEach(() => {
    cleanup();
    usePreferencesStore.setState({ preferences: structuredClone(defaultPreferences) });
    useAccessStore.setState({ userInfo: null });
    usePluginsStore.setState({ enabled: [] });
  });

  it('hides the notice bell and user-menu entry when the notice plugin is disabled', async () => {
    usePluginsStore.setState({ enabled: ['notice'] });
    renderWidgets();
    expect(document.querySelector('.widget-notification')).not.toBeNull();
    cleanup();

    const inDropdown = structuredClone(defaultPreferences);
    inDropdown.widget.notificationButtonPosition = 'user-dropdown';
    usePreferencesStore.setState({ preferences: inDropdown });
    usePluginsStore.setState({ enabled: ['notice'] });
    renderWidgets();
    expect(document.querySelector('.widget-notification')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '管理员' }));
    expect(await screen.findByText('通知公告')).toBeTruthy();
    cleanup();

    usePreferencesStore.setState({ preferences: structuredClone(defaultPreferences) });
    usePluginsStore.setState({ enabled: [] });
    renderWidgets();
    expect(document.querySelector('.widget-notification')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '管理员' }));
    await waitFor(() => expect(document.querySelector('.user-dropdown')).not.toBeNull());
    expect(screen.queryByText('通知公告')).toBeNull();
  });

  it('places the tenant switcher above profile in the user menu', async () => {
    const current = useAccessStore.getState().userInfo!;
    useAccessStore.setState({
      userInfo: {
        ...current,
        tenants: [
          { id: 1, code: 'default', name: '默认租户' },
          { id: 2, code: 'other', name: '其他租户' },
        ],
      },
    });
    renderWidgets();

    expect(document.querySelector('.header-widgets-inner .ant-select.tenant-switcher')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '管理员' }));
    const switcher = await screen.findByText('切换租户');
    const profile = screen.getByText('个人中心');
    expect(switcher.closest('.tenant-switcher')).not.toBeNull();
    expect(switcher.compareDocumentPosition(profile) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  }, 120000);

  it('expands the tenant list inside the user menu without replacing the menu', async () => {
    const current = useAccessStore.getState().userInfo!;
    useAccessStore.setState({
      userInfo: {
        ...current,
        tenantId: 1,
        tenants: [
          { id: 1, code: 'default', name: '默认租户' },
          { id: 2, code: 'other', name: '其他租户' },
        ],
      },
    });
    const originalSwitchTenant = useAuthStore.getState().switchTenant;
    const switchTenant = vi.fn(async (_tenantId: number): Promise<void> => {
      // Tabs must be closed before the token changes so pages from the previous
      // tenant cannot fire requests under the new one.
      expect(useTabsStore.getState().tabs).toEqual([]);
    });
    useAuthStore.setState({ switchTenant });
    useTabsStore.setState({
      activeKey: '/users',
      tabs: [{ key: '/users', path: '/users', title: '用户管理' }],
      visitHistory: ['/users'],
      resetEpoch: 0,
      suppressRebuild: false,
    });
    try {
      renderWidgets();
      fireEvent.click(screen.getByRole('button', { name: '管理员' }));
      fireEvent.click(await screen.findByText('切换租户'));

      // The same menu stays mounted; the list is an inline expansion, not a
      // replacement card/panel.
      const dropdown = document.querySelector('.user-dropdown') as HTMLElement;
      expect(dropdown).not.toBeNull();
      expect(dropdown.querySelector('.ant-dropdown-menu')).not.toBeNull();
      expect(dropdown.querySelector('.tenant-panel')).toBeNull();

      const list = dropdown.querySelector('.tenant-inline-list') as HTMLElement;
      expect(list).not.toBeNull();
      expect(list.closest('.tenant-switcher')).not.toBeNull();
      const currentItem = within(list).getByText('默认租户').closest('.tenant-inline-item') as HTMLElement;
      expect(currentItem).toHaveClass('is-current');
      expect(currentItem.querySelector('.tenant-inline-item-check')).not.toBeNull();
      // 名称/编码截断时才显示提示，未截断时悬停保持安静。
      expect(within(list).getByText('默认租户')).toHaveClass('table-panel-ellipsis-tip');
      expect(within(list).getByText('默认租户')).not.toHaveAttribute('title');
      expect(within(list).getByText('default')).not.toHaveAttribute('title');

      fireEvent.click(within(list).getByText('其他租户'));
      await waitFor(() => expect(switchTenant).toHaveBeenCalledWith(2));
      await waitFor(() => {
        const tabsState = useTabsStore.getState();
        // After switch completes, reset() clears leftovers and allows AdminLayout
        // to rebuild the home/workbench tab (effect not mounted in this unit test).
        expect(tabsState.tabs).toEqual([]);
        expect(tabsState.suppressRebuild).toBe(false);
      });
    } finally {
      useAuthStore.setState({ switchTenant: originalSwitchTenant });
    }
  }, 120000);
});

describe('TippedDropdown', () => {
  afterEach(cleanup);

  it('shows the tip on hover and hides it once the menu opens', async () => {
    renderDropdown();
    const button = screen.getByRole('button', { name: 'lang' });

    fireEvent.mouseEnter(button);
    await waitFor(() => {
      const tip = document.querySelector('.ant-tooltip');
      expect(tip).not.toBeNull();
      expect(tip?.className).not.toContain('ant-tooltip-hidden');
    });

    fireEvent.click(button);
    await waitFor(() => {
      expect(screen.getByText('English')).toBeTruthy();
      expect(document.querySelector('.ant-tooltip')?.className).toContain('ant-tooltip-hidden');
    });
  }, 120000);

  it('still reports the picked item', async () => {
    const { onSelect } = renderDropdown();
    fireEvent.click(screen.getByRole('button', { name: 'lang' }));

    fireEvent.click(await screen.findByText('English'));

    await waitFor(() => expect(onSelect).toHaveBeenCalled());
    expect(onSelect.mock.calls[0][0].key).toBe('en-US');
  }, 120000);
});

describe('shouldShowPreferencesFloat', () => {
  it('falls back to the float button when either header or sidebar disappears in auto mode', () => {
    const base = structuredClone(defaultPreferences);
    expect(shouldShowPreferencesFloat(base)).toBe(false);

    const headerHidden = { ...base, header: { ...base.header, hidden: true } };
    const headerDisabled = { ...base, header: { ...base.header, enable: false } };
    const sidebarHidden = { ...base, sidebar: { ...base.sidebar, hidden: true } };
    const sidebarDisabled = { ...base, sidebar: { ...base.sidebar, enable: false } };
    expect(shouldShowPreferencesFloat(headerHidden)).toBe(true);
    expect(shouldShowPreferencesFloat(headerDisabled)).toBe(true);
    expect(shouldShowPreferencesFloat(sidebarHidden)).toBe(true);
    expect(shouldShowPreferencesFloat(sidebarDisabled)).toBe(true);
  });

  it('keeps fixed, none and disabled preferences semantics', () => {
    const base = structuredClone(defaultPreferences);
    const withPosition = (position: typeof base.app.preferencesButtonPosition) => ({
      ...base,
      app: { ...base.app, preferencesButtonPosition: position },
    });
    expect(shouldShowPreferencesFloat(withPosition('fixed'))).toBe(true);
    expect(shouldShowPreferencesFloat(withPosition('header'))).toBe(false);
    expect(shouldShowPreferencesFloat(withPosition('user-dropdown'))).toBe(false);
    expect(shouldShowPreferencesFloat(withPosition('none'))).toBe(false);
    expect(shouldShowPreferencesFloat({ ...base, app: { ...base.app, enablePreferences: false } })).toBe(false);
  });
});
