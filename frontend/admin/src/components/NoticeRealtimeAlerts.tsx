import { Button, Tooltip } from 'antd';
import { Bell, Megaphone, X } from 'lucide-react';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { getMyNoticeApi, type ResourceRecord } from '@/api/system';
import { InboxDetailDrawer } from '@/components/InboxDetailDrawer';
import { NoticePriorityTag } from '@/components/NoticePriorityTag';
import { useMessagesStore, type InboxItem } from '@/stores/messages';
import { normalizeNoticeType } from '@/utils/notice';
import { richTextToPlainText } from '@/utils/rich-text';

function MarqueeText({ text }: { text: string }) {
  return (
    <div className="notice-marquee-body-track">
      <div className="notice-marquee-body is-scrolling">
        <span>{text}</span>
        <span aria-hidden>{text}</span>
      </div>
    </div>
  );
}

function NoticeMarqueeBanner({ items, onOpen }: { items: InboxItem[]; onOpen: (item: InboxItem) => void }) {
  const { t } = useTranslation();
  const dismissMarquee = useMessagesStore((state) => state.dismissMarquee);

  return (
    <div className="notice-marquee" role="status">
      <div className="notice-marquee-items">
        {items.map((item) => {
          const isNotification = normalizeNoticeType(item.noticeType) === 'notification';
          const Icon = isNotification ? Bell : Megaphone;
          const body = richTextToPlainText(item.content || item.summary);
          return (
            <button
              className="notice-marquee-item"
              key={item.id}
              onClick={() => onOpen(item)}
              type="button"
            >
              <Icon
                aria-label={
                  isNotification
                    ? t('system.content.inboxNotifications')
                    : t('system.content.inboxNotices')
                }
                className="notice-marquee-icon"
                size={15}
              />
              <NoticePriorityTag priority={item.priority} />
              <strong className="notice-marquee-title">{item.title}</strong>
              {body ? <MarqueeText text={body} /> : null}
            </button>
          );
        })}
      </div>
      <Tooltip title={t('common.close')}>
        <Button
          aria-label={t('common.close')}
          className="notice-marquee-close"
          icon={<X size={14} />}
          onClick={() => items.forEach((item) => dismissMarquee(item.id))}
          size="small"
          type="text"
        />
      </Tooltip>
    </div>
  );
}

export function NoticeRealtimeAlerts() {
  const { t } = useTranslation();
  const marqueeItems = useMessagesStore((state) => state.marqueeItems);
  const markRead = useMessagesStore((state) => state.markRead);
  const [selectedItem, setSelectedItem] = useState<InboxItem | null>(null);
  const [detail, setDetail] = useState<ResourceRecord | null>(null);
  const detailRequestId = useRef(0);

  const openItem = (item: InboxItem) => {
    setSelectedItem(item);
    setDetail(null);
    if (!item.read) void markRead(item);

    const isNotification = item.kind === 'notification' || normalizeNoticeType(item.noticeType) === 'notification';
    if (isNotification) {
      detailRequestId.current += 1;
      return;
    }

    const requestId = ++detailRequestId.current;
    void getMyNoticeApi(item.id)
      .then((itemDetail) => {
        if (requestId === detailRequestId.current) setDetail(itemDetail);
      })
      .catch(() => {
        if (requestId === detailRequestId.current) setDetail(item.raw ?? null);
      });
  };

  const closeDetail = () => {
    detailRequestId.current += 1;
    setSelectedItem(null);
    setDetail(null);
  };

  const isNotification = !!selectedItem &&
    (selectedItem.kind === 'notification' || normalizeNoticeType(selectedItem.noticeType) === 'notification');

  if (marqueeItems.length === 0 && !selectedItem) return null;

  return (
    <>
      {marqueeItems.length > 0 ? <NoticeMarqueeBanner items={marqueeItems} onOpen={openItem} /> : null}
      {/* Marking the marquee item read removes the banner, so the drawer must outlive it. */}
      <InboxDetailDrawer
        fallbackAt={selectedItem?.at}
        headTitle={selectedItem?.title ?? ''}
        html={selectedItem?.content || selectedItem?.summary}
        isNotification={isNotification}
        onClose={closeDetail}
        open={!!selectedItem}
        source={detail ?? selectedItem?.raw ?? { id: 0 }}
        typeLabel={t(isNotification
          ? 'system.content.notification'
          : 'system.content.announcement')}
      />
    </>
  );
}
