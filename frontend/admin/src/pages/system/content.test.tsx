import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  deleteFileApi: vi.fn(),
  downloadFileApi: vi.fn(),
  getFileDetailApi: vi.fn(),
  listFilesApi: vi.fn(),
  uploadFileApi: vi.fn(),
  uploadFileByUrlApi: vi.fn(),
  reload: vi.fn(),
  crudProps: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  deleteFileApi: apiMocks.deleteFileApi,
  downloadFileApi: apiMocks.downloadFileApi,
  getFileDetailApi: apiMocks.getFileDetailApi,
  getMyNoticeApi: vi.fn(),
  listDepartmentsApi: vi.fn(),
  listFilesApi: apiMocks.listFilesApi,
  listMyNoticesApi: vi.fn(),
  listMyNotificationsApi: vi.fn(),
  listRolesApi: vi.fn(),
  listNoticeTargetsApi: vi.fn(async () => ({ items: [] })),
  listUsersApi: vi.fn(),
  markNoticeReadApi: vi.fn(),
  markNotificationReadApi: vi.fn(),
  publishNoticeApi: vi.fn(),
  revokeNoticeApi: vi.fn(),
  storageFileContentUrl: (id: number) => `/api/system/files/${id}/content`,
  toAbsoluteHttpUrl: (path: string) => path,
  uploadFileApi: apiMocks.uploadFileApi,
  uploadFileByUrlApi: apiMocks.uploadFileByUrlApi,
}));

vi.mock('@/components/ResourceCrudPage', () => ({
  ResourceCrudPage: (props: unknown) => {
    apiMocks.crudProps(props);
    return null;
  },
}));

vi.mock('@/components/DataTablePage', () => ({
  DataTablePage: ({
    title,
    loadData,
    actions = [],
    extra,
    selectionActions,
  }: {
    title: string;
    loadData: (query: { keyword: string; page: number; pageSize: number }) => unknown;
    actions?: Array<{ label: string; confirmName?: (row: { id: number; originalName: string }) => string; onClick: (row: { id: number; originalName: string }, reload: () => Promise<void>) => unknown }>;
    extra?: React.ReactNode;
    selectionActions?: (selection: { selectedKeys: number[]; clear: () => void }) => React.ReactNode;
  }) => {
    void loadData({ keyword: '', page: 1, pageSize: 20, filters: {} } as never);
    const row = { id: 9, originalName: 'photo.png' };
    return (
      <div>
        <h1>{title}</h1>
        <div>{selectionActions?.({ selectedKeys: [], clear: vi.fn() })}</div>
        <div>{extra}</div>
        {actions.map((action) => (
          <button key={action.label} data-confirm-name={action.confirmName?.(row)} onClick={() => void action.onClick(row, apiMocks.reload)}>
            {action.label}
          </button>
        ))}
      </div>
    );
  },
}));

import { FilePage, NoticePage } from './content';
import { NoticeDetailTable } from '@/components/NoticeDetailDrawer';
import { useSystemConfigStore } from '@/stores/system-config';

type NoticeRowAction = {
  label: string;
  disabled?: (row: Record<string, unknown>) => boolean;
};
function noticeActions(): NoticeRowAction[] {
  const props = apiMocks.crudProps.mock.lastCall?.[0] as
    | { rowActions?: NoticeRowAction[] }
    | undefined;
  return props?.rowActions ?? [];
}
function noticeFields(): Array<{ key: string; minFromNowMinutes?: number }> {
  const props = apiMocks.crudProps.mock.lastCall?.[0] as
    | { fields?: Array<{ key: string; minFromNowMinutes?: number }> }
    | undefined;
  return props?.fields ?? [];
}

describe('NoticeDetailTable', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  const baseDetail = {
    id: 12,
    title: '【演示】平台 v3.1 更新公告',
    noticeType: 'announcement',
    status: 'published',
    priority: 'normal',
    targetType: 'all',
    isPinned: true,
    publishAt: '2026-10-25T09:00:00+08:00',
    creatorName: '超级管理员',
    updaterName: '超级管理员',
    readCount: 3,
    createdAt: '2026-10-24T23:23:44+08:00',
    updatedAt: '2026-10-26T23:30:42+08:00',
    content: '<p>本次更新优化了移动端体验、代码生成与运维控制台，欢迎体验。</p>',
  };

  it('renders title on its own row, time left of people, pinned with priority, and no read/target fields', () => {
    render(<NoticeDetailTable detail={baseDetail} targetNames={[]} statusLabel="已发布" statusColor="green" />);

    for (const label of ['标题', '类型', '状态', '优先级', '投放范围', '发布时间', '发布人', '创建人', '更新人', '创建时间', '更新时间', '内容']) {
      expect(screen.getByText(label)).toBeInTheDocument();
    }
    expect(screen.queryByText('投放对象')).not.toBeInTheDocument();
    expect(screen.queryByText('阅读数')).not.toBeInTheDocument();
    expect(screen.getByText('【演示】平台 v3.1 更新公告')).toBeInTheDocument();
    expect(screen.getByText('公告')).toBeInTheDocument();
    expect(screen.getByText('已发布')).toBeInTheDocument();
    expect(screen.getByText('置顶')).toBeInTheDocument();
    expect(screen.getAllByText('超级管理员').length).toBeGreaterThan(0);

    const titleLabel = screen.getByText('标题');
    const titleRow = titleLabel.parentElement;
    expect(titleRow?.children.length).toBe(2);
    expect(titleRow?.textContent).toContain('【演示】平台 v3.1 更新公告');
    expect(titleRow?.textContent).not.toMatch(/类型/);

    const createdAtLabel = screen.getByText('创建时间');
    const creatorRow = createdAtLabel.parentElement;
    expect(creatorRow?.textContent).toMatch(/创建时间.*创建人/);

    const updatedAtLabel = screen.getByText('更新时间');
    const updaterRow = updatedAtLabel.parentElement;
    expect(updaterRow?.textContent).toMatch(/更新时间.*更新人/);

    // 已发布才有发布信息；草稿/撤回字段空值不占行
    expect(screen.queryByText('撤回时间')).not.toBeInTheDocument();
    expect(screen.queryByText('定时时间')).not.toBeInTheDocument();
    // 不展示内部技术 ID
    expect(screen.queryByText('ID')).not.toBeInTheDocument();
    // 内容单元格是滚动容器
    const contentLabel = screen.getByText('内容');
    const scrollCell = contentLabel.parentElement?.querySelector('.notice-detail-content');
    expect(scrollCell).toBeTruthy();
  });

  it('keeps target names off the table and only attaches them when present', () => {
    const { rerender } = render(
      <NoticeDetailTable
        detail={{ ...baseDetail, targetType: 'user' }}
        targetNames={[]}
        statusLabel="已发布"
        statusColor="green"
      />,
    );

    expect(screen.queryByText('投放对象')).not.toBeInTheDocument();
    expect(screen.queryByText('张三、李四')).not.toBeInTheDocument();

    rerender(
      <NoticeDetailTable
        detail={{ ...baseDetail, targetType: 'user' }}
        targetNames={['张三', '李四']}
        statusLabel="已发布"
        statusColor="green"
      />,
    );

    expect(screen.queryByText('投放对象')).not.toBeInTheDocument();
    expect(screen.queryByText('张三、李四')).not.toBeInTheDocument();
    expect(screen.getByText('投放范围')).toBeInTheDocument();
  });

  it('shows revoke info only for revoked notices', () => {
    render(
      <NoticeDetailTable
        detail={{
          ...baseDetail,
          status: 'revoked',
          revokedAt: '2026-10-27T10:00:00+08:00',
          revokerName: '撤销员',
        }}
        targetNames={[]}
        statusLabel="已撤回"
        statusColor="red"
      />,
    );

    expect(screen.getByText('撤回时间')).toBeInTheDocument();
    expect(screen.getByText('撤回人')).toBeInTheDocument();
    expect(screen.getByText('撤销员')).toBeInTheDocument();
  });
});

describe('FilePage', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  const emptyList = () => {
    apiMocks.listFilesApi.mockResolvedValue({ items: [], total: 0 });
  };

  it('lists files without any recycle-bin entry and without recycled param', async () => {
    emptyList();

    render(
      <StrictMode>
        <FilePage />
      </StrictMode>,
    );

    expect(screen.getByText('文件管理')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /回收站/ })).not.toBeInTheDocument();
    expect(apiMocks.listFilesApi).toHaveBeenCalledWith(
      expect.objectContaining({ page: 1, pageSize: 20 }),
    );
    expect(apiMocks.listFilesApi.mock.calls[0]?.[0]).not.toHaveProperty('recycled');
  });

  it('deletes a row permanently and reports 已删除', async () => {
    emptyList();
    apiMocks.deleteFileApi.mockResolvedValue(undefined);

    render(
      <StrictMode>
        <FilePage />
      </StrictMode>,
    );

    expect(screen.getByRole('button', { name: '删除' })).toHaveAttribute(
      'data-confirm-name',
      'photo.png',
    );

    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(apiMocks.deleteFileApi).toHaveBeenCalledWith(9));
    await waitFor(() =>
      expect(screen.getByText('已删除')).toBeInTheDocument(),
    );
  });

  it('opens the drag-and-drop upload modal instead of the file picker', async () => {
    emptyList();

    render(
      <StrictMode>
        <FilePage />
      </StrictMode>,
    );

    fireEvent.click(screen.getByRole('button', { name: /上传文件/ }));
    await waitFor(() =>
      expect(
        screen.getByText('拖拽文件到此处，或点击选择文件'),
      ).toBeInTheDocument(),
    );
  });

  it('renders a disabled batch-delete button until rows are selected', () => {
    emptyList();

    render(
      <StrictMode>
        <FilePage />
      </StrictMode>,
    );

    expect(screen.getByRole('button', { name: '批量删除' })).toBeDisabled();
  });
});

describe('NoticePage revoke action', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-06T08:00:00Z'));
    useSystemConfigStore.setState({
      values: { 'notice.revokeWindowMinutes': '5' },
    });
  });

  afterEach(() => {
    vi.useRealTimers();
    useSystemConfigStore.setState({ values: {} });
  });

  it('matches the backend rule: publish time only needs to be after now', () => {
    render(<NoticePage />);
    expect(noticeFields().find((field) => field.key === 'publishAt')?.minFromNowMinutes).toBe(0);
  });

  it('greys out revoke once the window expires without a manual refresh', () => {
    render(<NoticePage />);
    const revoke = noticeActions().find((action) => action.label === '撤回');
    expect(revoke?.disabled).toBeTypeOf('function');

    const row = {
      id: 12,
      status: 'published',
      publishAt: new Date(Date.now() - 4 * 60_000).toISOString(),
    };
    expect(revoke!.disabled!(row)).toBe(false);

    // Two minutes later the 5-minute window is over; the page's own clock
    // tick must flip the button without reloading the list.
    act(() => {
      vi.advanceTimersByTime(120_000);
    });
    const refreshed = noticeActions().find((action) => action.label === '撤回');
    expect(refreshed!.disabled!(row)).toBe(true);
  });
});
