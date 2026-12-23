import { Tag, Tooltip } from 'antd';
import { useTranslation } from 'react-i18next';
import { normalizeNoticePriority } from './notice-utils';

export {
  isAnnouncementNoticeType,
  normalizeNoticePriority,
  normalizeNoticeType,
} from './notice-utils';

const PRIORITY_COLOR: Record<string, string> = {
  normal: 'default',
  important: 'warning',
  urgent: 'error',
};

const PRIORITY_LABEL: Record<string, string> = {
  normal: 'pages.notice.priorityNormal',
  important: 'pages.notice.priorityImportant',
  urgent: 'pages.notice.priorityUrgent',
};

const PRIORITY_PRESENT: Record<string, string> = {
  normal: 'pages.notice.priorityPresentNormal',
  important: 'pages.notice.priorityPresentImportant',
  urgent: 'pages.notice.priorityPresentUrgent',
};

/** Colored tag for 普通 / 重要 / 紧急, with presentation hint. */
export function NoticePriorityTag({ priority }: { priority?: unknown }) {
  const { t } = useTranslation();
  const value = normalizeNoticePriority(priority);
  return (
    <Tooltip title={t(PRIORITY_PRESENT[value])}>
      <Tag className={`notice-priority-tag is-${value}`} color={PRIORITY_COLOR[value]}>
        {t(PRIORITY_LABEL[value])}
      </Tag>
    </Tooltip>
  );
}
