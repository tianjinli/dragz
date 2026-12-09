import { useCallback, useEffect, useMemo, useState } from 'react';
import { Button, Card, Input, Select, Space, Tag, Tooltip } from 'antd';
import { CircleHelp, RotateCcw, Search } from 'lucide-react';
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
 * and every tenant.
 */
export function MailLogPage() {
  const { t } = useTranslation();
  const [items, setItems] = useState<MailLog[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [draft, setDraft] = useState<MailLogFilters>(EMPTY_FILTERS);
  const [query, setQuery] = useState<MailLogQuery>({ ...EMPTY_FILTERS, page: 1, pageSize: 20 });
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
                title: t('system.mailLog.content'),
                dataIndex: 'content',
                ellipsis: true,
                render: (value: string) => value || '—',
              },
              {
                title: t('system.mailLog.source'),
                dataIndex: 'source',
                width: 120,
                render: (value: string) => {
                  if (!value) return '—';
                  const label = sourceLabels[value] ?? t(`system.mailLog.sources.${value}`, { defaultValue: value });
                  return <Tag>{label}</Tag>;
                },
              },
              {
                title: t('common.status'),
                dataIndex: 'status',
                width: 110,
                render: (value: string, row: MailLog) => (
                  <Space size={4}>
                    <Tag color={STATUS_COLORS[value]}>
                      {t(`system.mailLog.statuses.${value}`, { defaultValue: value })}
                    </Tag>
                    {value === 'failed' && row.error ? (
                      <Tooltip title={row.error}>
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
                ),
              },
              {
                title: t('common.createdAt'),
                dataIndex: 'createdAt',
                width: 180,
                render: (value: string) => (value ? formatDateTime(value) : '—'),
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
    </Page>
  );
}
