import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  createResourceApi: vi.fn(),
  deleteResourceApi: vi.fn(),
  getResourceApi: vi.fn(),
  getRoleGrantsApi: vi.fn(),
  listDepartmentOptionsApi: vi.fn(),
  listDictionaryValuesApi: vi.fn(),
  listMenusApi: vi.fn(),
  listAssignableMenusApi: vi.fn(),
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
  listDepartmentOptionsApi,
  listMenusApi,
  listAssignableMenusApi,
  listResourceApi,
  saveRoleGrantsApi,
  updateResourceApi,
  updateResourceStatusApi,
} = apiMocks;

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
  listDepartmentOptionsApi: apiMocks.listDepartmentOptionsApi,
  listDictionaryValuesApi: apiMocks.listDictionaryValuesApi,
  listMenusApi: apiMocks.listMenusApi,
  listAssignableMenusApi: apiMocks.listAssignableMenusApi,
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
import { RolePage } from './roles';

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
    listDepartmentOptionsApi.mockReset();
    listMenusApi.mockReset();
    listAssignableMenusApi.mockReset();
    listAssignableMenusApi.mockImplementation(() => listMenusApi());
    listResourceApi.mockReset();
    saveRoleGrantsApi.mockReset();
    updateResourceApi.mockReset();
    updateResourceStatusApi.mockReset();
    getRoleGrantsApi.mockResolvedValue({ dataScope: 1, departmentIds: [], menuIds: [], permissionIds: [] });
    listDepartmentOptionsApi.mockResolvedValue([]);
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
    listDepartmentOptionsApi.mockResolvedValue([{ id: 3, name: '研发部', parentId: 0, enabled: true }]);

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));

    fireEvent.change(await screen.findByLabelText('角色名称'), { target: { value: '客户端' } });
    fireEvent.change(await screen.findByLabelText('角色编码'), { target: { value: 'client' } });

    const dataScope = await screen.findByLabelText('数据权限');
    fireEvent.mouseDown(dataScope);
    fireEvent.click(await screen.findByTitle('自定义部门'));

    expect(await screen.findByLabelText('部门')).toBeInTheDocument();
    await waitFor(() => expect(listDepartmentOptionsApi).toHaveBeenCalled());
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(screen.getByText('请选择部门')).toBeInTheDocument());
    expect(createResourceApi).not.toHaveBeenCalled();
  });

  it('saves custom departments from the role drawer on create', async () => {
    listResourceApi.mockResolvedValue([]);
    listDepartmentOptionsApi.mockResolvedValue([{ id: 3, name: '研发部', parentId: 0, enabled: true }]);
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
    listDepartmentOptionsApi.mockResolvedValue([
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
    listDepartmentOptionsApi.mockResolvedValue([{ id: 3, name: '研发部', parentId: 0, enabled: true }]);

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '修改' }));

    await waitFor(() => expect(getRoleGrantsApi).toHaveBeenCalledWith(2));
    expect(await screen.findByLabelText('部门')).toBeInTheDocument();
    await waitFor(() => expect(listDepartmentOptionsApi).toHaveBeenCalled());
    await waitFor(() => expect(screen.getByText('研发部')).toBeInTheDocument());
  });

  it('shows and saves department selections after choosing custom data scope', async () => {
    listResourceApi.mockResolvedValue([{ id: 2, name: '运维', code: 'ops', dataScope: 1, userCount: 0, enabled: true, isSystem: false }]);
    listDepartmentOptionsApi.mockResolvedValue([{ id: 3, name: '研发部', parentId: 0, enabled: true }]);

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

    // Disabling asks for confirmation and names the permission blast radius.
    fireEvent.click(statusSwitch);
    const confirmDialog = await screen.findByRole('dialog');
    expect(screen.getByText(/立即失去该角色授予的权限/)).toBeInTheDocument();

    // antd 会在两个汉字的按钮文案里插一个空格（"确 定"），所以用正则匹配。
    fireEvent.click(await within(confirmDialog).findByRole('button', { name: /确\s*定/ }));
    await waitFor(() => expect(updateResourceStatusApi).toHaveBeenCalledWith('/system/roles', 2, false));
    // 等 Modal.confirm 自行卸载完成再结束用例：cleanup 与 antd 的异步卸载
    // 竞争同一棵 DOM 树会抛 NotFoundError。
    await waitFor(() => expect(document.querySelector('.ant-modal-root')).toBeNull());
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

  it('omits buttons outside the caller permission range from the grant tree', async () => {
    listResourceApi.mockResolvedValue([{ id: 2, name: '运维', code: 'ops', dataScope: 1, userCount: 0, enabled: true, isSystem: false }]);
    getRoleGrantsApi.mockResolvedValue({ dataScope: 1, departmentIds: [], menuIds: [], permissionIds: [] });
    const menus = [
      { id: 10, parentId: 0, name: '组织权限', icon: 'lucide:shield-check' },
      { id: 11, parentId: 10, name: '用户管理', type: 'page', code: 'system_user' },
      { id: 12, parentId: 11, name: '查询用户', type: 'button', code: 'system:user:query' },
      { id: 13, parentId: 11, name: '删除用户', type: 'button', code: 'system:user:delete' },
    ];
    listMenusApi.mockResolvedValue(menus);
    // The caller holds system:user:query but not system:user:delete.
    listAssignableMenusApi.mockResolvedValue(menus.filter((menu) => menu.id !== 13));

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '授权' }));
    await screen.findByText('查询用户');

    expect(screen.queryByText('删除用户')).toBeNull();
    fireEvent.click(screen.getByRole('checkbox', { name: '全选' }));
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(saveRoleGrantsApi).toHaveBeenCalled());
    const payload = saveRoleGrantsApi.mock.calls.at(-1)?.[1] as Record<string, unknown>;
    expect(payload.menuIds).toEqual(expect.arrayContaining([12]));
    expect(payload.menuIds).not.toContain(13);
  });

  it('keeps an existing out-of-range grant visible and checked', async () => {
    listResourceApi.mockResolvedValue([{ id: 2, name: '运维', code: 'ops', dataScope: 1, userCount: 0, enabled: true, isSystem: false }]);
    getRoleGrantsApi.mockResolvedValue({ dataScope: 1, departmentIds: [], menuIds: [13], permissionIds: [] });
    const menus = [
      { id: 10, parentId: 0, name: '组织权限', icon: 'lucide:shield-check' },
      { id: 11, parentId: 10, name: '用户管理', type: 'page', code: 'system_user' },
      { id: 12, parentId: 11, name: '查询用户', type: 'button', code: 'system:user:query' },
      { id: 13, parentId: 11, name: '删除用户', type: 'button', code: 'system:user:delete' },
    ];
    listMenusApi.mockResolvedValue(menus);
    listAssignableMenusApi.mockResolvedValue(menus.filter((menu) => menu.id !== 13));

    render(<StrictMode><RolePage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '授权' }));
    await screen.findByText('删除用户');

    expect(screen.getByText('超出权限范围')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(saveRoleGrantsApi).toHaveBeenCalled());
    const payload = saveRoleGrantsApi.mock.calls.at(-1)?.[1] as Record<string, unknown>;
    expect(payload.menuIds).toContain(13);
  });
});
