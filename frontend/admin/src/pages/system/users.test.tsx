import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  createResourceApi: vi.fn(),
  deleteResourceApi: vi.fn(),
  getResourceApi: vi.fn(),
  getRoleGrantsApi: vi.fn(),
  listDepartmentsApi: vi.fn(),
  listDictionaryValuesApi: vi.fn(),
  listMenusApi: vi.fn(),
  listPositionsApi: vi.fn(),
  listResourceApi: vi.fn(),
  listRolesApi: vi.fn(),
  resetUserPasswordApi: vi.fn(),
  saveRoleGrantsApi: vi.fn(),
  updateResourceApi: vi.fn(),
  updateResourceStatusApi: vi.fn(),
}));
const {
  createResourceApi,
  getResourceApi,
  getRoleGrantsApi,
  listDepartmentsApi,
  listDictionaryValuesApi,
  listMenusApi,
  listPositionsApi,
  listResourceApi,
  listRolesApi,
  resetUserPasswordApi,
  saveRoleGrantsApi,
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
  getRoleGrantsApi: apiMocks.getRoleGrantsApi,
  listDepartmentsApi: apiMocks.listDepartmentsApi,
  listDictionaryValuesApi: apiMocks.listDictionaryValuesApi,
  listMenusApi: apiMocks.listMenusApi,
  listAssignableMenusApi: apiMocks.listMenusApi,
  listPositionsApi: apiMocks.listPositionsApi,
  listResourceApi: apiMocks.listResourceApi,
  listRolesApi: apiMocks.listRolesApi,
  resetUserPasswordApi: apiMocks.resetUserPasswordApi,
  saveRoleGrantsApi: apiMocks.saveRoleGrantsApi,
  storageFileContentUrl: (id: number) => `/api/system/files/${id}/content`,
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
import { RolePage, UserPage } from './users';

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
    createResourceApi.mockReset();
    getResourceApi.mockReset();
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
    fireEvent.mouseDown(within(toolbar).getByRole('combobox'));
    fireEvent.click(await screen.findByText('禁用'));
    fireEvent.click(screen.getByRole('button', { name: /查\s*询/ }));

    await waitFor(() =>
      expect(listResourceApi).toHaveBeenLastCalledWith(
        '/system/users',
        expect.objectContaining({ page: 1, pageSize: 20, enabled: false }),
      ),
    );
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

    render(<UserPage />);

    const statusSwitch = await screen.findByRole('switch');
    expect(statusSwitch).toHaveAttribute('aria-checked', 'true');
    fireEvent.click(statusSwitch);

    await waitFor(() => expect(updateResourceStatusApi).toHaveBeenCalledWith('/system/users', 9, false));
    expect(getResourceApi).not.toHaveBeenCalled();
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

describe('RolePage system role operations', () => {
  afterEach(async () => {
    cleanup();
    removeAntdPortals();
    await flushPendingUi();
    useSystemConfigStore.setState({ loaded: false, values: {} });
  });

  const rowOf = (container: HTMLElement | null) => container?.closest('div[data-testid="user-table"] > div');

  beforeEach(() => {
    createResourceApi.mockReset();
    getResourceApi.mockReset();
    getRoleGrantsApi.mockReset();
    listDepartmentsApi.mockReset();
    listMenusApi.mockReset();
    listResourceApi.mockReset();
    saveRoleGrantsApi.mockReset();
    updateResourceApi.mockReset();
    updateResourceStatusApi.mockReset();
    getRoleGrantsApi.mockResolvedValue({ dataScope: 1, departmentIds: [], menuIds: [], permissionIds: [] });
    listDepartmentsApi.mockResolvedValue([]);
    listMenusApi.mockResolvedValue([]);
    saveRoleGrantsApi.mockResolvedValue(undefined);
    updateResourceApi.mockResolvedValue(undefined);
    updateResourceStatusApi.mockResolvedValue(undefined);
  });

  it('keeps role status out of the drawer and on the list switch', async () => {
    listResourceApi.mockResolvedValue([{ id: 2, name: '运维', code: 'ops', dataScope: 1, userCount: 0, enabled: false, isSystem: false }]);

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '修改' }));

    await waitFor(() => {
      expect(screen.getByLabelText('角色名称')).toHaveValue('运维');
      expect(screen.getByLabelText('角色编码')).toHaveValue('ops');
      expect(within(screen.getByRole('dialog')).queryByRole('switch')).not.toBeInTheDocument();
    });
    expect(await screen.findByRole('switch')).toHaveAttribute('aria-checked', 'false');
  });

  it('renders data scope as a required dropdown', async () => {
    listResourceApi.mockResolvedValue([]);

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));

    const dataScope = await screen.findByLabelText('数据权限');
    expect(dataScope).toHaveAttribute('role', 'combobox');
    expect(dataScope.closest('.ant-select')).not.toHaveClass('ant-select-show-search');
    expect(document.querySelector('.ant-segmented')).toBeNull();
    fireEvent.mouseDown(dataScope);
    await waitFor(() => {
      const labels = Array.from(document.querySelectorAll('.ant-select-item-option')).map((node) => node.textContent);
      expect(labels).toEqual([
        '全部数据', '仅本人', '本部门', '本部门及下级', '自定义部门',
      ]);
    });
    expect(screen.getAllByText('数据权限').some((node) =>
      node.closest('.ant-form-item')?.querySelector('.ant-form-item-required') !== null,
    )).toBe(true);
  });

  it('requires departments in the role drawer when data scope is custom', async () => {
    listResourceApi.mockResolvedValue([]);
    listDepartmentsApi.mockResolvedValue([{ id: 3, name: '研发部', parentId: 0, enabled: true }]);

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));

    fireEvent.change(await screen.findByLabelText('角色名称'), { target: { value: '客户端' } });
    fireEvent.change(await screen.findByLabelText('角色编码'), { target: { value: 'client' } });

    const dataScope = await screen.findByLabelText('数据权限');
    fireEvent.mouseDown(dataScope);
    fireEvent.click(await screen.findByTitle('自定义部门'));

    expect(await screen.findByLabelText('部门')).toBeInTheDocument();
    await waitFor(() => expect(listDepartmentsApi).toHaveBeenCalled());
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.getByText('请选择部门')).toBeInTheDocument());
    expect(createResourceApi).not.toHaveBeenCalled();
  });

  it('saves custom departments from the role drawer on create', async () => {
    listResourceApi.mockResolvedValue([]);
    listDepartmentsApi.mockResolvedValue([{ id: 3, name: '研发部', parentId: 0, enabled: true }]);
    createResourceApi.mockResolvedValue({ id: 9 });

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));

    fireEvent.change(await screen.findByLabelText('角色名称'), { target: { value: '客户端' } });
    fireEvent.change(await screen.findByLabelText('角色编码'), { target: { value: 'client' } });

    const dataScope = await screen.findByLabelText('数据权限');
    fireEvent.mouseDown(dataScope);
    fireEvent.click(await screen.findByTitle('自定义部门'));

    const departmentSelect = await screen.findByLabelText('部门');
    fireEvent.mouseDown(departmentSelect);
    const departmentNode = await waitFor(() => {
      const node = Array.from(document.querySelectorAll('.department-tree-select-dropdown .ant-select-tree-treenode'))
        .find((item) => item.textContent?.includes('研发部'));
      expect(node).toBeTruthy();
      return node as HTMLElement;
    });
    fireEvent.click(departmentNode.querySelector('.ant-select-tree-node-content-wrapper')!);
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() =>
      expect(createResourceApi).toHaveBeenCalledWith('/system/roles', expect.objectContaining({
        code: 'client',
        dataScope: 4,
        departmentIds: [3],
      })),
    );
  });

  it('does not cascade parent and child department checks in the role drawer', async () => {
    listResourceApi.mockResolvedValue([]);
    listDepartmentsApi.mockResolvedValue([
      { id: 1, name: '总部', parentId: 0, enabled: true },
      { id: 2, name: '研发部', parentId: 1, enabled: true },
    ]);
    createResourceApi.mockResolvedValue({ id: 9 });

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));

    fireEvent.change(await screen.findByLabelText('角色名称'), { target: { value: '客户端' } });
    fireEvent.change(await screen.findByLabelText('角色编码'), { target: { value: 'client' } });

    const dataScope = await screen.findByLabelText('数据权限');
    fireEvent.mouseDown(dataScope);
    fireEvent.click(await screen.findByTitle('自定义部门'));

    const departmentSelect = await screen.findByLabelText('部门');
    fireEvent.mouseDown(departmentSelect);
    await waitFor(() =>
      expect(document.querySelectorAll('.department-tree-select-dropdown .ant-select-tree-treenode').length).toBeGreaterThanOrEqual(2),
    );
    const parentNode = Array.from(
      document.querySelectorAll('.department-tree-select-dropdown .ant-select-tree-treenode'),
    ).find((item) => item.textContent?.includes('总部')) as HTMLElement;
    fireEvent.click(parentNode.querySelector('.ant-select-tree-node-content-wrapper')!);
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() =>
      expect(createResourceApi).toHaveBeenCalledWith('/system/roles', expect.objectContaining({
        dataScope: 4,
        departmentIds: [1],
      })),
    );
  });

  it('prefills departments when editing a role with custom data scope', async () => {
    listResourceApi.mockResolvedValue([
      { id: 2, name: '客户端', code: 'client', dataScope: 4, userCount: 0, enabled: true, isSystem: false },
    ]);
    getRoleGrantsApi.mockResolvedValue({ dataScope: 4, departmentIds: [3], menuIds: [], permissionIds: [] });
    listDepartmentsApi.mockResolvedValue([{ id: 3, name: '研发部', parentId: 0, enabled: true }]);

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '修改' }));

    await waitFor(() => expect(getRoleGrantsApi).toHaveBeenCalledWith(2));
    expect(await screen.findByLabelText('部门')).toBeInTheDocument();
    await waitFor(() => expect(listDepartmentsApi).toHaveBeenCalled());
    await waitFor(() => expect(screen.getByText('研发部')).toBeInTheDocument());
  });

  it('shows and saves department selections after choosing custom data scope', async () => {
    listResourceApi.mockResolvedValue([{ id: 2, name: '运维', code: 'ops', dataScope: 1, userCount: 0, enabled: true, isSystem: false }]);
    listDepartmentsApi.mockResolvedValue([{ id: 3, name: '研发部', parentId: 0, enabled: true }]);

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '授权' }));

    const scopeSelect = await screen.findByLabelText('数据范围');
    fireEvent.mouseDown(scopeSelect);
    fireEvent.click(await screen.findByTitle('自定义部门'));

    const departmentSelect = await screen.findByLabelText('授权部门');
    fireEvent.mouseDown(departmentSelect);
    const departmentNode = await waitFor(() => {
      const node = Array.from(document.querySelectorAll('.ant-select-tree-treenode'))
        .find((item) => item.textContent?.includes('研发部'));
      expect(node).toBeTruthy();
      return node as HTMLElement;
    });
    fireEvent.click(departmentNode.querySelector('.ant-select-tree-node-content-wrapper')!);
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(saveRoleGrantsApi).toHaveBeenCalledWith(2, expect.objectContaining({
      dataScope: 4,
      departmentIds: [3],
    })));
  });

  it('shows the freshly loaded row when editing a different role after saving', async () => {
    listResourceApi.mockResolvedValue([
      { id: 2, name: '运维', code: 'ops', dataScope: 1, userCount: 0, enabled: true, isSystem: false },
      { id: 3, name: '审计', code: 'audit', dataScope: 0, userCount: 0, enabled: true, isSystem: false },
    ]);

    render(<StrictMode><RolePage /></StrictMode>);

    const editButtons = await screen.findAllByRole('button', { name: '修改' });
    expect(editButtons.length).toBe(2);
    fireEvent.click(editButtons[0]);
    await waitFor(() => expect(screen.getByLabelText('角色名称')).toHaveValue('运维'));

    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.queryByLabelText('角色名称')).not.toBeInTheDocument());

    fireEvent.click(screen.getAllByRole('button', { name: '修改' })[1]);
    await waitFor(() => expect(screen.getByLabelText('角色名称')).toHaveValue('审计'));
    expect(screen.getByLabelText('角色编码')).toHaveValue('audit');
  });

  it('toggles the role status through the dedicated endpoint', async () => {
    listResourceApi.mockResolvedValue([{ id: 2, name: '运维', code: 'ops', dataScope: 1, userCount: 0, enabled: true, isSystem: false }]);

    render(<StrictMode><RolePage /></StrictMode>);

    const statusSwitch = (await screen.findAllByRole('switch'))[0];
    expect(statusSwitch).toHaveAttribute('aria-checked', 'true');
    fireEvent.click(statusSwitch);

    await waitFor(() => expect(updateResourceStatusApi).toHaveBeenCalledWith('/system/roles', 2, false));
  });

  it('disables every action on the built-in super admin role only', async () => {
    listResourceApi.mockResolvedValue([
      { id: 1, name: '超级管理员', code: 'super_admin', dataScope: 0, userCount: 1, enabled: true, isSystem: true },
      { id: 2, name: '运维', code: 'ops', dataScope: 1, userCount: 0, enabled: true, isSystem: false },
    ]);

    render(<StrictMode><RolePage /></StrictMode>);

    const adminRow = rowOf(await screen.findByText('超级管理员'));
    expect(adminRow).not.toBeNull();
    for (const label of ['修改', '授权', '删除']) {
      expect(within(adminRow!).getByRole('button', { name: label })).toBeDisabled();
    }

    const normalRow = rowOf(await screen.findByText('运维'));
    expect(normalRow).not.toBeNull();
    for (const label of ['修改', '授权', '删除']) {
      expect(within(normalRow!).getByRole('button', { name: label })).toBeEnabled();
    }
  });

  it('filters roles locally on query click and resets with the reset button', async () => {
    useSystemConfigStore.setState({
      loaded: true,
      values: { 'system.dateTimeFormat': 'YYYY/MM/DD HH:mm' },
    });
    listResourceApi.mockResolvedValue([
      { id: 2, name: '运维', code: 'ops', dataScope: 1, userCount: 0, enabled: true, isSystem: false, createdAt: '2026-11-19T18:19:01.2+08:00' },
      { id: 3, name: '审计', code: 'audit', dataScope: 0, userCount: 0, enabled: true, isSystem: false, createdAt: '2026-11-20T09:05:00+08:00' },
    ]);

    render(<StrictMode><RolePage /></StrictMode>);
    await screen.findByText('运维');
    expect(screen.getByText('2026/11/19 18:19')).toBeInTheDocument();
    const callsAfterLoad = listResourceApi.mock.calls.length;

    const queryButton = screen.getByRole('button', { name: '查询' });
    const resetButton = screen.getByRole('button', { name: '重置' });
    const searchInput = screen.getByPlaceholderText('名称或编码');
    fireEvent.change(searchInput, { target: { value: 'audit' } });
    // Staged local search: typing alone does not filter.
    expect(screen.getByText('运维')).toBeInTheDocument();

    fireEvent.click(queryButton);

    expect(screen.queryByText('运维')).toBeNull();
    expect(screen.getByText('审计')).toBeInTheDocument();
    expect(listResourceApi.mock.calls.length).toBe(callsAfterLoad);

    fireEvent.click(resetButton);

    expect(searchInput).toHaveValue('');
    expect(screen.getByText('运维')).toBeInTheDocument();
    expect(screen.getByText('审计')).toBeInTheDocument();
  });

  it('renders permission buttons inside the menu tree and saves only menu ids', async () => {
    listResourceApi.mockResolvedValue([{ id: 2, name: '运维', code: 'ops', dataScope: 1, userCount: 0, enabled: true, isSystem: false }]);
    // Only the button is granted; saving must add its ancestors on the way up.
    getRoleGrantsApi.mockResolvedValue({ dataScope: 1, departmentIds: [], menuIds: [12], permissionIds: [] });
    listMenusApi.mockResolvedValue([
      { id: 10, parentId: 0, name: '组织权限', icon: 'lucide:shield-check' },
      { id: 11, parentId: 10, name: '用户管理', icon: 'lucide:users', type: 'page', code: 'system_user' },
      { id: 12, parentId: 11, name: '查询用户', type: 'button', code: 'system:user:query', method: 'GET', path: '/api/system/users' },
    ]);

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '授权' }));

    await screen.findByText('菜单与按钮');
    expect(screen.getByText('组织权限').closest('.role-grant-tree-title')?.querySelector('svg')).not.toBeNull();
    expect(await screen.findByText('查询用户')).toBeInTheDocument();
    // A button is visually distinct and shows its permission code.
    expect(screen.getByText('按钮')).toBeInTheDocument();
    expect(screen.getByText('system:user:query')).toBeInTheDocument();
    expect(screen.queryByText('接口权限')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(saveRoleGrantsApi).toHaveBeenCalled());
    const payload = saveRoleGrantsApi.mock.calls.at(-1)?.[1] as Record<string, unknown>;
    expect(payload).not.toHaveProperty('permissionIds');
    expect(payload.menuIds).toEqual(expect.arrayContaining([10, 11, 12]));
  });

  it('expands selected parent menus to child menu ids before saving grants', async () => {
    listResourceApi.mockResolvedValue([{ id: 2, name: '运维', code: 'ops', dataScope: 1, userCount: 0, enabled: true, isSystem: false }]);
    getRoleGrantsApi.mockResolvedValue({ dataScope: 1, departmentIds: [], menuIds: [10], permissionIds: [] });
    listMenusApi.mockResolvedValue([
      { id: 10, parentId: 0, name: '组织权限', icon: 'lucide:shield-check' },
      { id: 11, parentId: 10, name: '用户管理', icon: 'lucide:users' },
      { id: 12, parentId: 10, name: '部门管理', icon: 'lucide:network' },
    ]);

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '授权' }));
    await screen.findByText('组织权限');

    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(saveRoleGrantsApi).toHaveBeenCalledWith(2, expect.objectContaining({ menuIds: expect.arrayContaining([10, 11, 12]) })));
  });

  it('includes parent menu ids when only child menus are selected', async () => {
    listResourceApi.mockResolvedValue([{ id: 2, name: '运维', code: 'ops', dataScope: 1, userCount: 0, enabled: true, isSystem: false }]);
    getRoleGrantsApi.mockResolvedValue({ dataScope: 1, departmentIds: [], menuIds: [11], permissionIds: [] });
    listMenusApi.mockResolvedValue([
      { id: 10, parentId: 0, name: '组织权限', icon: 'lucide:shield-check' },
      { id: 11, parentId: 10, name: '用户管理', icon: 'lucide:users' },
      { id: 12, parentId: 10, name: '部门管理', icon: 'lucide:network' },
    ]);

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '授权' }));
    await screen.findByText('用户管理');

    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(saveRoleGrantsApi).toHaveBeenCalledWith(2, expect.objectContaining({ menuIds: expect.arrayContaining([10, 11]) })));
  });
});
