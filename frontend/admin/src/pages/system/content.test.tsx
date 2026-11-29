import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  downloadFileApi: vi.fn(),
  getFileDetailApi: vi.fn(),
  listFilesApi: vi.fn(),
  purgeFileApi: vi.fn(),
  recycleFileApi: vi.fn(),
  reload: vi.fn(),
  restoreFileApi: vi.fn(),
  uploadFileApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  downloadFileApi: apiMocks.downloadFileApi,
  getFileDetailApi: apiMocks.getFileDetailApi,
  getMyNoticeApi: vi.fn(),
  listDepartmentsApi: vi.fn(),
  listFilesApi: apiMocks.listFilesApi,
  listMyNoticesApi: vi.fn(),
  listMyNotificationsApi: vi.fn(),
  listRolesApi: vi.fn(),
  listUsersApi: vi.fn(),
  markNoticeReadApi: vi.fn(),
  markNotificationReadApi: vi.fn(),
  publishNoticeApi: vi.fn(),
  purgeFileApi: apiMocks.purgeFileApi,
  recycleFileApi: apiMocks.recycleFileApi,
  restoreFileApi: apiMocks.restoreFileApi,
  revokeNoticeApi: vi.fn(),
  uploadFileApi: apiMocks.uploadFileApi,
}));

vi.mock('@/components/ResourceCrudPage', () => ({ ResourceCrudPage: () => null }));

vi.mock('@/components/DataTablePage', () => ({
  DataTablePage: ({
    title,
    loadData,
    actions = [],
    extra,
  }: {
    title: string;
    loadData: (query: { keyword: string; page: number; pageSize: number }) => unknown;
    actions?: Array<{ label: string; onClick: (row: { id: number; originalName: string }, reload: () => Promise<void>) => unknown }>;
    extra?: React.ReactNode;
  }) => {
    void loadData({ keyword: '', page: 1, pageSize: 20, filters: {} } as never);
    const row = { id: 9, originalName: 'photo.png' };
    return (
      <div>
        <h1>{title}</h1>
        <div>{extra}</div>
        {actions.map((action) => (
          <button key={action.label} onClick={() => void action.onClick(row, apiMocks.reload)}>
            {action.label}
          </button>
        ))}
      </div>
    );
  },
}));

import { FilePage, FileRecyclePage, FileReferencesPage } from './content';
import { NoticeDetailTable } from '@/components/NoticeDetailDrawer';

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

  it('lists non-recycled files, offers upload and wires row actions', async () => {
    apiMocks.listFilesApi.mockResolvedValue({ items: [], total: 0 });
    apiMocks.downloadFileApi.mockResolvedValue(undefined);
    apiMocks.recycleFileApi.mockResolvedValue(undefined);

    render(
      <StrictMode>
        <FilePage />
      </StrictMode>,
    );

    expect(screen.getByText('文件管理')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /上传文件/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /回收站/ })).toBeInTheDocument();
    expect(apiMocks.listFilesApi).toHaveBeenCalledWith(
      expect.objectContaining({ recycled: false, page: 1, pageSize: 20 }),
    );

    fireEvent.click(screen.getByRole('button', { name: '下载' }));
    await waitFor(() =>
      expect(apiMocks.downloadFileApi).toHaveBeenCalledWith(9, 'photo.png'),
    );

    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    await waitFor(() => expect(apiMocks.recycleFileApi).toHaveBeenCalledWith(9));
    await waitFor(() => expect(apiMocks.reload).toHaveBeenCalled());
  });
});

describe('FileRecyclePage', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('lists only recycled files and restores or purges them', async () => {
    apiMocks.listFilesApi.mockResolvedValue({ items: [], total: 0 });
    apiMocks.restoreFileApi.mockResolvedValue(undefined);
    apiMocks.purgeFileApi.mockResolvedValue(undefined);

    render(
      <StrictMode>
        <FileRecyclePage />
      </StrictMode>,
    );

    expect(screen.getByText('文件回收站')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /上传文件/ })).not.toBeInTheDocument();
    expect(apiMocks.listFilesApi).toHaveBeenCalledWith(
      expect.objectContaining({ recycled: true }),
    );

    fireEvent.click(screen.getByRole('button', { name: '恢复' }));
    await waitFor(() => expect(apiMocks.restoreFileApi).toHaveBeenCalledWith(9));
    await waitFor(() => expect(apiMocks.reload).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByRole('button', { name: '彻底删除' }));
    await waitFor(() => expect(apiMocks.purgeFileApi).toHaveBeenCalledWith(9));
    await waitFor(() => expect(apiMocks.reload).toHaveBeenCalledTimes(2));
  });
});

describe('FileReferencesPage', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('lists ready files and shows references from the detail endpoint', async () => {
    apiMocks.listFilesApi.mockResolvedValue({ items: [], total: 0 });
    apiMocks.getFileDetailApi.mockResolvedValue({
      file: { id: 9, originalName: 'photo.png' },
      references: [
        { id: 1, businessType: 'order', businessId: '1001', fieldName: 'attachments' },
      ],
    });

    render(
      <StrictMode>
        <FileReferencesPage />
      </StrictMode>,
    );

    expect(apiMocks.listFilesApi).toHaveBeenCalledWith(
      expect.objectContaining({ status: 'ready' }),
    );

    fireEvent.click(screen.getByRole('button', { name: '查看引用' }));
    await waitFor(() => expect(apiMocks.getFileDetailApi).toHaveBeenCalledWith(9));
    expect(await screen.findByText('order')).toBeInTheDocument();
  });
});
