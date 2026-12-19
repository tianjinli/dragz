import { Button, Tooltip } from 'antd';
import { Bell, Megaphone, X } from 'lucide-react';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { getMyNoticeApi, type ResourceRecord } from '@/api/system';
import { InboxDetailDrawer } from '@/components/InboxDetailDrawer';
import { NoticePriorityTag } from '@/components/NoticePriorityTag';
import { useMessagesStore, type InboxItem } from '@/stores/messages';
import { normalizeNoticeType } from '@/utils/notice';
import { richTextToPlainText } from '@/utils/rich-text';

const MIN_SCROLL_SECONDS = 8;
const MAX_SCROLL_SECONDS = 40;
const SECONDS_PER_CHAR = 0.18;

/** Reading budget for one pass: CJK glyphs count double a Latin character. */
function scrollSeconds(text: string) {
  let units = 0;
  for (const char of text) units += /[\u3000-\u9fff]/.test(char) ? 2 : 1;
  return Math.min(MAX_SCROLL_SECONDS, Math.max(MIN_SCROLL_SECONDS, units * SECONDS_PER_CHAR));
}

function MarqueeText({
  text,
  seconds,
  onFinish,
}: {
  text: string;
  seconds: number;
  onFinish: () => void;
}) {
  return (
    <div className="notice-marquee-body-track">
      <div
        className="notice-marquee-body is-scrolling-once"
        style={{ animationDuration: `${seconds}s` }}
        onAnimationEnd={onFinish}
      >
        <span>{text}</span>
      </div>
    </div>
  );
}

function NoticeMarqueeBanner({ items, onOpen }: { items: InboxItem[]; onOpen: (item: InboxItem) => void }) {
  const { t } = useTranslation();
  const dismissMarquee = useMessagesStore((state) => state.dismissMarquee);
  const [index, setIndex] = useState(0);
  // Bumped on every hop so a single-item list still restarts its animation.
  const [cycle, setCycle] = useState(0);
  const activeIdRef = useRef<number | null>(null);
  const itemKey = items.map((item) => item.id).join(',');
  const count = items.length;
  const current = count > 0 ? items[Math.min(index, count - 1)] : undefined;
  const currentId = current?.id ?? 0;

  // A pinned notice takes the stage at once. Everything else joins the back of
  // the queue and must wait its turn, so the playing item keeps going.
  useEffect(() => {
    const pinned = items.find((item) => item.pinned);
    if (pinned && pinned.id !== activeIdRef.current) {
      setIndex(items.indexOf(pinned));
      setCycle((value) => value + 1);
      return;
    }
    // The playing notice was read/revoked: fall back to the head of the queue.
    if (!items.some((item) => item.id === activeIdRef.current)) {
      setIndex(0);
      setCycle((value) => value + 1);
    }
  }, [itemKey]);

  useEffect(() => {
    activeIdRef.current = current?.id ?? null;
  }, [currentId]);

  const advance = useCallback(() => {
    setIndex((previous) => (previous + 1) % Math.max(1, count));
    setCycle((previous) => previous + 1);
  }, [count]);

  const body = current ? richTextToPlainText(current.content || current.summary) : '';

  // Nothing to scroll: hold briefly, then hop to the next notice.
  useEffect(() => {
    if (!current || body) return;
    const timer = window.setTimeout(advance, 5000);
    return () => window.clearTimeout(timer);
  }, [advance, body, current, currentId]);

  if (!current) return null;

  const isNotification = normalizeNoticeType(current.noticeType) === 'notification';
  const Icon = isNotification ? Bell : Megaphone;

  return (
    <div className="notice-marquee" role="status">
      <div className="notice-marquee-items">
        <button
          className="notice-marquee-item"
          key={`${currentId}-${cycle}`}
          onClick={() => onOpen(current)}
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
          <NoticePriorityTag priority={current.priority} />
          <strong className="notice-marquee-title">{current.title}</strong>
          {body ? (
            <MarqueeText
              key={`${currentId}-${cycle}`}
              onFinish={advance}
              seconds={scrollSeconds(body)}
              text={body}
            />
          ) : null}
        </button>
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
