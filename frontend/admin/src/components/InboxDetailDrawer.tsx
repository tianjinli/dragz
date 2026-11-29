import { Drawer, Tag } from 'antd';
import { useTranslation } from 'react-i18next';
import type { ResourceRecord } from '@/api/system';
import { RichTextContent } from '@/components/RichTextEditor';
import { formatDateTime } from '@/utils/format-time';

interface DetailRow {
  label: string;
  time?: string | number | Date;
  person?: string;
}

/**
 * Shared notification/announcement detail drawer: the bell panel and the
 * "My Messages" page render the same head / meta / time+person rows / content
 * layout, with the content taking the remaining height and scrolling on its own.
 */
export function InboxDetailDrawer({
  open,
  onClose,
  typeLabel,
  headTitle,
  html,
  isNotification,
  source,
  fallbackAt,
  size = 520,
}: {
  open: boolean;
  onClose: () => void;
  typeLabel: string;
  headTitle: string;
  html?: string;
  isNotification: boolean;
  source: ResourceRecord;
  fallbackAt?: string;
  size?: number | string;
}) {
  const { t } = useTranslation();
  const rows: DetailRow[] = isNotification
    ? [{ label: t('common.createdAt'), time: String(source.createdAt ?? fallbackAt ?? ''), person: '' }]
    : [
        {
          label: t('common.createdAt'),
          time: String(source.createdAt ?? fallbackAt ?? ''),
          person: String(source.creatorName ?? ''),
        },
        {
          label: t('system.content.publishedAt'),
          time: String(source.publishAt ?? ''),
          person: String(source.publisherName ?? ''),
        },
      ];

  return (
    <Drawer
      className="inbox-detail-drawer"
      destroyOnHidden
      footer={null}
      onClose={onClose}
      open={open}
      size={size}
      title={t('shell.detailTitle', { type: typeLabel })}
    >
      <div className="inbox-detail-head">
        <h3 className="inbox-detail-title">{headTitle}</h3>
        <div className="inbox-detail-meta">
          {isNotification ? null : (
            <>
              <span>
                {t('system.content.readCount')} {Number(source.readCount ?? 0)}
              </span>
              {source.isPinned ? (
                <Tag bordered={false} color="volcano">
                  {t('system.content.isPinned')}
                </Tag>
              ) : null}
            </>
          )}
        </div>
      </div>
      <div className="inbox-detail-rows">
        {rows.map((row) => (
          <div className="inbox-detail-row" key={row.label}>
            <span className="inbox-detail-row-label">{row.label}</span>
            <span>{row.time ? formatDateTime(row.time) : '—'}</span>
            <span>{row.person || '—'}</span>
          </div>
        ))}
      </div>
      <div className="inbox-detail-content">
        <RichTextContent html={html} />
      </div>
    </Drawer>
  );
}
