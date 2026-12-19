import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
const apiMocks = vi.hoisted(() => ({
  listResourceApi: vi.fn(),
  listDepartmentsApi: vi.fn(),
  listMenusApi: vi.fn(),
  listUsersApi: vi.fn(),
}));

// Keep the same partial mock as users.test so multi-file runs do not inherit a stale `antd` module shape.
vi.mock('antd', async (importOriginal) => {
  const actual = await importOriginal<typeof import('antd')>();
  return {
    ...actual,
    message: { ...actual.message, error: vi.fn(), success: vi.fn(), info: vi.fn(), warning: vi.fn() },
  };
});

const resourceEnabledApi = vi.hoisted(() => vi.fn());

vi.mock('@/api/system', () => ({
  createResourceApi: vi.fn(),
  deleteResourceApi: vi.fn(),
  listResourceApi: apiMocks.listResourceApi,
  updateResourceApi: vi.fn(),
  updateResourceStatusApi: resourceEnabledApi,
  updateResourceEnabledApi: resourceEnabledApi,
  updateResourceVisibleApi: vi.fn(),
  listDepartmentsApi: apiMocks.listDepartmentsApi,
  listMenusApi: apiMocks.listMenusApi,
  listAssignableMenusApi: apiMocks.listMenusApi,
  listUsersApi: apiMocks.listUsersApi,
}));
// Do not importOriginal menu-utils — it pulls the full Lucide catalog and can
// hang vitest workers for minutes. MenuPage only needs iconNode + the picker list.
vi.mock('@/router/menu-utils', () => {
  const StubIcon = (props: { size?: number }) => (
    <svg aria-hidden data-testid="stub-icon" height={props.size ?? 18} width={props.size ?? 18} />
  );
  return {
    getLucideIconList: () => ([
      { Component: StubIcon, search: 'shield-check ShieldCheck', value: 'lucide:shield-check' },
      { Component: StubIcon, search: 'users Users', value: 'lucide:users' },
      { Component: StubIcon, search: 'layout-dashboard LayoutDashboard', value: 'lucide:layout-dashboard' },
    ]),
    iconNode: () => <StubIcon size={17} />,
  };
});
vi.mock('@/stores/access', () => ({ hasAccessByCodes: () => true }));

const preferencesState = {
  preferences: {
    custom: { defaultTableSize: 20, enableFormFullscreen: false },
  },
};
vi.mock('@/stores/preferences', () => ({
  usePreferencesStore: Object.assign(
    (selector?: (state: typeof preferencesState) => unknown) => (selector ? selector(preferencesState) : preferencesState),
    { getState: () => preferencesState },
  ),
}));

// ResizeObserver is stubbed globally in src/test/setup.ts (must fire observe
// callbacks so antd Popover/Tooltip overlays actually mount under jsdom).
vi.mock('@/components/Page', () => ({ Page: ({ children }: { children: React.ReactNode }) => <>{children}</> }));

import { MenuPage } from './menus';

async function flushPendingUi() {
  await new Promise((resolve) => setTimeout(resolve, 50));
}

afterEach(async () => {
  cleanup();
  await flushPendingUi();
});

const menus = [
  { id: 1, parentId: 0, type: 'directory', name: '组织权限', code: 'organization', icon: 'lucide:shield-check', routePath: '/organization', sort: 1, enabled: true, visible: true },
  { id: 2, parentId: 1, type: 'page', name: '用户管理', code: 'system_user', icon: 'lucide:users', routePath: '/organization/users', sort: 1, enabled: true, visible: true },
  // managed: true = the route table owns it (declared permission code).
  { id: 3, parentId: 2, type: 'button', name: '新增用户', code: 'system:user:create', icon: '', routePath: '', method: 'POST', path: '/api/system/users', sort: 1, enabled: true, visible: true, managed: true },
  { id: 4, parentId: 0, type: 'page', name: '工作台', code: 'dashboard', icon: 'lucide:layout-dashboard', routePath: '/analytics', component: '/dashboard/analytics/index', sort: 0, enabled: true, visible: true },
  // managed: false = created by an administrator, fully editable.
  { id: 5, parentId: 2, type: 'button', name: '导出用户', code: 'system:user:export', icon: '', routePath: '', method: 'GET', path: '/api/system/users/export', sort: 2, enabled: true, visible: true, managed: false },
  // An off-site target (status 0, so the status filter has something to keep).
  { id: 6, parentId: 0, type: 'page', name: '外部文档', code: 'docs', icon: 'lucide:book', routePath: 'https://example.com/docs', sort: 9, enabled: false, visible: false },
];

function mockMenus() {
  apiMocks.listResourceApi.mockResolvedValue(menus);
  apiMocks.listMenusApi.mockResolvedValue(menus);
  apiMocks.listDepartmentsApi.mockResolvedValue([]);
  apiMocks.listUsersApi.mockResolvedValue({ items: [], total: 0 });
}

const rowOf = (element: HTMLElement) => element.closest('.ant-table-row');

async function expand(container: HTMLElement, name: string) {
  const row = rowOf(await screen.findByText(name));
  const button = Array.from(container.querySelectorAll('.ant-table-row-expand-icon:not(.ant-table-row-expand-icon-spaced)')).find((b) => row?.contains(b));
  if (button) fireEvent.click(button);
}

async function openTreeOptions(id: string): Promise<string[]> {
  fireEvent.mouseDown(document.getElementById(id)!);
  await waitFor(() => expect(document.querySelector('.department-tree-select-dropdown .department-tree-title')).not.toBeNull());
  return Array.from(document.querySelectorAll('.department-tree-select-dropdown .department-tree-title')).map((node) => node.textContent ?? '');
}

function readSegmented(): string[] {
  return Array.from(document.querySelectorAll('.ant-segmented-item-label')).map((node) => node.textContent ?? '');
}

async function fillRoutePath(value: string) {
  await waitFor(() => expect(document.getElementById('routePath')).toBeInTheDocument());
  fireEvent.change(document.getElementById('routePath')!, { target: { value } });
}

async function chooseStatus(label: string) {
  const select = document.querySelector('.ant-select');
  expect(select).not.toBeNull();
  fireEvent.mouseDown(select!.querySelector('.ant-select-selector') ?? select!);
  const option = await waitFor(() => {
    const node = document.querySelector(`.ant-select-item-option[title="${label}"]`);
    expect(node).not.toBeNull();
    return node as HTMLElement;
  });
  fireEvent.click(option);
}

function chooseMenuType(label: string) {
  const dialog = screen.getByRole('dialog');
  const input = Array.from(
    dialog.querySelectorAll<HTMLInputElement>('.ant-segmented-item-input'),
  ).find((item) => item.closest('.ant-segmented-item')?.textContent === label);
  expect(input).not.toBeUndefined();
  fireEvent.click(input!);
}

describe('MenuPage', () => {
  it('renders the icon before the menu name in the name column', async () => {
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);

    const nameCell = rowOf(await screen.findByText('组织权限'))?.querySelector('.menu-name-cell');
    expect(nameCell?.closest('td')).toHaveClass('ant-table-cell-ellipsis');
    expect(nameCell?.querySelector('svg')).not.toBeNull();
    expect(nameCell?.textContent).toContain('组织权限');
    const tip = nameCell?.querySelector('.table-panel-ellipsis-tip');
    expect(tip?.previousElementSibling?.tagName.toLowerCase()).toBe('svg');
  });

  it('localizes preset menu and button names in English, keeping custom names', async () => {
    await i18n.changeLanguage('en-US');
    mockMenus();
    const { container } = render(<StrictMode><MenuPage /></StrictMode>);

    expect(await screen.findByText('Workbench')).toBeInTheDocument();
    expect(screen.queryByText('工作台')).toBeNull();
    // Codes absent from the locale pack keep their stored Chinese name.
    expect(screen.getByText('外部文档')).toBeInTheDocument();

    await expand(container, '组织权限');
    expect(await screen.findByText('User Management')).toBeInTheDocument();
    await expand(container, 'User Management');
    expect(await screen.findByText('Create User')).toBeInTheDocument();
    await i18n.changeLanguage('zh-CN');
  });

  it('left-aligns the menu name column', async () => {
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);

    const nameCell = rowOf(await screen.findByText('组织权限'))?.querySelector('.menu-name-cell');
    expect(nameCell?.closest('td')).toHaveStyle({ textAlign: 'left' });
  });

  it('enables 新增下级 on directories and pages but not on buttons', async () => {
    mockMenus();
    const { container } = render(<StrictMode><MenuPage /></StrictMode>);

    const directoryRow = rowOf(await screen.findByText('组织权限'));
    expect(within(directoryRow!).getByRole('button', { name: '新增下级' })).toBeEnabled();

    await expand(container, '组织权限');
    const pageRow = rowOf(await screen.findByText('用户管理'));
    // A page's children are permission buttons, so it can add sub-nodes.
    expect(within(pageRow!).getByRole('button', { name: '新增下级' })).toBeEnabled();

    await expand(container, '用户管理');
    const buttonRow = rowOf(await screen.findByText('新增用户'));
    expect(within(buttonRow!).getByRole('button', { name: '新增下级' })).toBeDisabled();
  });

  it('offers only 按钮 when adding under a page', async () => {
    mockMenus();
    const { container } = render(<StrictMode><MenuPage /></StrictMode>);

    await expand(container, '组织权限');
    const pageRow = rowOf(await screen.findByText('用户管理'));
    fireEvent.click(within(pageRow!).getByRole('button', { name: '新增下级' }));

    await waitFor(() => expect(screen.getByText('新增菜单')).toBeInTheDocument());
    await waitFor(() => expect(readSegmented().length).toBeGreaterThan(0));
    expect(readSegmented()).toEqual(['按钮']);
  });

  it('limits type options to directory/page when adding under a directory', async () => {
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);

    const directoryRow = rowOf(await screen.findByText('组织权限'));
    fireEvent.click(within(directoryRow!).getByRole('button', { name: '新增下级' }));

    await waitFor(() => expect(screen.getByText('新增菜单')).toBeInTheDocument());
    await waitFor(() => expect(readSegmented().length).toBeGreaterThan(0));
    const options = readSegmented();
    expect(options).toEqual(expect.arrayContaining(['目录', '页面']));
    expect(options).not.toContain('按钮');
  });

  it('keeps only the current type when editing a node that has children', async () => {
    mockMenus();
    const { container } = render(<StrictMode><MenuPage /></StrictMode>);

    await expand(container, '组织权限');
    const pageRow = rowOf(await screen.findByText('用户管理'));
    fireEvent.click(within(pageRow!).getByRole('button', { name: '修改' }));

    await waitFor(() => expect(screen.getByText('修改菜单')).toBeInTheDocument());
    await waitFor(() => expect(readSegmented().length).toBeGreaterThan(0));
    expect(readSegmented()).toEqual(['页面']);
  });

  it('offers only directory/page types without button when editing a page without children', async () => {
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);

    const pageRow = rowOf(await screen.findByText('工作台'));
    fireEvent.click(within(pageRow!).getByRole('button', { name: '修改' }));

    await waitFor(() => expect(screen.getByText('修改菜单')).toBeInTheDocument());
    await waitFor(() => expect(readSegmented().length).toBeGreaterThan(0));
    expect(readSegmented()).toEqual(['目录', '页面']);
  });

  it('offers directories and pages as parent options, excluding self and descendants', async () => {
    mockMenus();
    const { container } = render(<StrictMode><MenuPage /></StrictMode>);

    await expand(container, '组织权限');
    const pageRow = rowOf(await screen.findByText('用户管理'));
    fireEvent.click(within(pageRow!).getByRole('button', { name: '修改' }));

    await waitFor(() => expect(screen.getByText('修改菜单')).toBeInTheDocument());
    // 上级菜单选中框只显示文字、不显示图标（图标仅在下拉中）。
    await waitFor(() => {
      const box = document.getElementById('parentId')?.closest('.ant-select-content');
      expect(box?.textContent).toContain('组织权限');
      expect(box?.querySelector('.department-tree-title')).toBeNull();
    });
    const options = await openTreeOptions('parentId');
    // 按钮不能挂子级，所以不出现在选项里；页面可以，因为按钮要挂在页面下。
    expect(options).toContain('组织权限');
    expect(options).toContain('工作台');
    expect(options).not.toContain('用户管理');
    expect(options).not.toContain('新增用户');
  });

  it('shows the icon picker control on the create form', async () => {
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await waitFor(() => expect(screen.getByText('新增菜单')).toBeInTheDocument());

    // Open/select interaction is covered by IconPicker.overlay.test.tsx — under
    // MenuPage+FormDrawer, jsdom remounts drop ephemeral open state and flake.
    const iconPicker = document.getElementById('icon')?.closest('.icon-picker');
    expect(iconPicker?.querySelector('.icon-picker-placeholder')).toBeNull();
    expect(iconPicker?.querySelector('.icon-picker-grid-button')).toBeNull();
    expect(iconPicker?.querySelector('.icon-picker-icon')).toBeNull();
    expect(iconPicker?.querySelector('svg')).toBeNull();
    expect(iconPicker?.textContent?.trim()).toBe('');
    expect(screen.getByRole('button', { name: '选择图标' })).toBeEnabled();
  });

  it('submits the type the segmented control already shows', async () => {
    const createResourceApi = (await import('@/api/system')).createResourceApi as ReturnType<typeof vi.fn>;
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await waitFor(() => expect(screen.getByText('新增菜单')).toBeInTheDocument());

    // The segmented highlights 目录 from the first render, so that is what the
    // operator believes is selected and saving must not report it as unset.
    await waitFor(() => expect(document.querySelector('.ant-segmented-item-selected')?.textContent).toBe('目录'));
    fireEvent.change(await screen.findByLabelText('菜单名称', { selector: 'input' }), { target: { value: 'New Menu' } });
    await fillRoutePath('/new/menu');
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(createResourceApi).toHaveBeenCalled());
    expect(createResourceApi.mock.calls[0]?.[1]).toMatchObject({
      type: 'directory',
      name: 'New Menu',
      routePath: '/new/menu',
      code: 'new_menu',
    });
    expect(document.querySelector('.ant-form-item-explain-error')?.textContent).toBeUndefined();
  }, 120000);

  it('follows the offered types when the parent narrows them', async () => {
    const createResourceApi = (await import('@/api/system')).createResourceApi as ReturnType<typeof vi.fn>;
    mockMenus();
    createResourceApi.mockClear();
    render(<StrictMode><MenuPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await waitFor(() => expect(screen.getByText('新增菜单')).toBeInTheDocument());
    await waitFor(() => expect(document.querySelector('.ant-segmented-item-selected')?.textContent).toBe('目录'));

    // Picking a page as the parent leaves 按钮 as the only legal type, so the
    // adopted 目录 must not linger behind an unselected control.
    fireEvent.mouseDown(document.getElementById('parentId')!);
    await waitFor(() => expect(document.querySelector('.department-tree-select-dropdown .department-tree-title')).not.toBeNull());
    // The parent tree starts collapsed, so open the 组织权限 branch first.
    const treeTitle = (label: string) =>
      Array.from(document.querySelectorAll('.department-tree-select-dropdown .department-tree-title'))
        .find((node) => node.textContent?.includes(label));
    const rootSwitcher = treeTitle('组织权限')?.closest('.ant-select-tree-treenode')?.querySelector('.ant-select-tree-switcher');
    expect(rootSwitcher).toBeDefined();
    fireEvent.click(rootSwitcher!);
    await waitFor(() => expect(treeTitle('用户管理')).not.toBeUndefined());
    fireEvent.click(treeTitle('用户管理')!);
    fireEvent.mouseDown(document.body);

    await waitFor(() => expect(readSegmented()).toEqual(['按钮']), { timeout: 15000 });
    await waitFor(() => expect(document.querySelector('.ant-segmented-item-selected')?.textContent).toBe('按钮'), { timeout: 15000 });

    fireEvent.change(await screen.findByLabelText('菜单名称', { selector: 'input' }), { target: { value: '导出日志' } });
    fireEvent.change(await screen.findByLabelText('权限码', { selector: 'input' }), { target: { value: 'system:user:export-log' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(createResourceApi).toHaveBeenCalled(), { timeout: 15000 });
    expect(createResourceApi.mock.calls[0]?.[1]).toMatchObject({ parentId: 2, type: 'button', name: '导出日志' });
  }, 120000);

  it('offers fixed HTTP methods and validates the path only when filled', async () => {
    const createResourceApi = (await import('@/api/system')).createResourceApi as ReturnType<typeof vi.fn>;
    createResourceApi.mockClear();
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await waitFor(() => expect(document.querySelector('.ant-segmented-item-selected')?.textContent).toBe('目录'));

    fireEvent.mouseDown(document.getElementById('parentId')!);
    await waitFor(() => expect(document.querySelector('.department-tree-select-dropdown .department-tree-title')).not.toBeNull());
    const treeTitle = (label: string) =>
      Array.from(document.querySelectorAll('.department-tree-select-dropdown .department-tree-title'))
        .find((node) => node.textContent?.includes(label));
    fireEvent.click(treeTitle('组织权限')?.closest('.ant-select-tree-treenode')?.querySelector('.ant-select-tree-switcher')!);
    await waitFor(() => expect(treeTitle('用户管理')).not.toBeUndefined());
    fireEvent.click(treeTitle('用户管理')!);
    fireEvent.mouseDown(document.body);
    await waitFor(() => expect(document.querySelector('.ant-segmented-item-selected')?.textContent).toBe('按钮'), { timeout: 15000 });

    fireEvent.change(await screen.findByLabelText('菜单名称', { selector: 'input' }), { target: { value: '校验按钮' } });
    fireEvent.change(await screen.findByLabelText('权限码', { selector: 'input' }), { target: { value: 'system:user:validate' } });
    const method = await screen.findByLabelText('请求方法');
    const methodSelect = method.closest('.ant-select') as HTMLElement;
    fireEvent.mouseDown(methodSelect.querySelector('.ant-select-selector') ?? methodSelect);
    await waitFor(() =>
      expect(
        Array.from(document.querySelectorAll('.ant-select-item-option')).map((node) => node.textContent?.trim()),
      ).toEqual(['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS']),
    );
    fireEvent.mouseDown(document.body);

    const path = await screen.findByLabelText('接口路径');
    fireEvent.change(path, { target: { value: 'api/system/users?all=1' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    expect(await screen.findByText('接口路径需以 / 开头且不含查询参数')).toBeInTheDocument();
    expect(createResourceApi).not.toHaveBeenCalled();

    fireEvent.change(path, { target: { value: '' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() => expect(createResourceApi).toHaveBeenCalled(), { timeout: 15000 });
    expect(createResourceApi.mock.calls[0]?.[1]).toMatchObject({ path: '' });
  }, 120000);
});


describe('MenuPage permission buttons', () => {
  it('locks endpoint fields on a route-synced button', async () => {
    mockMenus();
    const { container } = render(<StrictMode><MenuPage /></StrictMode>);
    await expand(container, '组织权限');
    await expand(container, '用户管理');

    const row = rowOf(await screen.findByText('新增用户'));
    expect(row).not.toBeNull();
    fireEvent.click(within(row!).getByRole('button', { name: '修改' }));

    await waitFor(() => expect(screen.getByLabelText('接口路径')).toHaveValue('/api/system/users'));
    // method/path belong to the route table: visible, never editable.
    const methodControl = screen.getByLabelText('请求方法');
    // antd v6 renders the selected label as text in .ant-select-content while
    // the accessible combobox input itself stays empty.
    expect(methodControl.parentElement).toHaveTextContent('POST');
    expect(screen.getByLabelText('请求方法')).toBeDisabled();
    expect(screen.getByLabelText('接口路径')).toBeDisabled();
    expect(screen.getByLabelText('权限码')).toBeDisabled();
    // Route-shaped fields make no sense for a button.
    expect(screen.queryByLabelText('路由路径')).toBeNull();
    expect(screen.queryByLabelText('组件路径')).toBeNull();
  });

  it('keeps a hand-made button fully editable', async () => {
    mockMenus();
    const { container } = render(<StrictMode><MenuPage /></StrictMode>);
    await expand(container, '组织权限');
    await expand(container, '用户管理');

    const row = rowOf(await screen.findByText('导出用户'));
    expect(row).not.toBeNull();
    fireEvent.click(within(row!).getByRole('button', { name: '修改' }));

    await waitFor(() => expect(screen.getByLabelText('接口路径')).toHaveValue('/api/system/users/export'));
    expect(screen.getByLabelText('请求方法')).toBeEnabled();
    expect(screen.getByLabelText('接口路径')).toBeEnabled();
    expect(screen.getByLabelText('权限码')).toBeEnabled();
    expect(screen.getByLabelText('权限码')).toHaveValue('system:user:export');
    expect(within(screen.getByRole('dialog')).queryByLabelText('状态')).not.toBeInTheDocument();
  });

  it('labels a button row with its source in the type column', async () => {
    mockMenus();
    const { container } = render(<StrictMode><MenuPage /></StrictMode>);
    await expand(container, '组织权限');
    await expand(container, '用户管理');

    const syncedRow = rowOf(await screen.findByText('新增用户'));
    expect(within(syncedRow!).getByText('按钮')).toBeInTheDocument();
    expect(within(syncedRow!).getByText('路由同步')).toBeInTheDocument();

    const manualRow = rowOf(await screen.findByText('导出用户'));
    expect(within(manualRow!).getByText('手工')).toBeInTheDocument();
  });
});

describe('MenuPage status and component field', () => {
  it('lets the list switch toggle a route-synced button', async () => {
    const { updateResourceApi, updateResourceStatusApi } = await import('@/api/system');
    const statusMock = updateResourceStatusApi as ReturnType<typeof vi.fn>;
    const updateMock = updateResourceApi as ReturnType<typeof vi.fn>;
    statusMock.mockClear();
    updateMock.mockClear();
    mockMenus();
    const { container } = render(<StrictMode><MenuPage /></StrictMode>);
    await expand(container, '组织权限');
    await expand(container, '用户管理');

    const row = rowOf(await screen.findByText('新增用户'));
    const toggle = row!.querySelector<HTMLElement>('.ant-switch');
    expect(toggle).not.toBeNull();
    // status is a display flag now, so even a route-synced button may be toggled.
    expect(toggle).toBeEnabled();

    fireEvent.click(toggle!);

    await waitFor(() =>
      expect(statusMock).toHaveBeenCalledWith('/system/menus', 3, false),
    );
    expect(updateMock).not.toHaveBeenCalled();
  }, 120000);

  it('hides the component path on a directory', async () => {
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);

    const row = rowOf(await screen.findByText('组织权限'));
    fireEvent.click(within(row!).getByRole('button', { name: '修改' }));

    // 菜单名称 is a unique signal that the edit drawer is populated.
    await waitFor(() => expect(screen.getByLabelText('菜单名称')).toHaveValue('组织权限'));
    expect(screen.queryByLabelText('组件路径')).toBeNull();
  }, 120000);

  it('shows the component path on a page', async () => {
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);

    const row = rowOf(await screen.findByText('工作台'));
    fireEvent.click(within(row!).getByRole('button', { name: '修改' }));

    await waitFor(() =>
      expect(screen.getByLabelText('组件路径')).toHaveValue('/dashboard/analytics/index'),
    );
  }, 120000);

  it('drops the component path when a page becomes a directory', async () => {
    const { updateResourceApi } = await import('@/api/system');
    const updateMock = updateResourceApi as ReturnType<typeof vi.fn>;
    updateMock.mockClear();
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);

    const row = rowOf(await screen.findByText('工作台'));
    fireEvent.click(within(row!).getByRole('button', { name: '修改' }));
    await waitFor(() =>
      expect(screen.getByLabelText('组件路径')).toHaveValue('/dashboard/analytics/index'),
    );

    const dialog = screen.getByRole('dialog');
    const directoryOption = Array.from(
      dialog.querySelectorAll<HTMLInputElement>('.ant-segmented-item-input'),
    ).find((input) => input.closest('.ant-segmented-item')?.textContent === '目录');
    expect(directoryOption).not.toBeUndefined();
    fireEvent.click(directoryOption!);

    await waitFor(() => expect(within(dialog).queryByLabelText('组件路径')).toBeNull());

    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(updateMock).toHaveBeenCalled());
    const payload = updateMock.mock.calls[0]?.[2] as Record<string, unknown>;
    expect(payload).toMatchObject({ type: 'directory' });
    // A hidden field is unmounted, so antd never puts it in the payload.
    expect(payload).not.toHaveProperty('component');
  }, 120000);

  it('keeps status out of the menu drawer for a route-synced button', async () => {
    mockMenus();
    const { container } = render(<StrictMode><MenuPage /></StrictMode>);
    await expand(container, '组织权限');
    await expand(container, '用户管理');

    const row = rowOf(await screen.findByText('新增用户'));
    fireEvent.click(within(row!).getByRole('button', { name: '修改' }));

    await waitFor(() => expect(screen.getByLabelText('接口路径')).toHaveValue('/api/system/users'));
    expect(within(screen.getByRole('dialog')).queryByLabelText('状态')).not.toBeInTheDocument();
  }, 120000);

  it('defaults a new menu to sidebar-visible on create', async () => {
    const { createResourceApi } = await import('@/api/system');
    const createMock = createResourceApi as ReturnType<typeof vi.fn>;
    createMock.mockClear();
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(screen.getByText('新增菜单')).toBeInTheDocument());
    await waitFor(() => expect(document.querySelector('.ant-segmented-item-selected')?.textContent).toBe('目录'));
    const visibleSwitch = within(dialog).getByRole('switch', { name: '侧边栏可见' });
    expect(visibleSwitch).toBeChecked();
    expect(within(dialog).getByText('显示在侧边栏')).toBeInTheDocument();
    fireEvent.change(within(dialog).getByLabelText('菜单名称', { selector: 'input' }), { target: { value: '新目录' } });
    await fillRoutePath('/new-directory');
    expect(within(dialog).queryByLabelText('权限码')).toBeNull();
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() =>
      expect(createMock).toHaveBeenCalledWith(
        '/system/menus',
        expect.objectContaining({ visible: true, routePath: '/new-directory', code: 'new_directory' }),
      ),
    );
  }, 120000);

  it('shows the sidebar visibility switch as a setting row in the edit drawer', async () => {
    const { updateResourceApi } = await import('@/api/system');
    const updateMock = updateResourceApi as ReturnType<typeof vi.fn>;
    updateMock.mockClear();
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);
    const row = rowOf(await screen.findByText('工作台'));
    expect(row).not.toBeNull();
    fireEvent.click(within(row!).getByRole('button', { name: '修改' }));

    const dialog = await screen.findByRole('dialog');
    const visibleSwitch = await within(dialog).findByRole('switch', { name: '侧边栏可见' });
    expect(visibleSwitch).toBeChecked();
    expect(within(dialog).getByText('显示在侧边栏')).toBeInTheDocument();
    expect(within(dialog).queryByText('状态')).not.toBeInTheDocument();

    fireEvent.click(visibleSwitch);
    await waitFor(() =>
      expect(within(dialog).getByText('不在侧边栏显示，页面仍可访问')).toBeInTheDocument(),
    );
    fireEvent.click(within(dialog).getByRole('button', { name: /保\s*存/ }));
    await waitFor(() => expect(updateMock).toHaveBeenCalled());
    expect(updateMock.mock.calls[0]?.[2]).toMatchObject({ visible: false });
  }, 120000);

  it('saves a page without any scope field', async () => {
    const { createResourceApi } = await import('@/api/system');
    const createMock = createResourceApi as ReturnType<typeof vi.fn>;
    createMock.mockClear();
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await waitFor(() => expect(screen.getByText('新增菜单')).toBeInTheDocument());
    await waitFor(() => expect(readSegmented()).toEqual(['目录', '页面']));
    chooseMenuType('页面');

    expect(document.getElementById('scope')).toBeNull();

    fireEvent.change(await screen.findByLabelText('菜单名称', { selector: 'input' }), { target: { value: '新页面' } });
    await fillRoutePath('/new-page');
    expect(screen.queryByLabelText('权限码')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(createMock).toHaveBeenCalled());
    const payload = createMock.mock.calls[0]?.[1] as Record<string, unknown>;
    expect(payload).toMatchObject({ type: 'page', routePath: '/new-page', code: 'new_page' });
    expect(payload).not.toHaveProperty('scope');
  }, 120000);

  it('saves a directory without any scope field', async () => {
    const { createResourceApi } = await import('@/api/system');
    const createMock = createResourceApi as ReturnType<typeof vi.fn>;
    createMock.mockClear();
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await waitFor(() => expect(screen.getByText('新增菜单')).toBeInTheDocument());
    await waitFor(() => expect(readSegmented()).toEqual(['目录', '页面']));

    fireEvent.change(await screen.findByLabelText('菜单名称', { selector: 'input' }), { target: { value: '新目录' } });
    await fillRoutePath('/org/new-dir');
    expect(screen.queryByLabelText('权限码')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(createMock).toHaveBeenCalled());
    const payload = createMock.mock.calls[0]?.[1] as Record<string, unknown>;
    expect(payload).toMatchObject({
      type: 'directory',
      routePath: '/org/new-dir',
      code: 'org_new_dir',
    });
    expect(payload).not.toHaveProperty('scope');
  }, 120000);
});

describe('MenuPage directory/page code identity', () => {
  it('regenerates the code when the route path changes on edit', async () => {
    const { updateResourceApi } = await import('@/api/system');
    const updateMock = updateResourceApi as ReturnType<typeof vi.fn>;
    updateMock.mockClear();
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);
    await screen.findByText('工作台');

    fireEvent.click(within(rowOf(screen.getByText('工作台'))!).getByRole('button', { name: '修改' }));
    const dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(within(dialog).getByLabelText('路由路径')).toHaveValue('/analytics'));
    await fillRoutePath('/analytics/renamed');
    fireEvent.change(within(dialog).getByLabelText('菜单名称', { selector: 'input' }), {
      target: { value: '工作台改名' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));

    await waitFor(() => expect(updateMock).toHaveBeenCalled());
    const payload = updateMock.mock.calls[0]?.[2] as Record<string, unknown>;
    expect(payload).toMatchObject({
      code: 'analytics_renamed',
      routePath: '/analytics/renamed',
      name: '工作台改名',
    });
  }, 120000);
});

describe('MenuPage search and path links', () => {
  it('filters the tree by menu name', async () => {
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);
    await screen.findByText('工作台');

    fireEvent.change(screen.getByPlaceholderText('菜单名称'), { target: { value: '工作台' } });
    fireEvent.click(screen.getByRole('button', { name: '查询' }));

    await waitFor(() => expect(screen.queryByText('组织权限')).toBeNull());
    expect(screen.getByText('工作台')).toBeInTheDocument();
  });

  it('filters the tree by status', async () => {
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);
    await screen.findByText('外部文档');

    await chooseStatus('禁用');
    fireEvent.click(screen.getByRole('button', { name: '查询' }));

    await waitFor(() => expect(screen.queryByText('工作台')).toBeNull());
    expect(screen.getByText('外部文档')).toBeInTheDocument();
  });

  it('filters the tree by API path or route path', async () => {
    mockMenus();
    const { container } = render(<StrictMode><MenuPage /></StrictMode>);
    await screen.findByText('工作台');

    fireEvent.change(screen.getByPlaceholderText('路径'), { target: { value: '/api/system/users/export' } });
    fireEvent.click(screen.getByRole('button', { name: '查询' }));

    await waitFor(() => expect(screen.queryByText('工作台')).toBeNull());
    // A matching button stays under its collapsed ancestors in the tree.
    await expand(container, '组织权限');
    await expand(container, '用户管理');
    expect(screen.getByText('导出用户')).toBeInTheDocument();

    fireEvent.change(screen.getByPlaceholderText('路径'), { target: { value: '/organization/users' } });
    fireEvent.click(screen.getByRole('button', { name: '查询' }));

    await waitFor(() => expect(screen.queryByText('工作台')).toBeNull());
    expect(screen.getByText('用户管理')).toBeInTheDocument();
  });

  it('opens an http target in a new tab and leaves internal routes as text', async () => {
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);

    const link = await screen.findByRole('link', { name: 'https://example.com/docs' });
    expect(link).toHaveAttribute('href', 'https://example.com/docs');
    expect(link).toHaveAttribute('target', '_blank');
    expect(link).toHaveAttribute('rel', 'noopener noreferrer');
    expect(screen.queryByRole('link', { name: '/organization' })).toBeNull();
  });

  it('marks the route path as required and shows the link rule as always-visible help under the field', async () => {
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await waitFor(() => expect(screen.getByText('新增菜单')).toBeInTheDocument());
    await waitFor(() => expect(document.getElementById('routePath')).toBeInTheDocument());

    const routePathItem = document.getElementById('routePath')!.closest('.ant-form-item') as HTMLElement;
    // The asterisk carries the "required" signal now that the hint dropped it.
    expect(routePathItem.querySelector('.ant-form-item-required')).not.toBeNull();
    expect(within(routePathItem).queryByRole('button', { name: '字段说明' })).toBeNull();
    const hint = routePathItem.querySelector('.ant-form-item-extra')?.textContent ?? '';
    expect(hint).toMatch(/http\(s\):\/\//);
    expect(hint).not.toMatch(/必填/);
  });

  it('rejects a route path without a leading slash or http(s) scheme', async () => {
    mockMenus();
    render(<StrictMode><MenuPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const dialog = await screen.findByRole('dialog');
    await waitFor(() => expect(screen.getByText('新增菜单')).toBeInTheDocument());

    fireEvent.change(within(dialog).getByLabelText('菜单名称', { selector: 'input' }), {
      target: { value: 'Bad Route' },
    });
    await fillRoutePath('organization/users');
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));

    const routePathItem = document.getElementById('routePath')!.closest('.ant-form-item') as HTMLElement;
    await waitFor(() =>
      expect(within(routePathItem).queryByText(/http:\/\/|https:\/\//)).toBeInTheDocument(),
    );
  });
});

describe('MenuPage create defaults', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('seeds the sort field with 0 like the other resource pages', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);

    render(<StrictMode><MenuPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));

    await waitFor(() => expect(document.getElementById('sort')).toHaveValue(0));
  });
});
