import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter, useLocation } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n';
import { HeaderWidgets } from '@/layout/HeaderWidgets';
import { useAccessStore } from '@/stores/access';
import { usePluginsStore } from '@/stores/plugins';
import { defaultPreferences, usePreferencesStore } from '@/stores/preferences';
import { NoticeHeaderBell } from './header-bell';
import { useMessagesStore, type InboxItem } from './messages';

vi.mock('./api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('./api')>();
  return {
    ...actual,
    getMyNoticeApi: vi.fn(async (id: number) => ({
      id,
      readCount: 7,
      isPinned: true,
      creatorName: '创建者',
      publisherName: '发布者',
      createdAt: '2026-11-28T09:00:00Z',
      publishAt: '2026-11-28T09:30:00Z',
      content: '公告正文',
    })),
  };
});

// antd v6 Trigger measures its popup through rc-resize-observer, which jsdom
// does not implement; without the stub the trigger throws before rendering.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
Object.defineProperty(globalThis, 'ResizeObserver', { writable: true, value: ResizeObserverStub });

const inboxFixtures: InboxItem[] = [
  {
    id: 1,
    kind: 'notification',
    title: '通知 A',
    content: '通知正文',
    read: false,
    at: '2026-11-28T10:00:00Z',
  },
  {
    id: 2,
    kind: 'notice',
    title: '公告 A',
    content: '公告正文',
    noticeType: 'announcement',
    priority: 'urgent',
    publisherName: '发布人甲',
    publisherAvatar: 'https://example.com/avatar-a.png',
    read: false,
    at: '2026-11-28T09:00:00Z',
  },
  {
    id: 3,
    kind: 'notice',
    title: '站内通知 B',
    content: '站内通知正文',
    noticeType: 'notification',
    read: true,
    at: '2026-11-28T08:00:00Z',
  },
];

const markRead = vi.fn(async (_item: InboxItem) => undefined);
const originalMarkRead = useMessagesStore.getState().markRead;

function LocationProbe() {
  const location = useLocation();
  return <span data-testid="location">{`${location.pathname}${location.search}`}</span>;
}

function renderBell() {
  return render(
    <MemoryRouter>
      <NoticeHeaderBell />
      <LocationProbe />
    </MemoryRouter>,
  );
}

function renderHeaderWidgets() {
  return render(
    <MemoryRouter>
      <HeaderWidgets onPreferences={() => undefined} onSearch={() => undefined} />
    </MemoryRouter>,
  );
}

describe('NoticeHeaderBell', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('zh-CN');
    markRead.mockClear();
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
    useMessagesStore.setState({
      items: inboxFixtures,
      unread: { notices: 1, notifications: 1, total: 2 },
      marqueeItems: [],
      inboxOpen: false,
      inboxTab: 'notification',
      markRead,
    });
    // The shell only renders notice contributions while the plugin is enabled.
    usePluginsStore.setState({ enabled: ['notice'] });
  });

  afterEach(() => {
    cleanup();
    useMessagesStore.setState({
      items: [],
      unread: { notices: 0, notifications: 0, total: 0 },
      marqueeItems: [],
      inboxOpen: false,
      inboxTab: 'notification',
      markRead: originalMarkRead,
    });
    usePreferencesStore.setState({ preferences: structuredClone(defaultPreferences) });
    useAccessStore.setState({ userInfo: null });
    usePluginsStore.setState({ enabled: [] });
  });

  it('opens notification and announcement details with the messages drawer', async () => {
    renderBell();
    fireEvent.click(screen.getByRole('button', { name: '通知公告' }));

    let inboxDialog = await screen.findByRole('dialog', { name: '通知公告' });
    expect(within(inboxDialog).queryByRole('heading', { name: '通知公告' })).not.toBeInTheDocument();
    expect(within(inboxDialog).getByRole('tab', { name: /^通知/ })).toHaveAttribute('aria-selected', 'true');
    expect(within(inboxDialog).getByRole('tab', { name: /^公告/ })).toHaveAttribute('aria-selected', 'false');
    const notificationTab = within(inboxDialog).getByRole('tab', { name: /^通知/ });
    expect(within(notificationTab).getByText('1')).toBeInTheDocument();
    const announcementTab = within(inboxDialog).getByRole('tab', { name: /^公告/ });
    expect(within(announcementTab).getByText('1')).toBeInTheDocument();
    expect(within(inboxDialog).getByText('站内通知 B')).toBeInTheDocument();

    const notificationRow = within(inboxDialog).getByText('通知 A').closest('.ant-list-item');
    expect(notificationRow).not.toBeNull();
    expect(notificationRow).toHaveClass('notification-item');
    // Redesigned row: publisher + title + publish time, no content snippet.
    expect(within(notificationRow as HTMLElement).getByText('系统')).toBeInTheDocument();
    expect(within(notificationRow as HTMLElement).queryByText('通知正文')).toBeNull();
    expect(notificationRow!.querySelector('.notification-item-avatar .default-avatar-initial')?.textContent).toBe('系');
    expect(notificationRow!.querySelector('.notification-item-avatar img')).toBeNull();
    // Fallback avatar must be a direct child of the Avatar, not wrapped in the
    // scaling `.ant-avatar-string` layer (which shrinks the tinted background
    // down to glyph size and makes it mismatch a real 36px image).
    expect(notificationRow!.querySelector('.notification-item-avatar > .ant-avatar-string')).toBeNull();
    expect(notificationRow!.querySelector('.notification-item-avatar > .default-avatar')).not.toBeNull();
    expect(within(notificationRow as HTMLElement).queryByRole('button', { name: '标为已读' })).toBeNull();
    expect(notificationRow!.querySelector('.notification-item-dot')).not.toBeNull();
    expect(notificationRow!.querySelector('.notification-item-side svg')).toBeNull();

    const readRow = within(inboxDialog).getByText('站内通知 B').closest('.ant-list-item') as HTMLElement;
    expect(readRow.querySelector('.notification-item-read')).not.toBeNull();
    expect(readRow.querySelector('.notification-item-dot')).toBeNull();

    fireEvent.click(notificationRow!);
    expect(markRead).toHaveBeenCalledWith(inboxFixtures[0]);
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '通知公告' })).not.toBeInTheDocument());
    const notificationDrawer = (await screen.findByText('通知正文')).closest('[role="dialog"]') as HTMLElement;
    expect(notificationDrawer).not.toBeNull();
    expect(within(notificationDrawer).getByText('通知详情')).toBeInTheDocument();
    expect(within(notificationDrawer).getByText('通知 A')).toBeInTheDocument();
    expect(within(notificationDrawer).getByText('通知')).toBeInTheDocument();
    expect(within(notificationDrawer).getByText('已发布')).toBeInTheDocument();
    expect(within(notificationDrawer).getByText('创建时间')).toBeInTheDocument();
    expect(markRead).toHaveBeenCalledWith(inboxFixtures[0]);

    fireEvent.click(within(notificationDrawer).getByRole('button', { name: /Close|关闭/ }));
    await waitFor(() => expect(screen.queryByText('通知正文')).toBeNull());

    fireEvent.click(screen.getByRole('button', { name: '通知公告' }));
    inboxDialog = await screen.findByRole('dialog', { name: '通知公告' });
    fireEvent.click(within(inboxDialog).getByRole('tab', { name: /^公告/ }));
    const announcementRow = (await within(inboxDialog).findByText('公告 A')).closest('.ant-list-item') as HTMLElement;
    expect(within(announcementRow).getByText('发布人甲')).toBeInTheDocument();
    expect(announcementRow.querySelector('.notification-item-avatar img')).not.toBeNull();
    fireEvent.click(announcementRow);
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '通知公告' })).not.toBeInTheDocument());
    const announcementDrawer = (await screen.findByText('公告正文')).closest('[role="dialog"]') as HTMLElement;
    expect(announcementDrawer).not.toBeNull();
    expect(within(announcementDrawer).getByText('公告详情')).toBeInTheDocument();
    expect(within(announcementDrawer).getByText('公告 A')).toBeInTheDocument();
    expect(within(announcementDrawer).getByText('公告正文')).toBeInTheDocument();
    expect(within(announcementDrawer).getByText('公告')).toBeInTheDocument();
    expect(within(announcementDrawer).queryByText(/阅读数/)).toBeNull();
    expect(within(announcementDrawer).getByText('置顶')).toBeInTheDocument();
    expect(within(announcementDrawer).getAllByText('创建时间').length).toBe(1);
    expect(within(announcementDrawer).getByText('发布时间')).toBeInTheDocument();
    const creatorRow = within(announcementDrawer).getByText('创建时间').closest('.ant-drawer-body')!;
    expect(creatorRow.textContent).toContain('创建者');
    const publisherRow = within(announcementDrawer).getByText('发布时间').closest('.ant-drawer-body')!;
    expect(publisherRow.textContent).toContain('发布者');
    expect(announcementDrawer.querySelector('.notice-detail-content')).not.toBeNull();
    expect(markRead).toHaveBeenCalledWith(inboxFixtures[1]);
  }, 120000);

  it('shows unread rows as a plain red-dot indicator without a check action', async () => {
    renderBell();
    fireEvent.click(screen.getByRole('button', { name: '通知公告' }));
    const inboxDialog = await screen.findByRole('dialog', { name: '通知公告' });
    const notificationRow = within(inboxDialog).getByText('通知 A').closest('.ant-list-item') as HTMLElement;
    expect(notificationRow).toHaveClass('is-unread');
    expect(notificationRow.querySelector('.notification-item-dot')).not.toBeNull();
    expect(notificationRow.querySelector('.notification-item-side svg')).toBeNull();
    expect(within(notificationRow).queryByRole('button', { name: '标为已读' })).toBeNull();
    expect(markRead).not.toHaveBeenCalled();
  }, 120000);

  it('opens the tab that has unread items', async () => {
    useMessagesStore.setState({
      unread: { notices: 2, notifications: 0, total: 2 },
    });
    renderBell();
    fireEvent.click(screen.getByRole('button', { name: '通知公告' }));

    const inboxDialog = await screen.findByRole('dialog', { name: '通知公告' });
    expect(within(inboxDialog).getByRole('tab', { name: /^通知/ })).toHaveAttribute('aria-selected', 'false');
    expect(within(inboxDialog).getByRole('tab', { name: /^公告/ })).toHaveAttribute('aria-selected', 'true');
  }, 120000);

  it('opens the first tab when no unread items exist', async () => {
    useMessagesStore.setState({
      unread: { notices: 0, notifications: 0, total: 0 },
    });
    renderBell();
    fireEvent.click(screen.getByRole('button', { name: '通知公告' }));

    const inboxDialog = await screen.findByRole('dialog', { name: '通知公告' });
    expect(within(inboxDialog).getByRole('tab', { name: /^通知/ })).toHaveAttribute('aria-selected', 'true');
  }, 120000);

  it('marks the panel empty so the placeholder can be vertically centered', async () => {
    useMessagesStore.setState({
      items: [],
      unread: { notices: 0, notifications: 0, total: 0 },
      marqueeItems: [],
    });
    renderBell();
    fireEvent.click(screen.getByRole('button', { name: '通知公告' }));

    const inboxDialog = await screen.findByRole('dialog', { name: '通知公告' });
    expect(inboxDialog).toHaveClass('is-empty');
    expect(within(inboxDialog).getByText('暂无消息')).toBeInTheDocument();
  }, 120000);

  it('sorts each inbox tab by publish time descending', async () => {
    useMessagesStore.setState({
      items: [
        { id: 1, kind: 'notification', title: '通知 旧', read: true, at: '2026-11-28T08:00:00Z' },
        { id: 2, kind: 'notification', title: '通知 新', read: false, at: '2026-11-28T11:00:00Z' },
        { id: 3, kind: 'notice', title: '公告 旧', noticeType: 'announcement', read: true, at: '2026-11-28T07:00:00Z' },
        { id: 4, kind: 'notice', title: '公告 新', noticeType: 'announcement', read: false, at: '2026-11-28T10:00:00Z' },
      ],
    });
    renderBell();
    fireEvent.click(screen.getByRole('button', { name: '通知公告' }));
    const inboxDialog = await screen.findByRole('dialog', { name: '通知公告' });

    // Inactive tab panes lazy-mount, so assert within the activated panel.
    const expectNewerFirst = (newer: string, older: string) => {
      const newerRow = within(inboxDialog).getByText(newer).closest('.ant-list-item')!;
      const olderRow = within(inboxDialog).getByText(older).closest('.ant-list-item')!;
      expect(newerRow.closest('[role="tabpanel"]')).toBe(olderRow.closest('[role="tabpanel"]'));
      expect(
        Boolean(newerRow.compareDocumentPosition(olderRow) & Node.DOCUMENT_POSITION_FOLLOWING),
      ).toBe(true);
    };

    fireEvent.click(within(inboxDialog).getByRole('tab', { name: /^通知/ }));
    await within(inboxDialog).findByText('通知 新');
    expectNewerFirst('通知 新', '通知 旧');

    fireEvent.click(within(inboxDialog).getByRole('tab', { name: /^公告/ }));
    await within(inboxDialog).findByText('公告 新');
    expectNewerFirst('公告 新', '公告 旧');
  }, 120000);

  it('opens the matching messages page from the all link and closes the panel', async () => {
    renderBell();
    fireEvent.click(screen.getByRole('button', { name: '通知公告' }));

    let inboxDialog = await screen.findByRole('dialog', { name: '通知公告' });
    const allLink = within(inboxDialog).getByRole('button', { name: '全部' });
    expect(allLink.closest('.ant-tabs-extra-content')).not.toBeNull();

    fireEvent.click(allLink);
    await waitFor(() => expect(screen.queryByRole('dialog', { name: '通知公告' })).not.toBeInTheDocument());
    expect(screen.getByTestId('location')).toHaveTextContent('/messages/mine?tab=notification');

    fireEvent.click(screen.getByRole('button', { name: '通知公告' }));
    inboxDialog = await screen.findByRole('dialog', { name: '通知公告' });
    fireEvent.click(within(inboxDialog).getByRole('tab', { name: /^公告/ }));
    fireEvent.click(within(inboxDialog).getByRole('button', { name: '全部' }));

    await waitFor(() => expect(screen.queryByRole('dialog', { name: '通知公告' })).not.toBeInTheDocument());
    expect(screen.getByTestId('location')).toHaveTextContent('/messages/mine?tab=notice');
  }, 120000);

  it('renders rich text details with sanitized markup', async () => {
    useMessagesStore.setState({
      items: [
        {
          id: 8,
          kind: 'notification',
          title: '富文本通知',
          content: '<p>安全<strong>正文</strong></p><img src=x onerror="alert(1)">',
          read: true,
          at: '2026-11-28T12:00:00Z',
        },
      ],
    });
    renderBell();
    fireEvent.click(screen.getByRole('button', { name: '通知公告' }));
    const inboxDialog = await screen.findByRole('dialog', { name: '通知公告' });
    fireEvent.click(within(inboxDialog).getByText('富文本通知'));

    const content = await screen.findByText('正文');
    const dialog = content.closest('[role="dialog"]') as HTMLElement;
    expect(content.tagName).toBe('STRONG');
    expect(dialog.querySelector('img')).toBeNull();
  }, 120000);

  it('opens the panel from the user-dropdown placement through the core header', async () => {
    const preferences = structuredClone(defaultPreferences);
    preferences.widget.notificationButtonPosition = 'user-dropdown';
    usePreferencesStore.setState({ preferences });
    useMessagesStore.setState({
      unread: { notices: 3, notifications: 0, total: 3 },
    });
    renderHeaderWidgets();

    // The bell button must not be rendered in the header when the widget is
    // placed in the user dropdown.
    expect(document.querySelector('.widget-notification-trigger')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: '管理员' }));
    const notificationEntry = await screen.findByText('通知公告');
    expect(screen.queryByText('我的消息')).toBeNull();
    expect(screen.getByText('个人中心')).toBeInTheDocument();

    fireEvent.click(notificationEntry);
    const inboxDialog = await screen.findByRole('dialog', { name: '通知公告' });
    expect(within(inboxDialog).getByRole('tab', { name: /^公告/ })).toHaveAttribute('aria-selected', 'true');
  }, 120000);
});
