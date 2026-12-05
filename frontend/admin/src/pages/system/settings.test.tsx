import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  deleteDictionaryItemApi: vi.fn(),
  deleteDictionaryTypeApi: vi.fn(),
  listConfigsApi: vi.fn(),
  listDictionaryTypesApi: vi.fn(),
  listDictionaryItemsApi: vi.fn(),
  sendTestMailApi: vi.fn(),
  updateConfigApi: vi.fn(),
  updateDictionaryItemApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  createDictionaryItemApi: vi.fn(),
  createDictionaryTypeApi: vi.fn(),
  createResourceApi: vi.fn(),
  deleteDictionaryItemApi: apiMocks.deleteDictionaryItemApi,
  deleteDictionaryTypeApi: apiMocks.deleteDictionaryTypeApi,
  deleteResourceApi: vi.fn(),
  listConfigsApi: apiMocks.listConfigsApi,
  listDictionaryItemsApi: apiMocks.listDictionaryItemsApi,
  listDictionaryTypesApi: apiMocks.listDictionaryTypesApi,
  listResourceApi: vi.fn(),
  sendTestMailApi: apiMocks.sendTestMailApi,
  updateConfigApi: apiMocks.updateConfigApi,
  updateDictionaryItemApi: apiMocks.updateDictionaryItemApi,
  updateDictionaryTypeApi: vi.fn(),
  updateResourceApi: vi.fn(),
}));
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
class ResizeObserverMock {
  disconnect() {}
  observe() {}
  unobserve() {}
}
vi.stubGlobal('ResizeObserver', ResizeObserverMock);
vi.mock('@/components/TablePanel', () => ({
  TablePanel: ({ columns, dataSource }: { columns: Array<{ dataIndex?: string; render?: (value: unknown, row: Record<string, unknown>, index: number) => React.ReactNode }>; dataSource: Array<Record<string, unknown>> }) => <div>{dataSource.map((row, rowIndex) => <div key={String(row.id)}>{columns.map((column, index) => <div key={column.dataIndex || index}>{column.render ? column.render(column.dataIndex ? row[column.dataIndex] : undefined, row, rowIndex) : String(column.dataIndex ? row[column.dataIndex] ?? '' : '')}</div>)}</div>)}</div>,
}));
vi.mock('@/components/Page', () => ({ Page: ({ children }: { children: React.ReactNode }) => <>{children}</> }));

import i18n from '@/i18n';
import { ConfigPage, DictionaryPage } from './settings';

async function findDictionaryType(name: string) {
  const matches = await screen.findAllByText(name);
  const type = matches.find((element) => element.closest('.dictionary-type-row'));
  if (!type) throw new Error(`Dictionary type not found: ${name}`);
  return type;
}

function dictionaryItemRow(label: string) {
  const cell = Array.from(document.querySelectorAll('.dictionary-label-cell'))
    .find((element) => element.textContent === label);
  const row = cell?.parentElement?.parentElement;
  if (!row) throw new Error(`Dictionary item not found: ${label}`);
  return row;
}

describe('DictionaryPage edit drawer echo', () => {
  afterEach(cleanup);

  it('echoes the list item into the edit dialog under StrictMode', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue([{ id: 1, name: '性别', code: 'gender', isSystem: false, itemCount: 1 }]);
    apiMocks.listDictionaryItemsApi.mockResolvedValue([{ id: 10, label: '男', value: '1', color: 'blue', sort: 0, status: 1 }]);
    apiMocks.updateDictionaryItemApi.mockResolvedValue(undefined);

    render(<StrictMode><DictionaryPage /></StrictMode>);

    fireEvent.click(await findDictionaryType('性别'));
    await screen.findByText('男');
    fireEvent.click(within(dictionaryItemRow('男')).getByRole('button', { name: '编辑' }));

    await waitFor(() => {
      expect(screen.getByLabelText('标签')).toHaveValue('男');
      expect(screen.getByLabelText('数值')).toHaveValue('1');
      expect(screen.getByLabelText('数值')).toBeDisabled();
      expect(document.getElementById('status')).toHaveAttribute('aria-checked', 'true');
    });

    fireEvent.change(screen.getByLabelText('标签'), { target: { value: '男士' } });
    const colorSelect = screen.getByLabelText('颜色').closest('.ant-select')!;
    fireEvent.mouseDown(colorSelect);
    const successOption = await screen.findByTitle('成功');
    fireEvent.mouseDown(successOption);
    fireEvent.click(successOption);
    await waitFor(() => expect(colorSelect).toHaveTextContent('成功'));
    // antd 在两个汉字的按钮文案里插一个空格（"保 存"），所以用正则匹配。
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));
    await waitFor(() => expect(apiMocks.updateDictionaryItemApi).toHaveBeenCalledWith(10, expect.objectContaining({ label: '男士', value: '1', color: 'green', status: 1 })));
  });

  it('closes an edited dictionary item without a discard prompt when the value is restored', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue([{ id: 1, name: '性别', code: 'gender', isSystem: false, itemCount: 1 }]);
    apiMocks.listDictionaryItemsApi.mockResolvedValue([
      { id: 10, label: '男', value: '1', color: 'blue', sort: 0, status: 1 },
    ]);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    fireEvent.click(await findDictionaryType('性别'));
    await screen.findByText('男');
    fireEvent.click(within(dictionaryItemRow('男')).getByRole('button', { name: '编辑' }));

    const label = await screen.findByLabelText('标签');
    fireEvent.change(label, { target: { value: '临时修改' } });
    fireEvent.change(label, { target: { value: '男' } });
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));

    expect(screen.queryByText('放弃未保存的修改？')).not.toBeInTheDocument();
    await waitFor(() => expect(document.querySelector('.form-drawer')).not.toBeInTheDocument());
  });

  it('does not prompt on close when reopening the drawer after another record', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue([{ id: 1, name: '性别', code: 'gender', isSystem: false, itemCount: 2 }]);
    apiMocks.listDictionaryItemsApi.mockResolvedValue([
      { id: 10, label: '男', value: '1', color: 'blue', sort: 0, status: 1 },
      { id: 11, label: '女', value: '2', color: 'green', sort: 1, status: 1 },
    ]);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    fireEvent.click(await findDictionaryType('性别'));
    await screen.findByText('男');

    // 第一次打开编辑并原样关闭。
    fireEvent.click(within(dictionaryItemRow('男')).getByRole('button', { name: '编辑' }));
    await screen.findByLabelText('标签');
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));
    await waitFor(() => expect(document.querySelector('.form-drawer')).not.toBeInTheDocument());

    // 再打开另一条记录：旧记录的元数据键不应让抽屉看起来是脏的。
    fireEvent.click(within(dictionaryItemRow('女')).getByRole('button', { name: '编辑' }));
    await waitFor(() => expect(screen.getByLabelText('标签')).toHaveValue('女'));
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));
    expect(screen.queryByText('放弃未保存的修改？')).not.toBeInTheDocument();
    await waitFor(() => expect(document.querySelector('.form-drawer')).not.toBeInTheDocument());

    // 编辑后再打开新增：同样不应弹提示。
    fireEvent.click(within(dictionaryItemRow('男')).getByRole('button', { name: '编辑' }));
    await screen.findByLabelText('标签');
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));
    await waitFor(() => expect(document.querySelector('.form-drawer')).not.toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: '新增字典项' }));
    await screen.findByLabelText('标签');
    fireEvent.click(screen.getByRole('button', { name: '关闭' }));
    expect(screen.queryByText('放弃未保存的修改？')).not.toBeInTheDocument();
  });

  it('disables the code field when editing a built-in dictionary type', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue([
      { id: 2, name: '系统字典', code: 'sys_kind', isSystem: true, itemCount: 0 },
    ]);
    apiMocks.listDictionaryItemsApi.mockResolvedValue([]);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    const typeRow = (await findDictionaryType('系统字典')).closest('.dictionary-type-row')!;
    fireEvent.click(within(typeRow).getByRole('button', { name: '编辑' }));

    expect(await screen.findByLabelText('字典编码')).toBeDisabled();
    expect(screen.getByLabelText('字典编码')).toHaveValue('sys_kind');
    expect(screen.getByLabelText('字典名称')).toBeEnabled();
  });

  it('keeps the code field editable for custom dictionary types', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue([
      { id: 1, name: '性别', code: 'gender', isSystem: false, itemCount: 0 },
    ]);
    apiMocks.listDictionaryItemsApi.mockResolvedValue([]);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    const typeRow = (await findDictionaryType('性别')).closest('.dictionary-type-row')!;
    fireEvent.click(within(typeRow).getByRole('button', { name: '编辑' }));

    expect(await screen.findByLabelText('字典编码')).toBeEnabled();
  });

  it('shows the freshly loaded row when editing a different dictionary item after saving', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue([{ id: 1, name: '性别', code: 'gender', isSystem: false, itemCount: 2 }]);
    apiMocks.listDictionaryItemsApi.mockResolvedValue([
      { id: 10, label: '男', value: '1', color: 'blue', sort: 0, status: 1 },
      { id: 11, label: '女', value: '2', color: 'pink', sort: 1, status: 1 },
    ]);
    apiMocks.updateDictionaryItemApi.mockResolvedValue(undefined);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    fireEvent.click(await findDictionaryType('性别'));

    await screen.findByText('女');
    fireEvent.click(within(dictionaryItemRow('男')).getByRole('button', { name: '编辑' }));
    await waitFor(() => expect(screen.getByLabelText('标签')).toHaveValue('男'));

    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));
    await waitFor(() => expect(apiMocks.updateDictionaryItemApi).toHaveBeenCalledWith(10, expect.objectContaining({ label: '男', color: 'blue' })));

    fireEvent.click(within(dictionaryItemRow('女')).getByRole('button', { name: '编辑' }));
    await waitFor(() => expect(screen.getByLabelText('标签')).toHaveValue('女'));
  });
});

describe('DictionaryPage delete', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  const types = [{ id: 1, name: '性别', code: 'gender', isSystem: false, itemCount: 1 }];
  const items = [{ id: 10, label: '男', value: '1', color: 'blue', sort: 0, status: 1 }];

  async function confirmDelete(button: HTMLElement) {
    fireEvent.click(button);
    // antd 会在两个汉字的按钮文案里插一个空格（"确 定"），所以用正则匹配。
    const ok = await screen.findByRole('button', { name: /确\s*定/ });
    fireEvent.click(ok);
  }

  it('deletes a dictionary type after confirmation', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue(types);
    apiMocks.listDictionaryItemsApi.mockResolvedValue(items);
    apiMocks.deleteDictionaryTypeApi.mockResolvedValue(undefined);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    const typeRow = (await findDictionaryType('性别')).closest('.dictionary-type-row')!;
    fireEvent.mouseOver(typeRow);
    expect(within(typeRow).getByRole('button', { name: '编辑' })).toBeInTheDocument();
    expect(within(typeRow).getByRole('button', { name: '预览' })).toBeInTheDocument();
    expect(within(typeRow).getByRole('button', { name: '删除' })).toBeInTheDocument();
    expect(within(typeRow).queryByRole('button', { name: '更多操作' })).not.toBeInTheDocument();
    await confirmDelete(within(typeRow).getByRole('button', { name: '删除' }));

    await waitFor(() => expect(apiMocks.deleteDictionaryTypeApi).toHaveBeenCalledWith(1));
  });

  it('deletes a dictionary item after confirmation', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue(types);
    apiMocks.listDictionaryItemsApi.mockResolvedValue(items);
    apiMocks.deleteDictionaryItemApi.mockResolvedValue(undefined);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    fireEvent.click(await findDictionaryType('性别'));
    await screen.findByText('男');

    const deleteButtons = await screen.findAllByRole('button', { name: '删除' });
    await confirmDelete(deleteButtons[deleteButtons.length - 1]);

    await waitFor(() => expect(apiMocks.deleteDictionaryItemApi).toHaveBeenCalledWith(10));
  });

  it('does not delete a system dictionary', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue([
      { id: 2, name: '系统字典', code: 'sys_kind', isSystem: true, itemCount: 0 },
    ]);
    apiMocks.listDictionaryItemsApi.mockResolvedValue([]);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    const typeRow = (await findDictionaryType('系统字典')).closest('.dictionary-type-row')!;
    expect(within(typeRow).getByRole('button', { name: '删除' })).toBeDisabled();
  });

  it('does not delete items belonging to a system dictionary', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue([
      { id: 2, name: '系统字典', code: 'sys_kind', isSystem: true, itemCount: 1 },
    ]);
    apiMocks.listDictionaryItemsApi.mockResolvedValue(items);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    await screen.findByText('男');

    expect(screen.getAllByRole('button', { name: '删除' }).at(-1)).toBeDisabled();
    expect(apiMocks.deleteDictionaryItemApi).not.toHaveBeenCalled();
  });
});

describe('DictionaryPage preview', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it.each([
    ['segmented', 'radio'],
    ['dropdown', 'combobox'],
    ['checkbox', 'checkbox'],
  ])('previews a %s dictionary with only a close icon', async (displayType, role) => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue([
      { id: 1, name: '性别', code: 'gender', displayType, isSystem: false, itemCount: 2, remark: '字典备注' },
    ]);
    apiMocks.listDictionaryItemsApi.mockResolvedValue([
      { id: 10, label: '男', value: '1', color: 'blue', sort: 0, status: 1 },
      { id: 11, label: '女', value: '2', color: 'pink', sort: 1, status: 1 },
      { id: 12, label: '隐藏', value: '3', sort: 2, status: 0 },
    ]);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    const typeRow = (await findDictionaryType('性别')).closest('.dictionary-type-row');
    expect(typeRow).not.toBeNull();
    fireEvent.mouseOver(within(typeRow!).getByText('性别'));
    expect(await screen.findByRole('tooltip')).toHaveTextContent('字典备注');

    fireEvent.click(within(typeRow!).getByRole('button', { name: '预览' }));

    const dialog = await screen.findByRole('dialog');
    const controls = within(dialog).getAllByRole(role);
    expect(controls.length).toBeGreaterThan(0);
    if (displayType === 'dropdown') {
      fireEvent.mouseDown(dialog.querySelector('.ant-select')!);
      await waitFor(() => expect(controls[0]).toHaveAttribute('aria-expanded', 'true'));
      expect(await screen.findByTitle('男')).toBeInTheDocument();
      expect(await screen.findByTitle('女')).toBeInTheDocument();
      expect(screen.queryByTitle('隐藏')).not.toBeInTheDocument();
      fireEvent.click(screen.getByTitle('女'));
      await waitFor(() => expect(controls[0]).toHaveAttribute('aria-expanded', 'false'));
      expect(within(dialog).getByTitle('女')).toBeInTheDocument();
    } else {
      expect(within(dialog).getByText('男')).toBeInTheDocument();
      expect(within(dialog).getByText('女')).toBeInTheDocument();
      expect(within(dialog).queryByText('隐藏')).not.toBeInTheDocument();
      const femaleControl = within(dialog).getByRole(role, { name: '女' });
      fireEvent.click(femaleControl);
      expect(femaleControl).toBeChecked();
    }
    expect(within(dialog).getByRole('button', { name: 'Close' })).toBeInTheDocument();
    expect(within(dialog).queryByRole('button', { name: /保\s*存|确\s*定/ })).not.toBeInTheDocument();

    fireEvent.click(within(dialog).getByRole('button', { name: 'Close' }));
    fireEvent.click(within(typeRow!).getByRole('button', { name: '预览' }));
    const reopenedDialog = await screen.findByRole('dialog');
    if (displayType === 'dropdown') {
      expect(within(reopenedDialog).queryByTitle('女')).not.toBeInTheDocument();
    } else {
      expect(within(reopenedDialog).getByRole(role, { name: '女' })).not.toBeChecked();
    }
  });

  it('refreshes the preview selection after the default item changes', async () => {
    let storedItems = [
      { id: 10, label: '男', value: '1', color: 'blue', sort: 0, status: 1, isDefault: true },
      { id: 11, label: '女', value: '2', color: 'pink', sort: 1, status: 1, isDefault: false },
    ];
    apiMocks.listDictionaryTypesApi.mockResolvedValue([
      { id: 1, name: '性别', code: 'gender', displayType: 'segmented', isSystem: false, itemCount: 2 },
    ]);
    apiMocks.listDictionaryItemsApi.mockImplementation(async () => storedItems);
    apiMocks.updateDictionaryItemApi.mockImplementation(async (itemID: number, payload: { isDefault?: boolean }) => {
      storedItems = storedItems.map((item) => ({
        ...item,
        isDefault: payload.isDefault ? item.id === itemID : item.id === itemID ? false : item.isDefault,
      }));
    });

    render(<StrictMode><DictionaryPage /></StrictMode>);
    fireEvent.click(await findDictionaryType('性别'));
    await screen.findByText('女');
    const typeRow = (await findDictionaryType('性别')).closest('.dictionary-type-row')!;

    fireEvent.click(within(typeRow).getByRole('button', { name: '预览' }));
    const firstDialog = await screen.findByRole('dialog', { name: /性别.*预览/ });
    expect(within(firstDialog).getByRole('radio', { name: '男' })).toBeChecked();
    fireEvent.click(within(firstDialog).getByRole('button', { name: 'Close' }));

    fireEvent.click(within(dictionaryItemRow('女')).getByRole('button', { name: '编辑' }));
    fireEvent.click(screen.getByRole('switch', { name: '是否默认' }));
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));
    await waitFor(() => expect(apiMocks.updateDictionaryItemApi).toHaveBeenCalledWith(11, expect.objectContaining({ isDefault: true })));
    await waitFor(() => expect(within(dictionaryItemRow('女')).getByLabelText('默认')).toBeInTheDocument());

    fireEvent.click(within(typeRow).getByRole('button', { name: '预览' }));
    const secondDialog = await screen.findByRole('dialog', { name: /性别.*预览/ });
    expect(within(secondDialog).getByRole('radio', { name: '女' })).toBeChecked();
    expect(within(secondDialog).getByRole('radio', { name: '男' })).not.toBeChecked();
  });

  it('filters dictionary types by name and code', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue([
      { id: 1, name: '性别', code: 'gender', isSystem: false },
      { id: 2, name: '状态', code: 'user_status', isSystem: false },
    ]);
    apiMocks.listDictionaryItemsApi.mockResolvedValue([]);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    await findDictionaryType('性别');
    fireEvent.change(screen.getByLabelText('关键词'), { target: { value: 'user_status' } });

    const typeList = document.querySelector('.dictionary-type-list')!;
    expect(within(typeList).queryByText('性别')).not.toBeInTheDocument();
    expect(within(typeList).getByText('状态')).toBeInTheDocument();
  });
});

describe('DictionaryPage items table', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('marks only the default item, toggles status, and leaves an empty remark blank', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue([
      { id: 1, name: '性别', code: 'gender', isSystem: false, itemCount: 2 },
    ]);
    apiMocks.listDictionaryItemsApi.mockResolvedValue([
      { id: 10, label: '男', value: '1', color: 'blue', sort: 0, status: 1, isDefault: true, remark: '' },
      { id: 11, label: '女', value: '2', color: 'pink', sort: 1, status: 1, isDefault: false, remark: '备注' },
    ]);
    apiMocks.updateDictionaryItemApi.mockResolvedValue(undefined);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    fireEvent.click(await findDictionaryType('性别'));
    await screen.findByText('男');

    const addItem = screen.getByRole('button', { name: '新增字典项' });
    expect(addItem).not.toHaveTextContent('新增字典项');
    expect(screen.getAllByLabelText('默认')).toHaveLength(1);
    expect(screen.getByText('备注')).toBeInTheDocument();
    const defaultRow = screen.getByText('男').parentElement?.parentElement;
    expect(defaultRow).not.toHaveTextContent('—');

    fireEvent.click(screen.getAllByRole('switch', { name: '状态' })[0]);
    await waitFor(() => expect(apiMocks.updateDictionaryItemApi).toHaveBeenCalledWith(10, expect.objectContaining({
      label: '男',
      status: 0,
      isDefault: true,
    })));
  });

  it('keeps the value field editable when creating a dictionary item', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue([
      { id: 1, name: '性别', code: 'gender', isSystem: false, itemCount: 0 },
    ]);
    apiMocks.listDictionaryItemsApi.mockResolvedValue([]);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    fireEvent.click(await findDictionaryType('性别'));
    fireEvent.click(await screen.findByRole('button', { name: '新增字典项' }));

    expect(await screen.findByLabelText('数值')).toBeEnabled();
    // Sort shares the department stepper and defaults to 0.
    expect(screen.getByLabelText('排序')).toHaveValue(0);
  });

  it('hides the add control for a built-in dictionary', async () => {
    apiMocks.listDictionaryTypesApi.mockResolvedValue([
      { id: 2, name: '系统字典', code: 'sys_kind', isSystem: true, itemCount: 1 },
    ]);
    apiMocks.listDictionaryItemsApi.mockResolvedValue([
      { id: 10, label: '男', value: '1', color: 'blue', sort: 0, status: 1 },
    ]);

    render(<StrictMode><DictionaryPage /></StrictMode>);
    await screen.findByText('男');

    expect(screen.queryByRole('button', { name: '新增字典项' })).not.toBeInTheDocument();
  });
});

describe('ConfigPage form layout', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  const configRows = [
    { id: 1, group: 'basic', name: '公司名称', key: 'system.companyName', value: 'old-name', valueType: 'string', remark: '底栏显示' },
    { id: 2, group: 'basic', name: '保留数量', key: 'system.keep', value: '5', valueType: 'number', remark: '保留数量说明' },
    { id: 3, group: 'basic', name: '启用开关', key: 'system.enabled', value: 'false', valueType: 'boolean' },
    { id: 4, group: 'basic', name: '访问密钥', key: 'system.secret', value: '********', valueType: 'string', isSecret: true },
  ];

  beforeEach(() => {
    apiMocks.listConfigsApi.mockImplementation(async (group?: string) =>
      group === 'basic' ? configRows : [],
    );
  });

  it('renders grouped fields and saves only edited values on submit', async () => {
    apiMocks.updateConfigApi.mockResolvedValue(undefined);

    render(<StrictMode><ConfigPage /></StrictMode>);

    await screen.findByText('网站配置');
    expect((await screen.findAllByText('基础设置')).length).toBeGreaterThan(0);
    const hintButton = screen.getByRole('button', { name: '字段说明' });
    fireEvent.mouseEnter(hintButton);
    expect(await screen.findByRole('tooltip')).toHaveTextContent('保留数量说明');

    const companyField = await screen.findByLabelText('公司名称');
    expect(companyField).toHaveAttribute('placeholder', '请输入公司名称');
    expect(companyField.closest('.config-form-field')?.querySelector('label')).not.toHaveTextContent('*');
    expect(companyField.closest('.config-form-field')?.querySelector('button')).toBeNull();
    fireEvent.change(companyField, { target: { value: 'new-name' } });
    fireEvent.change(screen.getByLabelText('保留数量'), { target: { value: '8' } });
    fireEvent.click(screen.getByRole('switch'));
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));

    await waitFor(() => expect(apiMocks.updateConfigApi).toHaveBeenCalledWith('system.companyName', 'new-name'));
    expect(apiMocks.updateConfigApi).toHaveBeenCalledWith('system.keep', '8');
    expect(apiMocks.updateConfigApi).toHaveBeenCalledWith('system.enabled', 'true');
    // 未改动的密文字段不应提交
    expect(apiMocks.updateConfigApi).not.toHaveBeenCalledWith('system.secret', expect.anything());
  });

  it('renders the captcha style as a read-only dropdown and saves the chosen value', async () => {
    apiMocks.updateConfigApi.mockResolvedValue(undefined);
    apiMocks.listConfigsApi.mockImplementation(async (group?: string) =>
      group === 'security'
        ? [{ id: 9, group: 'security', name: '验证码样式', key: 'security.captcha.type', value: '1', valueType: 'number' }]
        : [],
    );

    render(<StrictMode><ConfigPage /></StrictMode>);
    // 安全策略 now lives inside the 网站配置 tab; no separate 安全配置 tab.
    expect(screen.queryByText('安全配置')).not.toBeInTheDocument();
    expect(await screen.findByText('安全策略')).toBeInTheDocument();

    const combo = await screen.findByRole('combobox', { name: '验证码样式' });
    // 只读下拉：不显示搜索框，选项只能从固定列表里挑。
    expect(combo.closest('.ant-select')).not.toHaveClass('ant-select-show-search');
    expect(document.querySelectorAll('.ant-segmented')).toHaveLength(0);
    fireEvent.mouseDown(combo);
    const off = await screen.findByText('关闭验证', { selector: '.ant-select-item-option-content' });
    fireEvent.click(off);
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));

    await waitFor(() => expect(apiMocks.updateConfigApi).toHaveBeenCalledWith('security.captcha.type', '0'));
  });

  it('renders the mail tab without toggles/tips and derives the port from encryption', async () => {
    apiMocks.updateConfigApi.mockResolvedValue(undefined);
    apiMocks.sendTestMailApi.mockResolvedValue({ success: true });
    apiMocks.listConfigsApi.mockImplementation(async (group?: string) =>
      group === 'mail'
        ? [
            { id: 1, group: 'mail', name: '启用邮件服务', key: 'mail.smtp.enabled', value: 'false', valueType: 'boolean', remark: '旧开关' },
            { id: 2, group: 'mail', name: 'SMTP 服务器', key: 'mail.smtp.host', value: 'smtp.example.com', valueType: 'string', remark: '帮助说明' },
            { id: 3, group: 'mail', name: 'SMTP 端口', key: 'mail.smtp.port', value: '465', valueType: 'number' },
            { id: 4, group: 'mail', name: '加密方式', key: 'mail.smtp.encryption', value: 'tls', valueType: 'string' },
            { id: 5, group: 'mail', name: 'SMTP 账号', key: 'mail.smtp.username', value: 'noreply@example.com', valueType: 'string' },
            { id: 6, group: 'mail', name: 'SMTP 密码', key: 'mail.smtp.password', value: '********', valueType: 'string', isSecret: true },
            { id: 9, group: 'mail', name: '邀请链接域名', key: 'mail.invite.baseUrl', value: 'https://admin.example.com', valueType: 'string' },
            { id: 10, group: 'mail', name: '测试邮箱', key: 'mail.smtp.testTo', value: 'admin@example.com', valueType: 'string' },
          ]
        : [],
    );

    const { container } = render(<StrictMode><ConfigPage /></StrictMode>);
    fireEvent.click(await screen.findByText('邮件配置'));

    const host = await screen.findByLabelText('SMTP 服务器');
    expect(host).toHaveValue('smtp.example.com');
    expect(host).toHaveAttribute('placeholder', '例如 smtp.exmail.qq.com');
    const password = screen.getByLabelText('SMTP 密码');
    expect(password).toHaveValue('********');
    expect(password.closest('.ant-input-affix-wrapper')?.querySelector('.ant-input-password-icon')).toBeNull();
    expect(screen.getByLabelText('SMTP 账号')).toHaveAttribute('placeholder', '例如 noreply@example.com');
    expect(screen.queryByLabelText('发件人邮箱')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('发件人名称')).not.toBeInTheDocument();
    const testTo = screen.getByLabelText('测试邮箱');
    expect(testTo).toHaveValue('admin@example.com');
    expect(testTo).toHaveAttribute('placeholder', '例如 admin@example.com');
    expect(testTo.closest('.config-form-field')?.querySelector('label')).not.toHaveTextContent('*');
    const testButton = screen.getByRole('button', { name: '发送测试邮件' });
    expect(testTo.closest('.ant-input-affix-wrapper')).toContainElement(testButton);
    // 未保存的服务器地址也要用于本次测试连接。
    fireEvent.change(host, { target: { value: 'smtp.new.example.com' } });
    fireEvent.click(testButton);
    await waitFor(() => expect(apiMocks.sendTestMailApi).toHaveBeenCalledWith({
      to: 'admin@example.com',
      host: 'smtp.new.example.com',
      port: '465',
      encryption: 'tls',
      username: 'noreply@example.com',
      password: '********',
    }));

    // 掩码密码点击即清空，避免新密码追加在星号后面。
    fireEvent.click(password);
    expect(password).toHaveValue('');
    expect(password.closest('.ant-input-affix-wrapper')?.querySelector('.ant-input-password-icon')).toBeNull();
    // 输入真实密码后恢复查看图标。
    fireEvent.change(password, { target: { value: 'new-secret' } });
    expect(password.closest('.ant-input-affix-wrapper')?.querySelector('.ant-input-password-icon')).not.toBeNull();
    fireEvent.change(password, { target: { value: '' } });

    // 加密方式排在第一行并独占整行。
    const fields = [...container.querySelectorAll('.config-form-field')];
    expect(fields[0]).toHaveTextContent('加密方式');
    expect(fields[0]).toHaveClass('config-form-field--wide');

    // 旧开关和邀请链接域名不再渲染；只有密码保留一个帮助图标。
    expect(screen.queryByText('启用邮件服务')).not.toBeInTheDocument();
    expect(screen.queryByText('邀请链接域名')).not.toBeInTheDocument();
    const passwordHint = screen.getByRole('button', { name: '字段说明' });
    fireEvent.mouseEnter(passwordHint);
    expect(await screen.findByRole('tooltip')).toHaveTextContent('SMTP 密码不是邮箱登录密码');
    expect(screen.queryByText('不加密')).not.toBeInTheDocument();

    fireEvent.click(screen.getByText('STARTTLS'));
    expect(screen.getByLabelText('SMTP 端口')).toHaveValue('587');
    fireEvent.click(screen.getByRole('button', { name: /^保\s*存$/ }));

    await waitFor(() => expect(apiMocks.updateConfigApi).toHaveBeenCalledWith('mail.smtp.encryption', 'starttls'));
    expect(apiMocks.updateConfigApi).toHaveBeenCalledWith('mail.smtp.port', '587');
    // 未改动的密文密码不应提交。
    expect(apiMocks.updateConfigApi).not.toHaveBeenCalledWith('mail.smtp.password', expect.anything());
  });

  it('pairs date-time with copyright and company/ICP on shared rows in Chinese', async () => {
    apiMocks.listConfigsApi.mockImplementation(async (group?: string) =>
      group === 'basic'
        ? [
            { id: 1, group: 'basic', name: '日期时间格式', key: 'system.dateTimeFormat', value: 'YYYY-MM-DD HH:mm:ss', valueType: 'string' },
            { id: 2, group: 'basic', name: 'ICP 网站链接', key: 'system.icpLink', value: '', valueType: 'string' },
            { id: 3, group: 'basic', name: '公司主页', key: 'system.companySiteLink', value: '', valueType: 'string' },
            { id: 4, group: 'basic', name: '公司名称', key: 'system.companyName', value: '', valueType: 'string', remark: '底栏显示' },
            { id: 5, group: 'basic', name: '版权信息', key: 'system.copyright', value: '', valueType: 'string', remark: '版权说明' },
            { id: 6, group: 'basic', name: 'ICP 备案号', key: 'system.icp', value: '', valueType: 'string' },
          ]
        : [],
    );

    const { container } = render(<StrictMode><ConfigPage /></StrictMode>);
    await screen.findByLabelText('日期时间格式');

    const fields = [...container.querySelectorAll('.config-form-field')];
    expect(fields.map((node) => node.querySelector('label')?.textContent)).toEqual([
      '日期时间格式', '版权信息', '公司名称', '公司主页', 'ICP 备案号', 'ICP 网站链接',
    ]);
    expect(screen.getByLabelText('日期时间格式')).toHaveAttribute('placeholder', '请输入日期时间格式');
    expect(screen.getByLabelText('版权信息')).toHaveAttribute('placeholder', `Copyright © ${new Date().getFullYear()}`);
    expect(screen.getByLabelText('公司名称')).toHaveAttribute('placeholder', '请输入公司名称');
    expect(screen.getByLabelText('公司主页')).toHaveAttribute('placeholder', '请输入公司主页');
    expect(screen.getByLabelText('ICP 备案号')).toHaveAttribute('placeholder', '请输入 ICP 备案号');
    expect(screen.getByLabelText('ICP 网站链接')).toHaveAttribute('placeholder', 'https://beian.miit.gov.cn');
    expect(fields.every((node) => !node.querySelector('label')?.textContent?.includes('*'))).toBe(true);
    expect(screen.queryByRole('button', { name: '字段说明' })).not.toBeInTheDocument();
    const formatButton = screen.getByRole('button', { name: '常用格式' });
    expect(formatButton).not.toHaveAttribute('title');
    expect(screen.getByLabelText('日期时间格式').closest('.ant-input-affix-wrapper')).toContainElement(formatButton);
    expect(screen.queryByRole('button', { name: /重\s*置/ })).not.toBeInTheDocument();
  });

  it('hides ICP fields when the UI language is English', async () => {
    await i18n.changeLanguage('en-US');
    apiMocks.listConfigsApi.mockImplementation(async (group?: string) =>
      group === 'basic'
        ? [
            { id: 1, group: 'basic', name: 'Date-time format', key: 'system.dateTimeFormat', value: 'YYYY-MM-DD HH:mm:ss', valueType: 'string' },
            { id: 2, group: 'basic', name: 'ICP Website Link', key: 'system.icpLink', value: '', valueType: 'string' },
            { id: 3, group: 'basic', name: 'Company Homepage', key: 'system.companySiteLink', value: '', valueType: 'string' },
            { id: 4, group: 'basic', name: 'Company Name', key: 'system.companyName', value: '', valueType: 'string' },
            { id: 5, group: 'basic', name: 'Copyright', key: 'system.copyright', value: '', valueType: 'string' },
            { id: 6, group: 'basic', name: 'ICP Filing Number', key: 'system.icp', value: '', valueType: 'string' },
          ]
        : [],
    );

    const { container } = render(<StrictMode><ConfigPage /></StrictMode>);
    await screen.findByLabelText('Date-time format');

    const fields = [...container.querySelectorAll('.config-form-field')];
    expect(fields.map((node) => node.querySelector('label')?.textContent)).toEqual([
      'Date-time format', 'Copyright', 'Company Name', 'Company Homepage',
    ]);
    expect(screen.queryByLabelText('ICP Filing Number')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('ICP Website Link')).not.toBeInTheDocument();
    await i18n.changeLanguage('zh-CN');
  });

  it('applies a reserved date-time format from the preset icon', async () => {
    apiMocks.listConfigsApi.mockImplementation(async (group?: string) =>
      group === 'basic'
        ? [{ id: 1, group: 'basic', name: '日期时间格式', key: 'system.dateTimeFormat', value: 'YYYY-MM-DD HH:mm:ss', valueType: 'string' }]
        : [],
    );

    render(<StrictMode><ConfigPage /></StrictMode>);
    const input = await screen.findByLabelText('日期时间格式');
    fireEvent.click(screen.getByRole('button', { name: '常用格式' }));
    fireEvent.click(await screen.findByText('YYYY/MM/DD HH:mm'));
    await waitFor(() => expect(input).toHaveValue('YYYY/MM/DD HH:mm'));
  });
});



