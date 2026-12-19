import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import {
  Button,
  Card,
  Collapse,
  Descriptions,
  Drawer,
  Input,
  Select,
  Space,
  Tag,
  theme,
  Tooltip,
  Typography,
} from 'antd';
import { CircleHelp, Eye, RotateCcw, Search } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { listMailLogsApi, type MailLog } from '@/api/system';
import { ListPagePanel } from '@/components/ListPagePanel';
import { Page } from '@/components/Page';
import { TablePanel } from '@/components/TablePanel';
import { dictionaryLabelMap, useDictionaryValues } from '@/hooks/useDictionary';
import { formatDateTime } from '@/utils/format-time';
import { allFieldPlaceholder } from '@/utils/placeholders';
import { normalizeListColumns } from '@/utils/table-columns';

interface MailLogFilters {
  keyword: string;
  status?: string;
}

interface MailLogQuery extends MailLogFilters {
  page: number;
  pageSize: number;
}

const EMPTY_FILTERS: MailLogFilters = { keyword: '', status: undefined };

const STATUS_COLORS: Record<string, string> = {
  sent: 'green',
  failed: 'red',
  skipped: 'default',
};

/**
 * 邮件日志 lives beside 邀请记录 under 运维审计: it answers "did the system
 * actually deliver that message, and if not why". Tenant requests are scoped
 * by RLS to their own invitation mail; the platform identity sees test sends
 * and every tenant. The list shows summary fields only — 内容 and the error
 * message live in the detail drawer behind the row action.
 */
export function MailLogPage() {
  const { t } = useTranslation();
  const [items, setItems] = useState<MailLog[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [draft, setDraft] = useState<MailLogFilters>(EMPTY_FILTERS);
  const [query, setQuery] = useState<MailLogQuery>({ ...EMPTY_FILTERS, page: 1, pageSize: 20 });
  const [detail, setDetail] = useState<MailLog | null>(null);
  const { items: sourceDict } = useDictionaryValues('mail_source');
  const sourceLabels = useMemo(() => dictionaryLabelMap(sourceDict), [sourceDict]);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const page = await listMailLogsApi({
        page: query.page,
        pageSize: query.pageSize,
        status: query.status,
        keyword: query.keyword || undefined,
      });
      setItems(page.items ?? []);
      setTotal(page.total ?? 0);
    } catch {
      setItems([]);
      setTotal(0);
    } finally {
      setLoading(false);
    }
  }, [query]);

  useEffect(() => {
    void load();
  }, [load]);

  const applySearch = () => {
    setQuery((previous) => ({
      ...previous,
      keyword: draft.keyword.trim(),
      status: draft.status,
      page: 1,
    }));
  };

  const resetSearch = () => {
    setDraft(EMPTY_FILTERS);
    setQuery((previous) => ({ ...EMPTY_FILTERS, page: 1, pageSize: previous.pageSize }));
  };

  const statusOptions = [
    { label: t('system.mailLog.statuses.sent'), value: 'sent' },
    { label: t('system.mailLog.statuses.failed'), value: 'failed' },
    { label: t('system.mailLog.statuses.skipped'), value: 'skipped' },
  ];

  const sourceLabel = (row: MailLog) => {
    if (!row.source) return '—';
    return sourceLabels[row.source] ?? t(`system.mailLog.sources.${row.source}`, { defaultValue: row.source });
  };

  const statusTag = (row: MailLog) => (
    <Tag color={STATUS_COLORS[row.status]}>
      {t(`system.mailLog.statuses.${row.status}`, { defaultValue: row.status })}
    </Tag>
  );

  // 状态单元格列表与详情共用：失败原因只藏在帮助图标的提示里，
  // 两处都不直接展示错误文本。
  const statusCell = (row: MailLog) => (
    <Space size={4}>
      {statusTag(row)}
      {row.status === 'failed' && row.error ? (
        <Tooltip title={row.error} trigger={['hover', 'click']}>
          <span
            aria-label={t('system.mailLog.error')}
            className="mail-log-error-hint"
            role="img"
          >
            <CircleHelp aria-hidden size={14} />
          </span>
        </Tooltip>
      ) : null}
    </Space>
  );

  return (
    <Page>
      <Card className="table-card fit-list">
        <ListPagePanel
          title={t('system.mailLog.title')}
          toolbar={{
            search: (
              <Space wrap>
                <Input
                  allowClear
                  placeholder={t('system.mailLog.keywordPlaceholder')}
                  style={{ width: 220 }}
                  value={draft.keyword}
                  onChange={(event) =>
                    setDraft((previous) => ({ ...previous, keyword: event.target.value }))
                  }
                  onPressEnter={applySearch}
                />
                <Select
                  allowClear
                  options={statusOptions}
                  placeholder={allFieldPlaceholder(t('common.status'))}
                  style={{ width: 140 }}
                  value={draft.status}
                  onChange={(value: string | undefined) =>
                    setDraft((previous) => ({ ...previous, status: value }))
                  }
                />
                <Tooltip title={t('crud.query')}>
                  <Button
                    aria-label={t('crud.query')}
                    icon={<Search size={16} />}
                    type="primary"
                    onClick={applySearch}
                  />
                </Tooltip>
                <Tooltip title={t('common.reset')}>
                  <Button
                    aria-label={t('common.reset')}
                    icon={<RotateCcw size={16} />}
                    onClick={resetSearch}
                  />
                </Tooltip>
              </Space>
            ),
          }}
        >
          <TablePanel
            bordered
            className="list-page-table"
            columns={normalizeListColumns<MailLog>([
              {
                title: t('system.mailLog.recipient'),
                dataIndex: 'recipient',
                width: 240,
                render: (value: string) => value || null,
              },
              {
                title: t('system.mailLog.subject'),
                dataIndex: 'subject',
                width: 240,
                render: (value: string) => value || null,
              },
              {
                title: t('system.mailLog.source'),
                dataIndex: 'source',
                width: 120,
                render: (_value: string, row: MailLog) => <Tag>{sourceLabel(row)}</Tag>,
              },
              {
                title: t('system.mailLog.config'),
                dataIndex: 'mailConfigName',
                width: 140,
                // 0/空 = 历史数据或未走持久化账号（098 之前的日志、未配置的
                // 跳过、表单临时发信）；留白交给 normalizeListColumns 的
                // 「列表不留空洞」兜底。不开 ellipsis：空值会被 TablePanel
                // 渲染成「—」占位。
                render: (value: string) => value || null,
              },
              {
                title: t('common.status'),
                dataIndex: 'status',
                width: 110,
                render: (_value: string, row: MailLog) => statusCell(row),
              },
              {
                title: t('system.mailLog.sentAt'),
                dataIndex: 'sentAt',
                width: 180,
                // 099 之前的历史行没有发送时间。
                render: (value: string | null) => (value ? formatDateTime(value) : null),
              },
              {
                title: t('common.createdAt'),
                dataIndex: 'createdAt',
                width: 180,
                render: (value: string) => (value ? formatDateTime(value) : '—'),
              },
              {
                title: t('common.actions'),
                key: 'actions',
                render: (_value: unknown, row: MailLog) => (
                  <Tooltip title={t('system.mailLog.view')}>
                    <Button
                      aria-label={t('system.mailLog.view')}
                      icon={<Eye size={16} />}
                      type="text"
                      onClick={() => setDetail(row)}
                    />
                  </Tooltip>
                ),
              },
            ])}
            dataSource={items}
            loading={loading}
            pagination={{
              current: query.page,
              pageSize: query.pageSize,
              total,
              showSizeChanger: true,
              showTotal: (count) => t('common.total', { count }),
              onChange: (page, pageSize) =>
                setQuery((previous) => ({ ...previous, page, pageSize })),
            }}
            rowKey="id"
            scroll={{ x: 'max-content' }}
            sticky
          />
        </ListPagePanel>
      </Card>
      <MailLogDetailDrawer
        row={detail}
        sourceLabel={detail ? sourceLabel(detail) : '—'}
        status={detail ? statusCell(detail) : null}
        onClose={() => setDetail(null)}
      />
    </Page>
  );
}

/**
 * Detail drawer behind the row view action. The list stays lean: the full
 * content preview only appears here. Status uses the same cell as the list,
 * including the help icon that hides the failure reason in a tooltip.
 */
function MailLogDetailDrawer({
  row,
  sourceLabel,
  status,
  onClose,
}: {
  row: MailLog | null;
  sourceLabel: string;
  status: ReactNode;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  return (
    <Drawer
      open={row !== null}
      onClose={onClose}
      width={560}
      title={t('system.mailLog.detail')}
    >
      {row ? (
        <Space orientation="vertical" size={16} style={{ width: '100%' }}>
          <Descriptions column={1} bordered size="small">
            <Descriptions.Item label={t('system.mailLog.recipient')}>
              {row.recipient || '—'}
            </Descriptions.Item>
            <Descriptions.Item label={t('system.mailLog.subject')}>
              {row.subject || '—'}
            </Descriptions.Item>
            <Descriptions.Item label={t('system.mailLog.source')}>
              {sourceLabel === '—' ? '—' : <Tag>{sourceLabel}</Tag>}
            </Descriptions.Item>
            <Descriptions.Item label={t('system.mailLog.config')}>
              {row.mailConfigName || '—'}
            </Descriptions.Item>
            {row.templateCode ? (
              <Descriptions.Item label={t('system.mailLog.templateCode')}>
                <Typography.Text code>{row.templateCode}</Typography.Text>
              </Descriptions.Item>
            ) : null}
            {row.templateLang ? (
              <Descriptions.Item label={t('system.mailLog.templateLang')}>
                {row.templateLang}
              </Descriptions.Item>
            ) : null}
            <Descriptions.Item label={t('common.status')}>
              {status}
            </Descriptions.Item>
            <Descriptions.Item label={t('system.mailLog.sentAt')}>
              {row.sentAt ? formatDateTime(row.sentAt) : '—'}
            </Descriptions.Item>
            <Descriptions.Item label={t('common.createdAt')}>
              {row.createdAt ? formatDateTime(row.createdAt) : '—'}
            </Descriptions.Item>
          </Descriptions>
          {/* 内容参考操作日志详情「技术信息」的展示：折叠面板 + 纯文本正文，
              默认展开；长正文限高滚动，不提供复制按钮，也不画代码块边框/底色。 */}
          <Collapse
            destroyOnHidden
            defaultActiveKey={['content']}
            items={[
              {
                key: 'content',
                label: t('system.mailLog.content'),
                children: (
                  <pre
                    style={{
                      margin: 0,
                      color: token.colorText,
                      fontSize: token.fontSizeSM,
                      lineHeight: token.lineHeightSM,
                      maxHeight: 240,
                      overflow: 'auto',
                      whiteSpace: 'pre-wrap',
                      wordBreak: 'break-word',
                    }}
                  >
                    {/* 内容列在 075 迁移才加入，更早的日志没有正文预览。 */}
                    {row.content || t('system.mailLog.contentNotRecorded')}
                  </pre>
                ),
              },
            ]}
          />
        </Space>
      ) : null}
    </Drawer>
  );
}
