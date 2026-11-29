import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  getMyNoticeApi: vi.fn(),
  listMyNoticesApi: vi.fn(async () => ({ items: [], total: 0 })),
  listMyNotificationsApi: vi.fn(async () => ({ items: [], total: 0 })),
  markNoticeReadApi: vi.fn(async () => undefined),
  markNotificationReadApi: vi.fn(async () => undefined),
  refresh: vi.fn(async () => undefined),
  reload: vi.fn(async () => undefined),
}));

vi.mock('@/api/system', () => ({
  getMyNoticeApi: mocks.getMyNoticeApi,
  listMyNoticesApi: mocks.listMyNoticesApi,
  listMyNotificationsApi: mocks.listMyNotificationsApi,
  markNoticeReadApi: mocks.markNoticeReadApi,
  markNotificationReadApi: mocks.markNotificationReadApi,
  listUsersApi: vi.fn(async () => ({ items: [], total: 0 })),
  listDepartmentsApi: vi.fn(async () => []),
  listRolesApi: vi.fn(async () => []),
}));

vi.mock('@/stores/messages', () => ({
  useMessagesStore: (selector: (state: { refresh: () => Promise<void> }) => unknown) =>
    selector({ refresh: mocks.refresh }),
}));

vi.mock('@/components/ResourceCrudPage', () => ({ ResourceCrudPage: () => null }));

vi.mock('@/components/DataTablePage', () => ({
  DataTablePage: ({
    actions = [],
    columns = [],
    extra,
  }: {
    extra?: React.ReactNode;
    columns?: Array<{ title?: string; dataIndex?: string }>;
    actions?: Array<{
      label: string;
      onClick: (row: Record<string, unknown>, reload: () => Promise<void>) => unknown;
    }>;
  }) => {
    const rows = [
      {
        id: 1,
        title: '系统通知',
        content: '<p>通知正文</p>',
        createdAt: '2026-11-28T09:00:00+08:00',
        read: false,
        _kind: 'notification',
        _source: 'inbox',
      },
      {
        id: 2,
        title: '平台公告',
        noticeType: 'announcement',
        read: true,
        _kind: 'announcement',
        _source: 'notice',
      },
    ];
    void mocks.listMyNoticesApi({ page: 1, pageSize: 50, keyword: '' });
    void mocks.listMyNotificationsApi({ page: 1, pageSize: 50, keyword: '' });
    return (
      <div>
        <div data-testid="my-messages-columns">
          {columns.map((column) => (
            <span key={String(column.dataIndex ?? column.title)}>{column.title}</span>
          ))}
        </div>
        <div>{extra}</div>
        {rows.map((row) =>
          actions.map((action) => (
            <button
              key={`${action.label}-${row.id}`}
              onClick={() => void action.onClick(row, mocks.reload)}
              type="button"
            >
              {action.label} {row.id}
            </button>
          )),
        )}
      </div>
    );
  },
}));

import { MyMessagesPage } from './content';

describe('MyMessagesPage', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('lists publish/read columns without content and opens the notice detail table drawer', async () => {
    mocks.getMyNoticeApi.mockResolvedValue({
      id: 2,
      title: '平台公告',
      noticeType: 'announcement',
      content: '<p>公告正文</p>',
      status: 'published',
      priority: 'normal',
      targetType: 'all',
      readCount: 7,
      isPinned: true,
      creatorName: '创建者',
      publisherName: '发布者',
      createdAt: '2026-11-28T09:00:00+08:00',
      publishAt: '2026-11-28T09:30:00+08:00',
      updatedAt: '2026-11-28T09:40:00+08:00',
    });

    const { container } = render(
      <MemoryRouter>
        <MyMessagesPage />
      </MemoryRouter>,
    );

    const columnLabels = within(screen.getByTestId('my-messages-columns'))
      .getAllByText(/.+/)
      .map((node) => node.textContent);
    expect(columnLabels).toEqual([
      '标题',
      '类型',
      '优先级',
      '状态',
      '发布时间',
      '发布人',
      '阅读时间',
    ]);
    expect(columnLabels).not.toContain('内容');

    const positions = ['全部', '通知', '公告'].map((label) => [
      label,
      container.textContent?.indexOf(label) ?? -1,
    ]);
    expect(positions.every(([, position]) => position >= 0)).toBe(true);
    expect(positions).toEqual(
      [...positions].sort((a, b) => Number(a[1]) - Number(b[1])),
    );

    fireEvent.click(screen.getByRole('button', { name: '查看 1' }));
    await waitFor(() => expect(mocks.markNotificationReadApi).toHaveBeenCalledWith(1));
    const notificationDrawer = await screen.findByRole('dialog', { name: '通知详情' });
    expect(within(notificationDrawer).getByText('通知正文')).toBeInTheDocument();
    expect(notificationDrawer.querySelector('.notice-detail-content')).not.toBeNull();
    expect(within(notificationDrawer).getByText('已发布')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '查看 2' }));
    await waitFor(() => expect(mocks.getMyNoticeApi).toHaveBeenCalledWith(2));
    const noticeDrawer = await screen.findByRole('dialog', { name: '公告详情' });
    expect(within(noticeDrawer).getByText('公告正文')).toBeInTheDocument();
    expect(within(noticeDrawer).getByText('置顶')).toBeInTheDocument();
    expect(within(noticeDrawer).getByText('已发布')).toBeInTheDocument();
    expect(within(noticeDrawer).getAllByText('创建者').length).toBeGreaterThan(0);
    expect(within(noticeDrawer).getByText('发布者')).toBeInTheDocument();
    expect(noticeDrawer.querySelector('.notice-detail-content')).not.toBeNull();
    expect(noticeDrawer.querySelector('.inbox-detail-content')).toBeNull();
  }, 120000);
});
