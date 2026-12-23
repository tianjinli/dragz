import { Avatar, Badge, Button, Empty, List, Modal, Tabs } from 'antd';
import { Bell, CheckCircle2 } from 'lucide-react';
import { useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { DefaultAvatar } from '@/components/DefaultAvatar';
import { TableEllipsisTip } from '@/components/TableEllipsisTip';
import { TippedPopover } from '@/components/TippedPopover';
import { usePreferencesStore } from '@/stores/preferences';
import { formatDateTime } from '@/utils/format-time';
import { getMyNoticeApi, type ResourceRecord } from './api';
import { useMessagesStore, type InboxItem, type InboxTab } from './messages';
import { NoticeDetailDrawer } from './notice-detail-drawer';
import { normalizeNoticeType } from './notice-utils';

/**
 * Header notification bell and inbox panel.
 *
 * Contributed to the core header through the plugin UI registry: the core
 * header keeps widget ordering and placement, and renders this component for
 * the `notification` widget key. Placement still follows the core widget
 * preference:
 *   - `header`        → bell button with the panel as a popover
 *   - `user-dropdown` → the core user menu entry calls
 *                       widgetActions.notification → store.openInbox(), and
 *                       this component renders the panel as a modal
 *
 * When the notice plugin is disabled on the server (or removed from the build)
 * the registry exposes no bell, so the core renders nothing and never calls
 * the 404ing notice endpoints.
 */
export function NoticeHeaderBell() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const prefs = usePreferencesStore((state) => state.preferences);
  const inboxItems = useMessagesStore((state) => state.items);
  const unread = useMessagesStore((state) => state.unread);
  const markRead = useMessagesStore((state) => state.markRead);
  const inboxOpen = useMessagesStore((state) => state.inboxOpen);
  const inboxTab = useMessagesStore((state) => state.inboxTab);
  const openInbox = useMessagesStore((state) => state.openInbox);
  const closeInbox = useMessagesStore((state) => state.closeInbox);
  const setInboxTab = useMessagesStore((state) => state.setInboxTab);
  // Horizontal nudge so the panel's right edge lines up with the avatar's.
  const [inboxOffsetX, setInboxOffsetX] = useState(0);
  const [selectedInboxItem, setSelectedInboxItem] = useState<InboxItem | null>(null);
  const [inboxDetail, setInboxDetail] = useState<ResourceRecord | null>(null);
  const detailRequestId = useRef(0);

  const inHeader =
    prefs.widget.notification && prefs.widget.notificationButtonPosition === 'header';

  const isNotificationItem = (item: InboxItem) =>
    item.kind === 'notification' || normalizeNoticeType(item.noticeType) === 'notification';
  // Publish time descending inside each tab, independent of how the merged
  // store buffer happened to be assembled (refresh sort, live prepend, …).
  const sortByPublishDesc = (items: InboxItem[]) =>
    [...items].sort((a, b) => String(b.at).localeCompare(String(a.at)));
  const notificationItems = sortByPublishDesc(inboxItems.filter(isNotificationItem));
  const announcementItems = sortByPublishDesc(inboxItems.filter((item) => !isNotificationItem(item)));

  const openInboxItem = (item: InboxItem) => {
    closeInbox();
    setSelectedInboxItem(item);
    setInboxDetail(null);
    if (!item.read) void markRead(item);
    // Notice rows only carry a subset of fields; fetch the full record for
    // read count / publisher. Ignore stale replies when another row is opened.
    if (!isNotificationItem(item)) {
      const requestId = ++detailRequestId.current;
      void getMyNoticeApi(item.id)
        .then((detail) => {
          if (requestId === detailRequestId.current) setInboxDetail(detail);
        })
        .catch(() => {
          if (requestId === detailRequestId.current) setInboxDetail(item.raw ?? null);
        });
    } else {
      detailRequestId.current += 1;
    }
  };
  const viewAllInbox = () => {
    closeInbox();
    // 附带时间戳，保证页签已打开时重复点击「全部」也能触发类型筛选重载
    navigate(
      `/messages/mine?tab=${inboxTab === 'notification' ? 'notification' : 'notice'}&v=${Date.now()}`,
    );
  };
  const renderInboxList = (items: InboxItem[]) => (
    <List
      className="notification-list"
      dataSource={items}
      locale={{
        emptyText: (
          <Empty
            image={Empty.PRESENTED_IMAGE_SIMPLE}
            description={t('pages.notice.notificationEmpty')}
          />
        ),
      }}
      renderItem={(item) => {
        const isNotification = isNotificationItem(item);
        // Notifications are system-generated and have no publisher; notices
        // carry the admin who published them.
        const publisherName =
          item.publisherName ||
          (isNotification ? t('pages.notice.noticeType.system') : t('pages.notice.inboxNotices'));
        return (
          <List.Item
            className={[
              'notification-item',
              item.read ? undefined : 'is-unread',
            ]
              .filter(Boolean)
              .join(' ')}
            key={`${item.kind}:${item.id}`}
            onClick={() => openInboxItem(item)}
            style={{ width: '100%' }}
          >
            <Avatar
              className={`notification-item-avatar is-${isNotification ? 'notification' : 'announcement'}`}
              icon={<DefaultAvatar name={publisherName} />}
              src={item.publisherAvatar || undefined}
            />
            <div className="notification-item-body">
              <div className="notification-item-row notification-item-publisher-row">
                <TableEllipsisTip className="notification-item-publisher" title={publisherName}>
                  {publisherName}
                </TableEllipsisTip>
              </div>
              <div className="notification-item-row notification-item-title-row">
                <TableEllipsisTip className="notification-item-title" title={item.title}>
                  {item.title}
                </TableEllipsisTip>
              </div>
              <div className="notification-item-time">{formatDateTime(item.at)}</div>
            </div>
            <div className="notification-item-side">
              {!item.read ? <span aria-hidden className="notification-item-dot" /> : null}
              {item.read ? (
                <span aria-hidden className="notification-item-read" title={t('pages.notice.read')}>
                  <CheckCircle2 size={15} strokeWidth={2} />
                </span>
              ) : null}
            </div>
          </List.Item>
        );
      }}
      style={{ width: '100%' }}
    />
  );
  const renderInboxPanel = (inModal = false) => (
    <div
      aria-label={t('pages.notice.notificationCenter')}
      className={`notification-popover${inModal ? ' is-modal' : ''}${
        (inboxTab === 'notification' ? notificationItems : announcementItems).length === 0
          ? ' is-empty'
          : ''
      }`}
      role="dialog"
    >
      <Tabs
        activeKey={inboxTab}
        items={[
          {
            key: 'notification',
            label: (
              <span className="notification-tab-label">
                {t('pages.notice.inboxNotifications')}
                <Badge
                  className="notification-tab-badge"
                  count={unread.notifications}
                  overflowCount={99}
                  size="small"
                />
              </span>
            ),
            children: renderInboxList(notificationItems),
          },
          {
            key: 'announcement',
            label: (
              <span className="notification-tab-label">
                {t('pages.notice.inboxNotices')}
                <Badge
                  className="notification-tab-badge"
                  count={unread.notices}
                  overflowCount={99}
                  size="small"
                />
              </span>
            ),
            children: renderInboxList(announcementItems),
          },
        ]}
        onChange={(key) => setInboxTab(key as InboxTab)}
        tabBarExtraContent={
          <button
            className="notification-view-all"
            onClick={viewAllInbox}
            type="button"
          >
            {t('pages.notice.inboxAll')}
          </button>
        }
      />
    </div>
  );

  const selectedInboxDetail = useMemo<ResourceRecord | null>(() => {
    if (!selectedInboxItem) return null;
    const detailIsNotification = isNotificationItem(selectedInboxItem);
    return {
      ...(inboxDetail ?? selectedInboxItem.raw),
      id: selectedInboxItem.id,
      title: inboxDetail?.title ?? selectedInboxItem.title,
      content: inboxDetail?.content ?? selectedInboxItem.content,
      noticeType: detailIsNotification
        ? 'notification'
        : inboxDetail?.noticeType ?? selectedInboxItem.noticeType,
      priority: inboxDetail?.priority ?? selectedInboxItem.priority,
      status: inboxDetail?.status ?? selectedInboxItem.raw?.status ?? 'published',
      createdAt:
        inboxDetail?.createdAt ?? selectedInboxItem.raw?.createdAt ?? selectedInboxItem.at,
    };
  }, [inboxDetail, selectedInboxItem]);

  return (
    <>
      {inHeader ? (
        <TippedPopover
          alignOffset={inboxOffsetX}
          onOpenChange={(next) => {
            if (next) openInbox();
            else closeInbox();
            if (next) {
              const avatar = document.querySelector('.user-avatar-trigger');
              const bell = document.querySelector('.widget-notification-trigger');
              if (avatar && bell) {
                setInboxOffsetX(
                  Math.round(
                    avatar.getBoundingClientRect().right -
                      bell.getBoundingClientRect().right,
                  ),
                );
              }
            }
          }}
          open={inboxOpen}
          popup={renderInboxPanel()}
          rootClassName="notification-dropdown-overlay"
          title={t('pages.notice.notificationCenter')}
        >
          <span className="widget-notification-trigger">
            <Badge count={unread.total} size="small" overflowCount={99}>
              <Button
                aria-label={t('pages.notice.notificationCenter')}
                className="widget-notification"
                icon={<Bell />}
                type="text"
              />
            </Badge>
          </span>
        </TippedPopover>
      ) : null}
      <Modal
        destroyOnHidden
        footer={null}
        onCancel={closeInbox}
        open={inboxOpen && !inHeader}
        title={null}
        width={420}
      >
        {renderInboxPanel(true)}
      </Modal>
      <NoticeDetailDrawer
        detail={selectedInboxDetail}
        onClose={() => {
          detailRequestId.current += 1;
          setSelectedInboxItem(null);
          setInboxDetail(null);
        }}
        open={!!selectedInboxDetail}
      />
    </>
  );
}
