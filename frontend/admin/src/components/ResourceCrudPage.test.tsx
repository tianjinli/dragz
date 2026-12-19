import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import dayjs from 'dayjs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { resolveSearchDateRangeValue } from './searchDateRange';

const apiMocks = vi.hoisted(() => ({
  createResourceApi: vi.fn(),
  listResourceApi: vi.fn(),
  updateResourceApi: vi.fn(),
  updateResourceStatusApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  createResourceApi: apiMocks.createResourceApi,
  deleteResourceApi: vi.fn(),
  listResourceApi: apiMocks.listResourceApi,
  updateResourceApi: apiMocks.updateResourceApi,
  updateResourceStatusApi: apiMocks.updateResourceStatusApi,
  updateResourceEnabledApi: apiMocks.updateResourceStatusApi,
  updateResourceVisibleApi: vi.fn(),
}));
vi.mock('@/stores/access', () => ({ hasAccessByCodes: () => true }));
vi.mock('@/stores/preferences', () => ({
  usePreferencesStore: Object.assign(() => ({}), { getState: () => ({ preferences: { custom: { defaultTableSize: 20 } } }) }),
}));
vi.mock('./TablePanel', () => ({
  TablePanel: ({ columns, dataSource }: { columns: Array<{ dataIndex?: string; render?: (value: unknown, row: Record<string, unknown>) => React.ReactNode }>; dataSource: Array<Record<string, unknown>> }) => <div>{dataSource.map((row) => <div key={String(row.id)}>{columns.map((column, index) => <div key={column.dataIndex || index}>{column.render ? column.render(column.dataIndex ? row[column.dataIndex] : undefined, row) : String(column.dataIndex ? row[column.dataIndex] ?? '' : '')}</div>)}</div>)}</div>,
}));
vi.mock('./FormDrawer', () => ({
  FormDrawer: ({ afterClose, children, destroyOnHidden, onOk, open }: { afterClose?: () => void; children: React.ReactNode; destroyOnHidden?: boolean; onOk: () => void | Promise<void>; open: boolean }) => (
    <div aria-hidden={!open} data-destroy-on-hidden={String(destroyOnHidden)} role="dialog">
      {children}
      <button aria-label="保存" type="button" onClick={() => void onOk()} />
      {!open ? <button type="button" onClick={afterClose}>结束关闭动画</button> : null}
    </div>
  ),
}));
vi.mock('./Page', () => ({ Page: ({ children }: { children: React.ReactNode }) => <>{children}</> }));
vi.mock('@/components/NoticeRealtimeAlerts', () => ({ NoticeRealtimeAlerts: () => null }));

// The delete Popconfirm measures its own trigger; jsdom has no ResizeObserver.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
vi.stubGlobal('ResizeObserver', ResizeObserverStub);

import {
  ResourceCrudPage,
  buildSelectTree,
  reparentOrphanRows,
  selectableTagRender,
  selectableTreeRows,
} from './ResourceCrudPage';

describe('ResourceCrudPage edit drawer', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('wraps plain text cells with width-bound Tooltip for ellipsis tips', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      { id: 1, name: '超长名称用于触发省略号与 tips', enabled: true },
    ]);

    const { container } = render(
      <ResourceCrudPage
        columns={[{ dataIndex: 'name', title: '名称' }]}
        createCode="create"
        deleteCode="delete"
        endpoint="/system/departments"
        fields={[{ key: 'name', label: '名称', required: true }]}
        title="部门"
        updateCode="update"
      />,
    );

    await waitFor(() => {
      expect(container.querySelector('.table-panel-ellipsis-tip')).toHaveTextContent(
        '超长名称用于触发省略号与 tips',
      );
    });
  });

  it('renders the wrap option as full text instead of an ellipsis tip', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      { id: 2, value: 'Clean up historical audit logs' },
    ]);

    const { container } = render(
      <ResourceCrudPage
        columns={[{ dataIndex: 'value', title: '英文', wrap: true }]}
        createCode="create"
        deleteCode="delete"
        endpoint="/system/roles"
        fields={[{ key: 'value', label: '英文', required: true }]}
        title="翻译"
        updateCode="update"
      />,
    );

    await waitFor(() => {
      expect(container.querySelector('.table-panel-wrap-cell')).toHaveTextContent(
        'Clean up historical audit logs',
      );
    });
    // Nothing is hidden behind a hover tip on a column that opted into wrapping.
    expect(container.querySelector('.table-panel-ellipsis-tip')).toBeNull();
  });

  it('opens with values from the selected list row', async () => {
    apiMocks.listResourceApi.mockResolvedValue([{ id: 3, code: 'dev', name: '研发部', enabled: true }]);

    render(<ResourceCrudPage columns={[{ dataIndex: 'name', title: '名称' }]} createCode="create" deleteCode="delete" endpoint="/system/departments" fields={[{ key: 'code', label: '编码', required: true }, { key: 'name', label: '名称', required: true }]} title="部门" updateCode="update"/>);

    fireEvent.click(await screen.findByRole('button', { name: '修改' }));

    await waitFor(() => {
      expect(screen.getByRole('dialog')).toBeInTheDocument();
      expect(screen.getByLabelText('编码')).toHaveValue('dev');
      expect(screen.getByLabelText('名称')).toHaveValue('研发部');
    });
  });

  it('keeps the just-saved values when reopening an edited row even if reload returns stale data', async () => {
    apiMocks.listResourceApi.mockResolvedValue([{ id: 3, code: 'dev', name: '研发部', enabled: true }]);
    apiMocks.updateResourceApi.mockResolvedValue(undefined);

    render(<ResourceCrudPage columns={[{ dataIndex: 'name', title: '名称' }]} createCode="create" deleteCode="delete" endpoint="/system/departments" fields={[{ key: 'code', label: '编码', required: true }, { key: 'name', label: '名称', required: true }]} title="部门" updateCode="update"/>);

    fireEvent.click(await screen.findByRole('button', { name: '修改' }));
    fireEvent.change(await screen.findByLabelText('名称'), { target: { value: '产品部' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(apiMocks.updateResourceApi).toHaveBeenCalledWith('/system/departments', 3, expect.objectContaining({ name: '产品部' })));
    await waitFor(() => expect(screen.getByText('产品部')).toBeInTheDocument());

    fireEvent.click(screen.getByRole('button', { name: '修改' }));

    await waitFor(() => expect(screen.getByLabelText('名称')).toHaveValue('产品部'));
  });

  it('keeps the form mounted while closing and resets it after the animation', async () => {
    const createResourceApi = (await import('@/api/system')).createResourceApi as ReturnType<typeof vi.fn>;
    createResourceApi.mockReset();
    createResourceApi.mockResolvedValue({ id: 9 });
    apiMocks.listResourceApi.mockResolvedValue([]);

    render(<ResourceCrudPage columns={[{ dataIndex: 'name', title: '名称' }]} createCode="create" deleteCode="delete" endpoint="/system/departments" fields={[{ key: 'name', label: '名称', required: true }]} title="部门" updateCode="update"/>);

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const openDrawer = await screen.findByRole('dialog');
    const nameInput = within(openDrawer).getByLabelText('名称');
    fireEvent.change(nameInput, { target: { value: '新部门' } });
    await waitFor(() => expect(nameInput).toHaveValue('新部门'));
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(createResourceApi).toHaveBeenCalledWith('/system/departments', expect.objectContaining({ name: '新部门' })));
    const drawer = screen.getByRole('dialog', { hidden: true });
    expect(drawer).toHaveAttribute('aria-hidden', 'true');
    expect(drawer).toHaveAttribute('data-destroy-on-hidden', 'false');
    expect(screen.getByLabelText('名称')).toHaveValue('新部门');

    fireEvent.click(screen.getByRole('button', { name: '结束关闭动画', hidden: true }));

    await waitFor(() => expect(screen.getByLabelText('名称')).toHaveValue(''));
  });

  it('omits list-only status switches from the drawer but sends defaults on create', async () => {
    apiMocks.createResourceApi.mockReset();
    apiMocks.listResourceApi.mockResolvedValue([]);
    apiMocks.createResourceApi.mockResolvedValue({ id: 4 });

    render(<ResourceCrudPage columns={[{ dataIndex: 'name', title: '名称' }, { dataIndex: 'enabled', title: '状态', width: 80 }]} createCode="create" deleteCode="delete" endpoint="/system/departments" fields={[{ key: 'name', label: '名称', required: true }, { key: 'enabled', label: '启用', type: 'switch' }]} title="部门" updateCode="update"/>);

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const drawer = await screen.findByRole('dialog');
    expect(within(drawer).queryByRole('switch', { hidden: true })).not.toBeInTheDocument();
    fireEvent.change(within(drawer).getByLabelText('名称'), { target: { value: '新部门' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(apiMocks.createResourceApi).toHaveBeenCalledWith('/system/departments', expect.objectContaining({ name: '新部门', enabled: true })));
  });
});

describe('ResourceCrudPage dependent fields', () => {
  afterEach(cleanup);

  it('keeps a just-picked type when a dependent field adopts its first option', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);

    render(
      <ResourceCrudPage
        columns={[{ dataIndex: 'noticeType', title: '类型' }]}
        createCode="create"
        defaultValues={{ noticeType: 'announcement', targetType: 'all', targetIds: [] }}
        deleteCode="delete"
        endpoint="/system/notices"
        fields={[
          {
            key: 'noticeType',
            label: '类型',
            type: 'select',
            required: true,
            options: [
              { label: '公告', value: 'announcement' },
              { label: '通知', value: 'notification' },
            ],
            onChange: (value, { setFieldValue }) => {
              if (value === 'announcement') {
                setFieldValue('targetType', 'all');
                setFieldValue('targetIds', []);
              } else {
                setFieldValue('targetType', 'user');
                setFieldValue('targetIds', []);
              }
            },
          },
          {
            key: 'targetType',
            label: '投放对象',
            type: 'select',
            required: true,
            dependencies: ['noticeType'],
            visibleWhen: (get) => get('noticeType') === 'notification',
            options: [
              { label: '用户', value: 'user' },
              { label: '部门', value: 'department' },
            ],
          },
        ]}
        title="通知公告"
        updateCode="update"
      />,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    fireEvent.click(await screen.findByText('通知'));

    await waitFor(() => {
      expect(screen.getByText('通知').closest('.ant-segmented-item')).toHaveClass(
        'ant-segmented-item-selected',
      );
    });
  });
});

describe('ResourceCrudPage field placeholders', () => {
  afterEach(cleanup);

  it('does not invent resting placeholders from field labels', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);

    render(
      <ResourceCrudPage
        columns={[{ dataIndex: 'name', title: '名称' }]}
        createCode="create"
        deleteCode="delete"
        endpoint="/system/departments"
        fields={[
          { key: 'name', label: '名称', required: true },
          { key: 'remark', label: '备注', type: 'textarea' },
          {
            key: 'parentId',
            label: '上级',
            type: 'select',
            options: [{ label: '无', value: 0 }],
          },
        ]}
        title="部门"
        updateCode="update"
      />,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));

    await screen.findByLabelText('名称', { selector: 'input' });
    expect(screen.queryByPlaceholderText('请输入名称')).toBeNull();
    expect(screen.queryByPlaceholderText('请输入备注')).toBeNull();
    expect(screen.queryByText('请选择上级')).toBeNull();
  });
});

describe('ResourceCrudPage status switch', () => {
  afterEach(cleanup);

  it('renders required fixed-option selects as segmented regardless of option count', async () => {
    apiMocks.listResourceApi.mockResolvedValue([{ id: 3, code: 'dev', name: '研发部', enabled: true }]);

    render(<ResourceCrudPage columns={[{ dataIndex: 'name', title: '名称' }]} createCode="create" deleteCode="delete" endpoint="/system/departments" fields={[{ key: 'method', label: '方法', required: true, type: 'select', options: ['GET','POST','PUT','PATCH','DELETE'].map((item) => ({ label: item, value: item })) }]} title="部门" updateCode="update"/>);

    fireEvent.click(await screen.findByRole('button', { name: '修改' }));

    await waitFor(() => expect(document.querySelector('.ant-segmented')).not.toBeNull());
    expect(within(screen.getByRole('dialog')).queryByRole('combobox')).toBeNull();
    const labels = Array.from(document.querySelectorAll('.ant-segmented-item-label')).map((node) => node.textContent);
    expect(labels).toEqual(['GET', 'POST', 'PUT', 'PATCH', 'DELETE']);
  });

  it('keeps required option selects as a dropdown when requested', async () => {
    apiMocks.listResourceApi.mockResolvedValue([{ id: 3, code: 'dev', name: '研发部', enabled: true }]);

    render(<ResourceCrudPage columns={[{ dataIndex: 'name', title: '名称' }]} createCode="create" deleteCode="delete" endpoint="/system/departments" fields={[{ key: 'method', label: '方法', required: true, type: 'select', selectAsDropdown: true, options: ['GET','POST'].map((item) => ({ label: item, value: item })) }]} title="部门" updateCode="update"/>);

    fireEvent.click(await screen.findByRole('button', { name: '修改' }));

    await waitFor(() => expect(within(screen.getByRole('dialog')).queryByRole('combobox')).not.toBeNull());
    expect(screen.getByRole('dialog').querySelector('.ant-segmented')).toBeNull();
  });

  it('keeps non-required option selects as a dropdown', async () => {
    apiMocks.listResourceApi.mockResolvedValue([{ id: 3, code: 'dev', name: '研发部', enabled: true }]);

    render(<ResourceCrudPage columns={[{ dataIndex: 'name', title: '名称' }]} createCode="create" deleteCode="delete" endpoint="/system/departments" fields={[{ key: 'method', label: '方法', type: 'select', options: ['GET','POST'].map((item) => ({ label: item, value: item })) }]} title="部门" updateCode="update"/>);

    fireEvent.click(await screen.findByRole('button', { name: '修改' }));

    await waitFor(() => expect(within(screen.getByRole('dialog')).queryByRole('combobox')).not.toBeNull());
  });

  it('renders an interactive switch and updates status on toggle', async () => {
    apiMocks.listResourceApi.mockReset();
    apiMocks.updateResourceApi.mockReset();
    apiMocks.updateResourceStatusApi.mockReset();
    apiMocks.listResourceApi.mockResolvedValue([{ id: 3, code: 'dev', name: '研发部', enabled: true }]);
    apiMocks.updateResourceApi.mockResolvedValue(undefined);
    apiMocks.updateResourceStatusApi.mockResolvedValue(undefined);

    render(<ResourceCrudPage columns={[{ dataIndex: 'name', title: '名称' }, { dataIndex: 'enabled', title: '状态', width: 80 }]} createCode="create" deleteCode="delete" endpoint="/system/departments" fields={[{ key: 'name', label: '名称', required: true }, { key: 'enabled', label: '启用', type: 'switch' }]} title="部门" updateCode="update"/>);

    const statusSwitches = await screen.findAllByRole('switch');
    expect(statusSwitches[0]).toHaveAttribute('aria-checked', 'true');
    const callsAfterInitial = apiMocks.listResourceApi.mock.calls.length;
    fireEvent.click(statusSwitches[0]);

    await waitFor(() => expect(apiMocks.updateResourceStatusApi).toHaveBeenCalledWith('/system/departments', 3, false));
    expect(apiMocks.updateResourceApi).not.toHaveBeenCalled();
    expect(apiMocks.listResourceApi.mock.calls.length).toBe(callsAfterInitial);
    await waitFor(() => expect(screen.getAllByRole('switch')[0]).toHaveAttribute('aria-checked', 'false'));
  });

  it('does not render an enabled switch for string lifecycle status fields', async () => {
    apiMocks.listResourceApi.mockReset();
    apiMocks.listResourceApi.mockResolvedValue([{ id: 3, name: '公告', status: 'published' }]);

    render(<ResourceCrudPage columns={[{ dataIndex: 'name', title: '标题' }, { dataIndex: 'status', title: '状态' }]} createCode="create" deleteCode="delete" endpoint="/system/notices" fields={[{ key: 'name', label: '标题', required: true }, { key: 'status', label: '状态', type: 'select', options: [{ label: '草稿', value: 'draft' }, { label: '已发布', value: 'published' }] }]} hideStatusFilter title="通知公告" updateCode="update"/>);

    expect(await screen.findByText('published')).toBeInTheDocument();
    expect(screen.queryByRole('switch')).not.toBeInTheDocument();
  });

  it('names the record in the delete confirmation', async () => {
    apiMocks.listResourceApi.mockReset();
    apiMocks.listResourceApi.mockResolvedValue([{ id: 9, name: '研发部', enabled: true }]);

    render(<ResourceCrudPage columns={[{ dataIndex: 'name', title: '名称' }]} createCode="create" deleteCode="delete" endpoint="/system/departments" fields={[{ key: 'name', label: '名称', required: true }]} title="部门" updateCode="update"/>);

    fireEvent.click(await screen.findByRole('button', { name: '删除' }));

    // 「确定删除吗？」没说是哪一条：确认框留在了屏幕上，被删的行却已经滚走了。
    expect(await screen.findByText('确定删除「研发部」吗？')).toBeInTheDocument();
  });
});

describe('ResourceCrudPage dateRange reset', () => {
  // Hang-proof: no RangePicker render, dropdown, waitFor, or cell clicks.
  // Notice page uses searchMode=auto, which only stores createdFrom/createdTo;
  // reset empties those maps and resolveSearchDateRangeValue must return null.
  it('clears the range picker value when filter state is reset', () => {
    const applied = resolveSearchDateRangeValue({
      isStagedSearch: false,
      filterKey: 'createdAt',
      fromKey: 'createdFrom',
      toKey: 'createdTo',
      filterValues: {
        createdFrom: dayjs('2026-01-01').startOf('day').toISOString(),
        createdTo: dayjs('2026-01-31').endOf('day').toISOString(),
      },
      searchFilterValues: {},
    });
    expect(applied).not.toBeNull();

    const afterReset = resolveSearchDateRangeValue({
      isStagedSearch: false,
      filterKey: 'createdAt',
      fromKey: 'createdFrom',
      toKey: 'createdTo',
      filterValues: {},
      searchFilterValues: {},
    });
    expect(afterReset).toBeNull();
  });
});

describe('ResourceCrudPage rich text fields', () => {
  afterEach(cleanup);

  it('sanitizes rich text before saving', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      { id: 7, name: '公告', status: 'draft', content: '<p>旧正文</p>' },
    ]);
    apiMocks.updateResourceApi.mockResolvedValue(undefined);

    render(
      <ResourceCrudPage
        columns={[{ dataIndex: 'name', title: '标题' }]}
        createCode="create"
        deleteCode="delete"
        endpoint="/system/notices"
        fields={[
          { key: 'name', label: '标题', required: true },
          { key: 'content', label: '正文', required: true, type: 'rich-text' },
        ]}
        title="通知公告"
        updateCode="update"
      />,
    );

    fireEvent.click(await screen.findByRole('button', { name: '修改' }));
    const editor = await screen.findByRole('textbox', { name: '正文' });
    expect(editor.innerHTML).toBe('<p>旧正文</p>');
    // The editor is ProseMirror-backed: it ignores direct innerHTML writes, so
    // replace the text the way a user would (select all, then paste).
    fireEvent.keyDown(editor, { key: 'a', ctrlKey: true });
    fireEvent.paste(editor, {
      clipboardData: {
        getData: (type: string) =>
          type === 'text/html'
            ? '<p>新<strong>正文</strong></p><img src=x onerror="alert(1)">'
            : '',
      },
    });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() =>
      expect(apiMocks.updateResourceApi).toHaveBeenCalledWith(
        '/system/notices',
        7,
        expect.objectContaining({ content: '<p>新<strong>正文</strong></p>' }),
      ),
    );
  });

  it('rejects formatting-only rich text for a required field', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      { id: 7, name: '公告', status: 'draft', content: '<p>旧正文</p>' },
    ]);
    apiMocks.updateResourceApi.mockClear();

    render(
      <ResourceCrudPage
        columns={[{ dataIndex: 'name', title: '标题' }]}
        createCode="create"
        deleteCode="delete"
        endpoint="/system/notices"
        fields={[
          { key: 'name', label: '标题', required: true },
          { key: 'content', label: '正文', required: true, type: 'rich-text' },
        ]}
        title="通知公告"
        updateCode="update"
      />,
    );

    fireEvent.click(await screen.findByRole('button', { name: '修改' }));
    const editor = await screen.findByRole('textbox', { name: '正文' });
    editor.innerHTML = '<p><br></p>';
    fireEvent.input(editor);
    // TipTap only emits onChange from a ProseMirror transaction. A raw DOM
    // write is picked up by its DOMObserver on the next microtask; without this
    // turn the form still holds the previous body and the save goes through.
    await new Promise((resolve) => setTimeout(resolve, 0));
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    expect(await screen.findByText('请输入正文')).toBeInTheDocument();
    expect(apiMocks.updateResourceApi).not.toHaveBeenCalled();
  });
});

describe('ResourceCrudPage dynamic field type', () => {
  afterEach(cleanup);

  const noticeFields = [
    {
      key: 'scope',
      label: '投放范围',
      type: 'select' as const,
      selectAsDropdown: true,
      required: true,
      options: [
        { label: '指定用户', value: 'user' },
        { label: '指定部门', value: 'department' },
      ],
    },
    {
      key: 'ids',
      label: '投放对象',
      type: 'select' as const,
      mode: 'multiple' as const,
      dependencies: ['scope'],
      typeWhen: (get: (name: string) => unknown) =>
        get('scope') === 'department' ? ('tree-select' as const) : ('select' as const),
      options: [
        { label: '总公司', value: 1 },
        { label: '研发部', value: 2, parentId: 1 },
      ],
    },
  ];

  const renderNotice = (scope: string) =>
    render(
      <ResourceCrudPage
        columns={[{ dataIndex: 'title', title: '标题' }]}
        createCode="create"
        defaultValues={{ scope, ids: [] }}
        deleteCode="delete"
        endpoint="/system/notices"
        fields={noticeFields}
        title="通知公告"
        updateCode="update"
      />,
    );

  it('renders the audience as a flat select for users/roles', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);
    renderNotice('user');

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await screen.findByRole('dialog');

    expect(document.querySelector('.ant-tree-select')).toBeNull();
    expect(document.querySelector('.ant-select-multiple')).not.toBeNull();
  });

  it('renders the audience as a department tree when the scope says so', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);
    renderNotice('department');

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await screen.findByRole('dialog');

    await waitFor(() => expect(document.querySelector('.ant-tree-select')).not.toBeNull());
  });

  it('uses two checkbox states without cascade and shows +N for hidden tags', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);
    render(
      <ResourceCrudPage
        columns={[{ dataIndex: 'title', title: '标题' }]}
        createCode="create"
        defaultValues={{ ids: [] }}
        deleteCode="delete"
        endpoint="/system/notices"
        fields={[
          {
            key: 'ids',
            label: '投放对象',
            type: 'tree-select',
            mode: 'multiple',
            maxTagCount: 1,
            maxTagPlaceholder: (omitted) => `+${omitted.length}`,
            treeCheckStrictly: true,
            options: [
              { label: '总公司', value: 1 },
              { label: '研发部', value: 2, parentId: 1 },
              { label: '产品部', value: 3, parentId: 1 },
            ],
          },
        ]}
        title="通知公告"
        updateCode="update"
      />,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await screen.findByRole('dialog');
    const select = await waitFor(() => {
      const node = document.querySelector('.ant-tree-select');
      expect(node).not.toBeNull();
      return node as HTMLElement;
    });
    expect(screen.queryByText('请选择投放对象')).toBeNull();
    fireEvent.mouseDown(select);
    const checkboxes = () =>
      Array.from(
        document.querySelectorAll<HTMLElement>(
          '.department-tree-select-dropdown .ant-select-tree-checkbox',
        ),
      );
    await waitFor(() => expect(checkboxes()).toHaveLength(3));

    // Checking a parent must not check its children.
    fireEvent.click(checkboxes()[0]);
    await waitFor(() => expect(checkboxes()[0].getAttribute('aria-checked')).toBe('true'));
    expect(checkboxes()[1].getAttribute('aria-checked')).toBe('false');

    // Checking a child must not check the parent either; the second selected
    // tag is folded into a +1 summary.
    fireEvent.click(checkboxes()[1]);
    await waitFor(() => expect(screen.getByText('+1')).toBeInTheDocument());
    expect(checkboxes()[0].getAttribute('aria-checked')).toBe('true');
    expect(checkboxes()[2].getAttribute('aria-checked')).toBe('false');
    expect(checkboxes().every((box) => box.getAttribute('aria-checked') !== 'mixed')).toBe(true);

    // Unchecking the parent leaves the child selected, with no half state.
    fireEvent.click(checkboxes()[0]);
    await waitFor(() => expect(checkboxes()[0].getAttribute('aria-checked')).toBe('false'));
    expect(checkboxes()[1].getAttribute('aria-checked')).toBe('true');
    expect(screen.queryByText('+1')).not.toBeInTheDocument();
  });
});

describe('tree picker compatibility', () => {
  it('keeps a disabled ancestor of an enabled row on create forms', () => {
    const rows = [
      { id: 1, parentId: 0, enabled: false, name: '停用父级' },
      { id: 2, parentId: 1, enabled: true, name: '启用子级' },
    ];
    const visible = selectableTreeRows(rows, []).map(({ row }) => row.id);
    expect(visible).toEqual([1, 2]);
    const tree = buildSelectTree(
      reparentOrphanRows(
        visible.map((id) => ({ id, label: String(id), value: id, parentId: rows.find((row) => row.id === id)!.parentId })),
      ),
    );
    expect(tree).toHaveLength(1);
    expect(tree[0].value).toBe(1);
    expect(tree[0].children?.[0].value).toBe(2);
  });

  it('renders an orphan enabled row at the root instead of dropping it', () => {
    const tree = buildSelectTree(
      reparentOrphanRows([
        { id: 2, label: 'orphan', value: 2, parentId: 99 },
      ]),
    );
    expect(tree).toHaveLength(1);
    expect(tree[0].value).toBe(2);
  });

  it('keeps the remove button on a disabled tag and calls onClose', () => {
    const onClose = vi.fn();
    const { container } = render(
      <div>
        {selectableTagRender({
          label: '专员 · 已停用',
          value: 3,
          disabled: true,
          closable: false,
          isMaxTag: false,
          index: 0,
          onClose,
        })}
      </div>,
    );

    const tag = container.querySelector('.ant-select-selection-item');
    expect(tag?.classList.contains('ant-select-selection-item-disabled')).toBe(true);
    const remove = container.querySelector('.ant-select-selection-item-remove');
    expect(remove).not.toBeNull();
    fireEvent.click(remove as HTMLElement);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('omits the remove button on the +N overflow tag', () => {
    const { container } = render(
      <div>
        {selectableTagRender({
          label: '+ 2 ...',
          value: undefined,
          disabled: false,
          closable: false,
          isMaxTag: true,
          index: 0,
          onClose: undefined as never,
        })}
      </div>,
    );
    expect(container.querySelector('.ant-select-selection-item-remove')).toBeNull();
  });

  it('honours canRemove to pin a disabled value without a remove button', () => {
    const onClose = vi.fn();
    const props = {
      label: '内置管理员 · 已停用',
      value: 5,
      disabled: true,
      closable: false,
      isMaxTag: false,
      index: 0,
      onClose,
    };
    const pinned = render(
      <div>{selectableTagRender(props, (value) => Number(value) !== 5)}</div>,
    );
    expect(pinned.container.querySelector('.ant-select-selection-item-remove')).toBeNull();
    expect(
      pinned.container
        .querySelector('.ant-select-selection-item')
        ?.classList.contains('ant-select-selection-item-disabled'),
    ).toBe(true);
    cleanup();

    // An enabled tag always keeps its × even if canRemove would exclude it.
    const enabled = render(
      <div>
        {selectableTagRender({ ...props, disabled: false }, (value) => Number(value) !== 5)}
      </div>,
    );
    expect(enabled.container.querySelector('.ant-select-selection-item-remove')).not.toBeNull();
  });
});
