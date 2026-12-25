import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  createResourceApi: vi.fn(),
  deleteResourceApi: vi.fn(),
  getResourceApi: vi.fn(),
  getRoleGrantsApi: vi.fn(),
  listDepartmentsApi: vi.fn(),
  listDictionaryValuesApi: vi.fn(),
  listMenusApi: vi.fn(),
  listAssignableMenusApi: vi.fn(),
  listPositionsApi: vi.fn(),
  listResourceApi: vi.fn(),
  listRolesApi: vi.fn(),
  listUserTenantsApi: vi.fn(),
  resetUserPasswordApi: vi.fn(),
  saveRoleGrantsApi: vi.fn(),
  unbindUserSocialBindingApi: vi.fn(),
  updateResourceApi: vi.fn(),
  updateResourceStatusApi: vi.fn(),
}));
const {
  createResourceApi,
  getResourceApi,
  listDepartmentsApi,
  listDictionaryValuesApi,
  listPositionsApi,
  listResourceApi,
  listRolesApi,
  listUserTenantsApi,
  resetUserPasswordApi,
  unbindUserSocialBindingApi,
  updateResourceApi,
  updateResourceStatusApi,
} = apiMocks;

const GENDER_DICT = {
  displayType: 'segmented',
  items: [
    { id: 5, label: '男', value: 'male' },
    { id: 6, label: '女', value: 'female' },
    { id: 7, label: '保密', value: 'unknown' },
  ],
};

const resizeObserverCallbacks: ResizeObserverCallback[] = [];
class ResizeObserverMock {
  constructor(callback: ResizeObserverCallback) {
    resizeObserverCallbacks.push(callback);
  }
  disconnect() {}
  observe() {
    // Tag-overflow tests drive resize via resizeObserverCallbacks; eager
    // observe() callbacks here stack microtasks across the heavy UserPage suite
    // and push wall time past the global timeout under jsdom.
  }
  unobserve() {}
}
vi.stubGlobal('ResizeObserver', ResizeObserverMock);

// Static antd message mounts its own React root on a timer. Under jsdom that
// render can land after this file's environment is torn down and surfaces as
// an unhandled "window is not defined" from react-dom's scheduler.
vi.mock('antd', async (importOriginal) => {
  const actual = await importOriginal<typeof import('antd')>();
  return {
    ...actual,
    message: { ...actual.message, error: vi.fn(), success: vi.fn(), info: vi.fn(), warning: vi.fn() },
  };
});

vi.mock('@/api/system', () => ({
  createResourceApi: apiMocks.createResourceApi,
  deleteResourceApi: apiMocks.deleteResourceApi,
  getResourceApi: apiMocks.getResourceApi,
  getUserApi: (id: number) => apiMocks.getResourceApi(`/system/users/${id}`),
  getRoleGrantsApi: apiMocks.getRoleGrantsApi,
  listDepartmentsApi: apiMocks.listDepartmentsApi,
  listDictionaryValuesApi: apiMocks.listDictionaryValuesApi,
  listMenusApi: apiMocks.listMenusApi,
  listAssignableMenusApi: apiMocks.listAssignableMenusApi,
  listPositionsApi: apiMocks.listPositionsApi,
  listResourceApi: apiMocks.listResourceApi,
  listRolesApi: apiMocks.listRolesApi,
  listUserTenantsApi: apiMocks.listUserTenantsApi,
  resetUserPasswordApi: apiMocks.resetUserPasswordApi,
  saveRoleGrantsApi: apiMocks.saveRoleGrantsApi,
  storageFileContentUrl: (id: number) => `/api/system/files/${id}/content`,
  unbindUserSocialBindingApi: apiMocks.unbindUserSocialBindingApi,
  updateResourceApi: apiMocks.updateResourceApi,
  updateResourceStatusApi: apiMocks.updateResourceStatusApi,
  updateResourceEnabledApi: apiMocks.updateResourceStatusApi,
  updateResourceVisibleApi: vi.fn(),
}));

// Grant drawer renders menu icons via iconNode; stub the Lucide catalog like menu.test.
vi.mock('@/router/menu-utils', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/router/menu-utils')>();
  const StubIcon = (props: { size?: number }) => (
    <svg aria-hidden data-testid="stub-icon" height={props.size ?? 18} width={props.size ?? 18} />
  );
  return {
    ...actual,
    getLucideIconList: () => ([
      { Component: StubIcon, search: 'shield-check ShieldCheck', value: 'lucide:shield-check' },
      { Component: StubIcon, search: 'users Users', value: 'lucide:users' },
      { Component: StubIcon, search: 'network Network', value: 'lucide:network' },
    ]),
  };
});

vi.mock('@/stores/access', () => ({
  hasAccessByCodes: () => true,
  useAccessStore: Object.assign(
    (selector?: (state: { userInfo: { passwordMinLength: number; userId: string } | null }) => unknown) => {
      const state = { userInfo: { passwordMinLength: 8, userId: '1' } };
      return selector ? selector(state) : state;
    },
    { getState: () => ({ accessCodes: ['*'], userInfo: { passwordMinLength: 8, userId: '1', isSuperAdmin: true } }) },
  ),
}));

const preferencesState = {
  preferences: {
    app: { timezone: 'Asia/Shanghai' },
    custom: { defaultTableSize: 20, enableFormFullscreen: false },
  },
};
vi.mock('@/stores/preferences', () => ({
  usePreferencesStore: Object.assign(
    (selector?: (state: typeof preferencesState) => unknown) => (selector ? selector(preferencesState) : preferencesState),
    { getState: () => preferencesState },
  ),
}));

vi.mock('@/components/TablePanel', () => ({
  TablePanel: ({ columns, dataSource }: { columns: Array<{ dataIndex?: string; render?: (value: unknown, row: Record<string, unknown>) => React.ReactNode }>; dataSource: Array<Record<string, unknown>> }) => (
    <div data-testid="user-table">
      {dataSource.map((row) => (
        <div key={String(row.id)}>
          {columns.map((column, index) => (
            <div key={column.dataIndex || index}>{column.render ? column.render(column.dataIndex ? row[column.dataIndex] : undefined, row) : String(column.dataIndex ? row[column.dataIndex] ?? '' : '')}</div>
          ))}
        </div>
      ))}
    </div>
  ),
}));
vi.mock('@/components/FormDrawer', () => ({
  FormDrawer: ({ children, onOk, open, title }: { children: React.ReactNode; onOk?: () => void | Promise<void>; open: boolean; title?: React.ReactNode }) =>
    open ? (
      <div aria-label={typeof title === 'string' ? title : undefined} role="dialog">
        <button type="button" onClick={() => void onOk?.()}>保存</button>
        {children}
      </div>
    ) : null,
}));
vi.mock('@/components/Page', () => ({ Page: ({ children }: { children: React.ReactNode }) => <>{children}</> }));

import { useSystemConfigStore } from '@/stores/system-config';
import { UserPage } from './users';

function mockUsersList(result: { items: Record<string, unknown>[]; total: number } | Record<string, unknown>[]) {
  // The platform user page now derives row actions from tenant membership:
  // default rows to an active member with no other affiliations unless a test
  // overrides those fields explicitly.
  const normalized = Array.isArray(result)
    ? result
    : {
        ...result,
        items: result.items.map((item) => ({
          tenantMember: true,
          membershipCount: 0,
          ...item,
        })),
      };
  listResourceApi.mockImplementation((path: string) => {
    if (path === '/system/users') return Promise.resolve(normalized);
    if (path === '/system/roles') return Promise.resolve([]);
    return Promise.resolve([]);
  });
}

async function waitForUserPageReady() {
  await waitFor(() => expect(listResourceApi).toHaveBeenCalled());
  await screen.findByRole('button', { name: /^新增$/ });
}

async function openCreateUserDrawer() {
  fireEvent.click(screen.getByRole('button', { name: /^新增$/ }));
  await waitFor(
    () => expect(screen.getByLabelText('账号', { selector: 'input' })).toBeInTheDocument(),
    { timeout: 15000 },
  );
}

async function flushPendingUi() {
  // Let antd Form debounce / Tree measure timers settle while jsdom still exists.
  await new Promise((resolve) => setTimeout(resolve, 50));
}

function removeAntdPortals() {
  for (const selector of [
    '.ant-select-dropdown',
    '.ant-tooltip',
    '.ant-modal-root',
    '.ant-notification',
    '.ant-message',
  ]) {
    document.querySelectorAll(selector).forEach((node) => node.remove());
  }
}

describe('UserPage query form', () => {
  afterEach(async () => {
    cleanup();
    removeAntdPortals();
    await flushPendingUi();
    useSystemConfigStore.setState({ loaded: false, values: {} });
  });

  beforeEach(() => {
    resizeObserverCallbacks.length = 0;
    listDepartmentsApi.mockReset();
    listDictionaryValuesApi.mockReset().mockResolvedValue(GENDER_DICT);
    listPositionsApi.mockReset();
    listRolesApi.mockReset();
    listResourceApi.mockReset();
    listUserTenantsApi.mockReset();
    createResourceApi.mockReset();
    getResourceApi.mockReset();
    unbindUserSocialBindingApi.mockReset().mockResolvedValue(undefined);
    updateResourceApi.mockReset();
    updateResourceStatusApi.mockReset();
    listDepartmentsApi.mockResolvedValue([
      { id: 3, name: '研发部', parentId: 0, enabled: true },
      { id: 4, name: '前端组', parentId: 3, enabled: true },
    ]);
    listPositionsApi.mockResolvedValue({ items: [] });
    listRolesApi.mockResolvedValue([]);
    mockUsersList({ items: [], total: 0 });
    createResourceApi.mockResolvedValue({ id: 10 });
    updateResourceApi.mockResolvedValue(undefined);
    updateResourceStatusApi.mockResolvedValue(undefined);
  });

  it('loads the first page without filters initially', async () => {
    render(<UserPage />);

    await waitFor(() => expect(listResourceApi).toHaveBeenCalledWith('/system/users', expect.objectContaining({ page: 1, pageSize: 20, allTenants: true })));
  });

  it('opens the fullscreen image preview when clicking a list avatar', async () => {
    mockUsersList({
      items: [{ id: 9, username: 'alice', nickname: 'Alice', avatarFileId: 12, enabled: true }],
      total: 1,
    });
    render(<UserPage />);

    fireEvent.click(await screen.findByRole('button', { name: '预览' }));
    expect(await screen.findByRole('dialog', { name: '预览' })).toBeInTheDocument();
  });

  it('shows an em dash for missing list data', async () => {
    mockUsersList({
      items: [{ id: 9, username: 'alice', nickname: null, mobile: '', roleNames: '', positionNames: null, departmentName: '', enabled: null, createdAt: null }],
      total: 1,
    });
    const { container } = render(<UserPage />);
    await screen.findByRole('button', { name: '修改' });

    expect(container).toHaveTextContent('—');
    expect(screen.queryByRole('switch')).not.toBeInTheDocument();
  });

  it('submits keyword filters and resets them', async () => {
    render(<UserPage />);
    await waitFor(() => expect(listResourceApi).toHaveBeenCalled());

    fireEvent.change(screen.getByPlaceholderText('账号或手机号'), { target: { value: 'alice' } });
    fireEvent.click(screen.getByRole('button', { name: /查\s*询/ }));
    await waitFor(() => expect(listResourceApi).toHaveBeenLastCalledWith('/system/users', expect.objectContaining({ keyword: 'alice', page: 1, pageSize: 20 })));

    fireEvent.click(screen.getByRole('button', { name: /重\s*置/ }));
    await waitFor(() => expect(listResourceApi).toHaveBeenLastCalledWith('/system/users', expect.objectContaining({ page: 1, pageSize: 20 })));
  });

  it('makes the created-at range picker select-only', async () => {
    render(<UserPage />);
    await waitFor(() => expect(listResourceApi).toHaveBeenCalled());

    const pickerInputs = screen.getAllByPlaceholderText('创建时间');
    expect(pickerInputs).toHaveLength(2);
    expect(pickerInputs[0]).toHaveAttribute('readonly');
    expect(pickerInputs[1]).toHaveAttribute('readonly');
  });

  it('submits the selected disabled status', async () => {
    render(<UserPage />);
    await waitFor(() => expect(listResourceApi).toHaveBeenCalled());

    const toolbar = screen.getByRole('search');
    // The status select is the first combobox; the social filters follow it.
    fireEvent.mouseDown(within(toolbar).getAllByRole('combobox')[0]);
    fireEvent.click(await screen.findByText('禁用'));
    fireEvent.click(screen.getByRole('button', { name: /查\s*询/ }));

    await waitFor(() =>
      expect(listResourceApi).toHaveBeenLastCalledWith(
        '/system/users',
        expect.objectContaining({ page: 1, pageSize: 20, enabled: false }),
      ),
    );
  });

  it('submits the social binding and provider filters', async () => {
    render(<UserPage />);
    await waitFor(() => expect(listResourceApi).toHaveBeenCalled());

    const toolbar = screen.getByRole('search');
    const comboboxes = within(toolbar).getAllByRole('combobox');
    // [0] status, [1] binding status, [2] provider.
    fireEvent.mouseDown(comboboxes[1]);
    fireEvent.click(
      await screen.findByText('已绑定', { selector: '.ant-select-item-option-content' }),
    );
    fireEvent.mouseDown(comboboxes[2]);
    fireEvent.click(
      await screen.findByText('GitHub', { selector: '.ant-select-item-option-content' }),
    );
    fireEvent.click(screen.getByRole('button', { name: /查\s*询/ }));

    await waitFor(() =>
      expect(listResourceApi).toHaveBeenLastCalledWith(
        '/system/users',
        expect.objectContaining({
          page: 1,
          pageSize: 20,
          socialBound: 'true',
          socialProvider: 'github',
        }),
      ),
    );
  });

  it('shows one tag per social binding in the list column', async () => {
    mockUsersList({
      items: [
        {
          id: 9,
          username: 'alice',
          nickname: 'Alice',
          enabled: true,
          socialBindings: [
            {
              id: 3,
              providerType: 'github',
              providerName: 'GitHub 生产',
              externalUserId: '1001',
              externalUsername: 'alice-gh',
              externalEmail: 'alice@example.com',
              boundAt: '2026-12-01T10:20:30+08:00',
              lastLoginAt: null,
            },
            {
              id: 4,
              providerType: 'wechat',
              providerName: '微信登录',
              externalUserId: 'wx-1002',
              externalUsername: 'alice-wx',
              externalEmail: '',
              boundAt: '2026-12-02T10:20:30+08:00',
              lastLoginAt: '2026-12-03T09:00:00+08:00',
            },
          ],
        },
      ],
      total: 1,
    });

    render(<UserPage />);
    await screen.findByText('Alice');

    const row = screen.getByText('Alice').closest('div[data-testid="user-table"] > div')!;
    const visibleTags = Array.from(
      row.querySelectorAll('.list-tag-cell > .ant-tag'),
    ).map((node) => node.textContent);
    expect(visibleTags).toEqual(['GitHub', '微信扫码']);
  });

  it('shows the provider label without a username tooltip on a social binding tag', async () => {
    mockUsersList({
      items: [
        {
          id: 9,
          username: 'alice',
          nickname: 'Alice',
          enabled: true,
          socialBindings: [
            {
              id: 3,
              providerType: 'github',
              providerName: 'GitHub 生产',
              externalUserId: '1001',
              externalUsername: 'alice-gh',
              externalEmail: 'alice@example.com',
              boundAt: '2026-12-01T10:20:30+08:00',
              lastLoginAt: null,
            },
          ],
        },
      ],
      total: 1,
    });

    render(<UserPage />);
    await screen.findByText('Alice');

    const row = screen.getByText('Alice').closest('div[data-testid="user-table"] > div')!;
    const tag = row.querySelector('.list-tag-cell > .ant-tag') as HTMLElement;
    expect(tag.textContent).toBe('GitHub');
    expect(screen.queryByText('GitHub 生产')).toBeNull();
    fireEvent.mouseEnter(tag);

    await waitFor(() => expect(screen.queryByText('@alice-gh')).toBeNull());
    expect(screen.queryByText('GitHub · alice-gh')).toBeNull();
  });

  it('opens the whole user detail drawer when clicking a social binding tag', async () => {
    const row = {
      id: 9,
      username: 'alice',
      nickname: 'Alice',
      gender: 2,
      mobile: '13800000000',
      email: 'alice@example.com',
      enabled: true,
      departmentName: '研发部',
      roleNames: '普通员工',
      positionNames: '前端工程师',
      membershipCount: 1,
      lastLoginAt: '2026-12-02T08:00:00+08:00',
      lastLoginIp: '10.0.0.1',
      createdAt: '2026-12-01T10:00:00+08:00',
      socialBindings: [
        {
          id: 3,
          providerType: 'github',
          providerName: 'GitHub 生产',
          externalUserId: '1001',
          externalUsername: 'alice-gh',
          externalEmail: 'alice-social@example.com',
          boundAt: '2026-12-01T10:20:30+08:00',
          lastLoginAt: '2026-12-02T08:00:00+08:00',
        },
      ],
    };
    mockUsersList({ items: [row], total: 1 });
    getResourceApi.mockResolvedValue({ ...row, remark: '内部账号' });

    render(<UserPage />);
    await screen.findByText('Alice');

    const tableRow = screen.getByText('Alice').closest('div[data-testid="user-table"] > div')!;
    fireEvent.click(tableRow.querySelector('.list-tag-cell > .ant-tag') as HTMLElement);

    expect(await screen.findByText('用户详情')).toBeInTheDocument();
    await waitFor(() => expect(getResourceApi).toHaveBeenCalledWith('/system/users/9'));
    const drawer = document.querySelector('.ant-drawer-section') as HTMLElement;
    expect(await within(drawer).findByText('内部账号')).toBeInTheDocument();
    expect(within(drawer).getByText('alice')).toBeInTheDocument();
    expect(within(drawer).getByText('Alice')).toBeInTheDocument();
    expect(within(drawer).getByText('女')).toBeInTheDocument();
    expect(within(drawer).getByText('13800000000')).toBeInTheDocument();
    expect(within(drawer).getByText('alice@example.com')).toBeInTheDocument();
    expect(within(drawer).getByText('研发部')).toBeInTheDocument();
    expect(within(drawer).getByText('普通员工')).toBeInTheDocument();
    expect(within(drawer).getByText('前端工程师')).toBeInTheDocument();
    expect(within(drawer).getByText('10.0.0.1')).toBeInTheDocument();
    expect(within(drawer).getByText('@alice-gh')).toBeInTheDocument();
    expect(within(drawer).getByText('alice-social@example.com')).toBeInTheDocument();
    expect(within(drawer).getByText('1001')).toBeInTheDocument();

    const firstDescRow = drawer.querySelector(
      '.ant-descriptions-row',
    ) as HTMLElement;
    expect(firstDescRow.children).toHaveLength(4);

    const collapse = drawer.querySelector('.ant-collapse') as HTMLElement;
    expect(collapse).toBeInTheDocument();
    expect(collapse.querySelector('.ant-collapse-item-active')).toBeInTheDocument();
    expect(within(collapse).getByText('社交绑定')).toBeInTheDocument();

    const card = drawer.querySelector('.social-binding-card') as HTMLElement;
    expect(card).toBeInTheDocument();
    expect(card.querySelector('.social-binding-icon')).toBeInTheDocument();
    expect(within(card).getByText('已绑定')).toBeInTheDocument();
    expect(card.querySelectorAll('.social-binding-fact')).toHaveLength(4);
  });

  it('shows an empty card in the user detail drawer when no social bindings exist', async () => {
    mockUsersList({
      items: [{ id: 9, username: 'alice', nickname: 'Alice', enabled: true }],
      total: 1,
    });
    getResourceApi.mockResolvedValue({
      id: 9,
      username: 'alice',
      nickname: 'Alice',
      enabled: true,
      socialBindings: [],
    });

    render(<UserPage />);
    await waitForUserPageReady();
    fireEvent.click(screen.getByRole('button', { name: /详\s*情/ }));

    expect(await screen.findByText('用户详情')).toBeInTheDocument();
    const drawer = document.querySelector('.ant-drawer-section') as HTMLElement;
    expect(await within(drawer).findByText('该账号未绑定社交账号')).toBeInTheDocument();
    expect(drawer.querySelector('.social-binding-empty')).toBeInTheDocument();
    expect(drawer.querySelector('.social-binding-card')).toBeNull();
  });

  it('opens the whole user detail from the row detail action', async () => {
    mockUsersList({
      items: [{ id: 9, username: 'alice', nickname: 'Alice', enabled: true }],
      total: 1,
    });
    getResourceApi.mockResolvedValue({
      id: 9,
      username: 'alice',
      nickname: 'Alice',
      enabled: true,
      remark: '内部账号',
      socialBindings: [
        {
          id: 3,
          providerType: 'github',
          providerName: 'GitHub 生产',
          externalUserId: '1001',
          externalUsername: 'alice-gh',
          externalEmail: 'alice@example.com',
          boundAt: '2026-12-01T10:20:30+08:00',
          lastLoginAt: null,
        },
      ],
    });

    render(<UserPage />);
    await waitForUserPageReady();
    fireEvent.click(screen.getByRole('button', { name: /详\s*情/ }));

    expect(await screen.findByText('用户详情')).toBeInTheDocument();
    await waitFor(() => expect(getResourceApi).toHaveBeenCalledWith('/system/users/9'));
    const drawer = document.querySelector('.ant-drawer-section') as HTMLElement;
    expect(await within(drawer).findByText('内部账号')).toBeInTheDocument();
    expect(within(drawer).getByText('@alice-gh')).toBeInTheDocument();
  });

  it('lists every binding in the edit drawer and unbinds them one at a time', async () => {
    mockUsersList({
      items: [{ id: 9, username: 'alice', nickname: 'Alice', enabled: true }],
      total: 1,
    });
    const githubBinding = {
      id: 3,
      providerType: 'github',
      providerName: 'GitHub 生产',
      externalUserId: '1001',
      externalUsername: 'alice-gh',
      externalEmail: 'alice@example.com',
      boundAt: '2026-12-01T10:20:30+08:00',
      lastLoginAt: '2026-12-02T08:00:00+08:00',
    };
    const wechatBinding = {
      id: 4,
      providerType: 'wechat',
      providerName: '微信登录',
      externalUserId: 'wx-1002',
      externalUsername: 'alice-wx',
      externalEmail: '',
      boundAt: '2026-12-02T10:20:30+08:00',
      lastLoginAt: null,
    };
    const baseDetail = {
      id: 9,
      username: 'alice',
      nickname: 'Alice',
      enabled: true,
      mustChangePassword: true,
    };
    getResourceApi
      .mockResolvedValueOnce({ ...baseDetail, socialBindings: [githubBinding, wechatBinding] })
      .mockResolvedValueOnce({ ...baseDetail, socialBindings: [wechatBinding] })
      .mockResolvedValue({ ...baseDetail, socialBindings: [] });

    render(<UserPage />);
    await waitForUserPageReady();
    fireEvent.click(await screen.findByRole('button', { name: '修改' }));
    await waitFor(() => expect(getResourceApi).toHaveBeenCalledWith('/system/users/9'));

    expect(await screen.findByText('alice-gh')).toBeInTheDocument();
    expect(screen.getByText('alice-wx')).toBeInTheDocument();

    // Unbind the first binding; the second row survives the detail reload.
    fireEvent.click(screen.getAllByRole('button', { name: '解绑' })[0]);
    await screen.findByText('解绑后该用户将无法再使用此社交账号登录。');
    let confirmButtons = screen.getAllByRole('button', { name: /解\s*绑/ });
    fireEvent.click(confirmButtons[confirmButtons.length - 1]);

    await waitFor(() => expect(unbindUserSocialBindingApi).toHaveBeenCalledWith(9, 3));
    await waitFor(() => expect(screen.queryByText('alice-gh')).not.toBeInTheDocument());
    expect(screen.getByText('alice-wx')).toBeInTheDocument();

    // The remaining row still targets its own binding.
    fireEvent.click(screen.getAllByRole('button', { name: '解绑' })[0]);
    await screen.findByText('解绑后该用户将无法再使用此社交账号登录。');
    confirmButtons = screen.getAllByRole('button', { name: /解\s*绑/ });
    fireEvent.click(confirmButtons[confirmButtons.length - 1]);

    await waitFor(() => expect(unbindUserSocialBindingApi).toHaveBeenCalledWith(9, 4));
    await waitFor(() => expect(listResourceApi).toHaveBeenCalledTimes(3));
  });

  it('lists social bindings in the edit drawer and unbinds one through the user route', async () => {
    mockUsersList({
      items: [{ id: 9, username: 'alice', nickname: 'Alice', enabled: true }],
      total: 1,
    });
    const detail = {
      id: 9,
      username: 'alice',
      nickname: 'Alice',
      enabled: true,
      mustChangePassword: true,
      socialBindings: [
        {
          id: 3,
          providerType: 'github',
          providerName: 'GitHub 生产',
          externalUserId: '1001',
          externalUsername: 'alice-gh',
          externalEmail: 'alice@example.com',
          boundAt: '2026-12-01T10:20:30+08:00',
          lastLoginAt: '2026-12-02T08:00:00+08:00',
        },
      ],
    };
    getResourceApi.mockResolvedValue(detail);

    render(<UserPage />);
    await waitForUserPageReady();
    fireEvent.click(await screen.findByRole('button', { name: '修改' }));
    await waitFor(() => expect(getResourceApi).toHaveBeenCalledWith('/system/users/9'));

    expect(await screen.findByText('社交绑定')).toBeInTheDocument();
    expect(screen.getByText('alice-gh')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '解绑' }));
    await screen.findByText('解绑后该用户将无法再使用此社交账号登录。');
    // The trigger and the Popconfirm OK share the label (antd inserts a space
    // between two CJK characters on the plain OK button); the last is the confirm.
    const confirmButtons = screen.getAllByRole('button', { name: /解\s*绑/ });
    fireEvent.click(confirmButtons[confirmButtons.length - 1]);

    await waitFor(() => expect(unbindUserSocialBindingApi).toHaveBeenCalledWith(9, 3));
    await waitFor(() => expect(listResourceApi).toHaveBeenCalledTimes(2));
  });

  it('shows account and password rules as always-visible help under the fields', async () => {
    render(<UserPage />);
    await waitForUserPageReady();
    await openCreateUserDrawer();

    const usernameItem = screen.getByLabelText('账号', { selector: 'input' }).closest('.ant-form-item') as HTMLElement;
    expect(within(usernameItem).queryByRole('button', { name: '字段说明' })).toBeNull();
    expect(usernameItem.querySelector('.ant-form-item-extra')?.textContent).toContain('字母开头');

    const passwordItem = screen.getByLabelText('密码', { selector: 'input' }).closest('.ant-form-item') as HTMLElement;
    expect(within(passwordItem).queryByRole('button', { name: '字段说明' })).toBeNull();
    expect(passwordItem.querySelector('.ant-form-item-extra')?.textContent).toContain('8-64');
  });

  it('renders the first-login password switch as a setting row on create', async () => {
    render(<UserPage />);
    await waitForUserPageReady();
    await openCreateUserDrawer();

    expect(screen.getByText('首次改密', { selector: '.switch-setting-title' })).toBeInTheDocument();
    expect(screen.getByText('登录后须先修改密码才能使用系统')).toBeInTheDocument();
    expect(screen.getByRole('switch', { name: '首次改密' })).toHaveAttribute('aria-checked', 'true');
  });

  it('does not invent resting placeholders on the create-user form fields', async () => {
    render(<UserPage />);
    await waitForUserPageReady();

    await openCreateUserDrawer();

    expect(screen.getByLabelText('账号', { selector: 'input' })).toBeInTheDocument();
    expect(screen.queryByPlaceholderText('请输入账号')).toBeNull();
    expect(screen.queryByPlaceholderText('请输入密码')).toBeNull();
    expect(screen.queryByPlaceholderText('请输入昵称')).toBeNull();
    expect(screen.queryByPlaceholderText('请输入手机号')).toBeNull();
    expect(screen.queryByPlaceholderText('请输入邮箱')).toBeNull();
    expect(screen.queryByPlaceholderText('请输入备注')).toBeNull();
  });

  it('shows why an already-typed value was rejected when saving a user', async () => {
    render(<UserPage />);
    await waitForUserPageReady();

    await openCreateUserDrawer();
    fireEvent.change(screen.getByLabelText('账号', { selector: 'input' }), { target: { value: 'admin1' } });
    fireEvent.change(screen.getByLabelText('密码', { selector: 'input' }), { target: { value: 'StrongPwd1!' } });
    fireEvent.change(screen.getByLabelText('昵称', { selector: 'input' }), { target: { value: '管理员' } });
    fireEvent.change(screen.getByLabelText('手机号'), { target: { value: '123' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    // A non-empty invalid value cannot fall back to the placeholder, so the
    // reason has to render as the field's error line.
    expect(await screen.findByText('请输入 11 位中国大陆手机号')).toBeInTheDocument();
    expect(createResourceApi).not.toHaveBeenCalled();
  });

  it('opens the edit drawer with the selected row while user details load', async () => {
    mockUsersList({ items: [{ id: 9, username: 'alice', nickname: 'Alice', enabled: true }], total: 1 });
    let resolveUserDetail: (detail: Record<string, unknown>) => void = () => undefined;
    getResourceApi.mockImplementation(() => new Promise((resolve) => { resolveUserDetail = resolve; }));

    render(<UserPage />);
    await waitForUserPageReady();
    fireEvent.click(await screen.findByRole('button', { name: '修改' }));

    expect((await screen.findByLabelText('账号', { selector: 'input' }))).toHaveValue('alice');
    expect(screen.getByLabelText('昵称')).toHaveValue('Alice');
    expect(getResourceApi).toHaveBeenCalledWith('/system/users/9');
    resolveUserDetail({ id: 9, username: 'alice', nickname: 'Alice', enabled: true });
  });

  it('does not send role, department or position fields when editing a user', async () => {
    mockUsersList({ items: [{ id: 9, username: 'alice', nickname: 'Alice', enabled: true }], total: 1 });
    getResourceApi.mockResolvedValue({ id: 9, username: 'alice', nickname: 'Alice', gender: 0, enabled: true, mustChangePassword: true });

    render(<UserPage />);
    await waitForUserPageReady();
    fireEvent.click(await screen.findByRole('button', { name: '修改' }));
    await waitFor(() => expect(getResourceApi).toHaveBeenCalledWith('/system/users/9'));
    await waitFor(() => expect(screen.getByLabelText('昵称')).toHaveValue('Alice'));
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() =>
      expect(updateResourceApi).toHaveBeenCalledWith(
        '/system/users',
        9,
        expect.not.objectContaining({
          departmentId: expect.anything(),
          roleIds: expect.anything(),
          positionIds: expect.anything(),
        }),
      ),
    );
  });

  it('toggles user status through the dedicated endpoint', async () => {
    mockUsersList({ items: [{ id: 9, username: 'alice', nickname: 'Alice', enabled: true }], total: 1 });
    getResourceApi.mockResolvedValue({ id: 9, adminTenantNames: [] });

    render(<UserPage />);

    const statusSwitch = await screen.findByRole('switch');
    expect(statusSwitch).toHaveAttribute('aria-checked', 'true');
    fireEvent.click(statusSwitch);

    await waitFor(() => expect(updateResourceStatusApi).toHaveBeenCalledWith('/system/users', 9, false));
    // Disabling checks adminTenantNames through the detail API first; the
    // status change itself still goes through the dedicated endpoint.
    expect(getResourceApi).toHaveBeenCalledWith('/system/users/9');
    expect(updateResourceApi).not.toHaveBeenCalled();
  });

  it('disables password reset for the built-in super admin only', async () => {
    mockUsersList({
      items: [
        { id: 1, username: 'admin', nickname: 'Super Admin', enabled: true, isSuperAdmin: true },
        { id: 2, username: 'alice', nickname: 'Alice', enabled: true, isSuperAdmin: false },
      ],
      total: 2,
    });

    render(<UserPage />);
    await screen.findByText('Alice');

    const rowOf = (name: string) => screen.getByText(name).closest('div[data-testid="user-table"] > div');
    expect(within(rowOf('Super Admin')!).getByRole('button', { name: '重置密码' })).toBeDisabled();
    expect(within(rowOf('Alice')!).getByRole('button', { name: '重置密码' })).toBeEnabled();
  });

  it('shows only the account on the reset-password modal', async () => {
    mockUsersList({ items: [{ id: 9, username: 'alice', nickname: 'Alice', enabled: true }], total: 1 });
    resetUserPasswordApi.mockResolvedValue(undefined);

    render(<UserPage />);
    await waitForUserPageReady();
    fireEvent.click(await screen.findByRole('button', { name: '重置密码' }));

    await waitFor(() => expect(screen.getByText('用户账号')).toBeInTheDocument());
    expect(screen.getByDisplayValue('alice')).toBeInTheDocument();
    expect(screen.queryByText('用户昵称')).toBeNull();
  });

  it('hides the first-login password-change switch while editing a user', async () => {
    mockUsersList({ items: [{ id: 9, username: 'alice', nickname: 'Alice', enabled: true }], total: 1 });
    getResourceApi.mockResolvedValue({ id: 9, username: 'alice', nickname: 'Alice', enabled: true, mustChangePassword: true });

    render(<UserPage />);
    await waitForUserPageReady();
    fireEvent.click(await screen.findByRole('button', { name: '修改' }));
    await waitFor(() => expect(screen.getByLabelText('昵称')).toHaveValue('Alice'));

    expect(screen.queryByText('首次改密')).not.toBeInTheDocument();
  });

  it('does not validate the account when editing a legacy user', async () => {
    // 'legacy user' violates username format (letter start; letters/digits/_ only).
    // Editing must not re-validate an immutable account, or saving is blocked.
    mockUsersList({ items: [{ id: 9, username: 'legacy user', nickname: 'Alice', enabled: true }], total: 1 });
    getResourceApi.mockResolvedValue({ id: 9, username: 'legacy user', nickname: 'Alice', enabled: true, mustChangePassword: true });

    render(<UserPage />);
    await waitForUserPageReady();
    fireEvent.click(await screen.findByRole('button', { name: '修改' }));
    await waitFor(() => expect(screen.getByLabelText('昵称')).toHaveValue('Alice'));
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(updateResourceApi).toHaveBeenCalledWith('/system/users', 9, expect.objectContaining({ username: 'legacy user' })));
  });

  it('keeps mustChangePassword in the edit payload after hiding the switch', async () => {
    mockUsersList({ items: [{ id: 9, username: 'alice', nickname: 'Alice', enabled: true }], total: 1 });
    getResourceApi.mockResolvedValue({ id: 9, username: 'alice', nickname: 'Alice', enabled: true, mustChangePassword: true });

    render(<UserPage />);
    await waitForUserPageReady();
    fireEvent.click(await screen.findByRole('button', { name: '修改' }));
    await waitFor(() => expect(screen.getByLabelText('昵称')).toHaveValue('Alice'));
    // Wait for loadDetailOnEdit so mapSubmitValues sees editing.mustChangePassword.
    await waitFor(() => expect(getResourceApi).toHaveBeenCalledWith('/system/users/9'));
    await flushPendingUi();
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(updateResourceApi).toHaveBeenCalledWith('/system/users', 9, expect.objectContaining({ mustChangePassword: true })));
  });

  it('opens the tenant list when clicking the tenant count', async () => {
    mockUsersList({
      items: [
        { id: 9, username: 'alice', nickname: 'Alice', enabled: true, membershipCount: 2, tenantMember: true },
      ],
      total: 1,
    });
    listUserTenantsApi.mockResolvedValue({
      items: [
        {
          tenantId: 1,
          tenantCode: 'default',
          tenantName: '默认租户',
          tenantEnabled: true,
          tenantDeleted: false,
          memberEnabled: true,
          isTenantAdmin: true,
          joinedAt: '2026-12-01T10:00:00+08:00',
        },
        {
          tenantId: 2,
          tenantCode: 'beta',
          tenantName: '测试租户',
          tenantEnabled: false,
          tenantDeleted: false,
          memberEnabled: false,
          isTenantAdmin: false,
          joinedAt: '2026-12-02T10:00:00+08:00',
        },
      ],
    });

    render(<UserPage />);
    fireEvent.click(await screen.findByRole('button', { name: '2' }));

    await waitFor(() => expect(listUserTenantsApi).toHaveBeenCalledWith(9));
    expect(await screen.findByText('默认租户')).toBeInTheDocument();
    expect(screen.getByText('测试租户')).toBeInTheDocument();
    expect(screen.getByText('「alice」归属租户')).toBeInTheDocument();
    expect(screen.getByText('租户管理员')).toBeInTheDocument();
    expect(screen.getByText('正常')).toBeInTheDocument();
    expect(screen.getByText('不可用')).toBeInTheDocument();
  });

  it('disables deleting a user that still belongs to a tenant', async () => {
    mockUsersList({
      items: [
        { id: 9, username: 'alice', nickname: 'Alice', enabled: true, membershipCount: 1, tenantMember: true },
        { id: 10, username: 'bob', nickname: 'Bob', enabled: true, membershipCount: 0, tenantMember: false },
      ],
      total: 2,
    });

    render(<UserPage />);
    await screen.findByText('Alice');

    const rowOf = (name: string) =>
      screen.getByText(name).closest('div[data-testid="user-table"] > div');
    expect(within(rowOf('Alice')!).getByRole('button', { name: '删除' })).toBeDisabled();
    expect(within(rowOf('Bob')!).getByRole('button', { name: '删除' })).toBeEnabled();
  });

  it('disables tenant-scoped actions for users outside the current tenant', async () => {
    mockUsersList({
      items: [
        { id: 10, username: 'bob', nickname: 'Bob', enabled: true, membershipCount: 0, tenantMember: false },
      ],
      total: 1,
    });

    render(<UserPage />);
    await screen.findByText('Bob');

    const row = screen.getByText('Bob').closest('div[data-testid="user-table"] > div')!;
    expect(within(row).getByRole('button', { name: '修改' })).toBeDisabled();
    expect(within(row).getByRole('button', { name: '重置密码' })).toBeDisabled();
    expect(within(row).getByRole('switch')).toBeDisabled();
  });
});
