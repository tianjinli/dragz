import { useCallback, useEffect, useState } from 'react';
import { Button, Card, Input, Modal, Select, Space, Tooltip, message } from 'antd';
import { RotateCcw, Search, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { listInvites, revokeInvite, type Invite, type InviteStatus } from '@/api/lifecycle';
import { EntityTags } from '@/components/EntityTags';
import { ListPagePanel } from '@/components/ListPagePanel';
import { Page } from '@/components/Page';
import { PositionTags } from '@/components/PositionTags';
import { TableActionGroup, actionColumnWidth } from '@/components/TableActionGroup';
import { TablePanel } from '@/components/TablePanel';
import { useAccessStore } from '@/stores/access';
import type { PositionRef } from '@/types';
import { formatDateTime } from '@/utils/format-time';
import { allFieldPlaceholder } from '@/utils/placeholders';
import { normalizeListColumns } from '@/utils/table-columns';

interface InviteFilters {
  keyword: string;
  status?: InviteStatus;
}

interface InviteQuery extends InviteFilters {
  page: number;
  pageSize: number;
}

const EMPTY_FILTERS: InviteFilters = { keyword: '', status: undefined };

/**
 * Positions on one invite row. positionRefs carries the enabled flag, so a
 * position disabled after the invite was issued still shows up — marked as
 * inactive — instead of silently disappearing from the audit record.
 */
function invitePositions(row: Invite): PositionRef[] {
  if (row.positionRefs?.length) return row.positionRefs;
  return (row.positionNames ?? []).filter(Boolean).map((name) => ({ name }));
}

/**
 * 邀请记录 lives under 运维审计: it answers "who was invited and what
 * happened to that invitation", which is an audit question rather than a
 * membership-editing one. Issuing an invitation stays on 成员管理, next to the
 * member list it eventually feeds.
 */
export function InvitePage() {
  const { t } = useTranslation();
  // Super administrators receive every tenant's invites; the tenant column is
  // what tells those rows apart.
  const isSuperAdmin = useAccessStore((state) => !!state.userInfo?.isSuperAdmin);
  const [items, setItems] = useState<Invite[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [draft, setDraft] = useState<InviteFilters>(EMPTY_FILTERS);
  const [query, setQuery] = useState<InviteQuery>({ ...EMPTY_FILTERS, page: 1, pageSize: 20 });

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const page = await listInvites({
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

  const statusOptions: Array<{ label: string; value: InviteStatus }> = [
    { label: t('invite.status.pending'), value: 'pending' },
    { label: t('invite.status.accepted'), value: 'accepted' },
    { label: t('invite.status.revoked'), value: 'revoked' },
    { label: t('invite.status.expired'), value: 'expired' },
  ];

  const confirmRevoke = (row: Invite) => {
    const who = row.email || t('system.members.openInvite');
    Modal.confirm({
      title: t('system.members.revokeConfirmTitle', { email: who }),
      okText: t('common.confirm'),
      okButtonProps: { danger: true },
      cancelText: t('common.cancel'),
      onOk: async () => {
        await revokeInvite(row.id);
        void message.success(t('system.members.revoked'));
        await load();
      },
    });
  };

  return (
    <Page>
      <Card className="table-card fit-list">
        <ListPagePanel
          title={t('system.members.invitesTitle')}
          toolbar={{
            search: (
              <Space wrap>
                <Input
                  allowClear
                  placeholder={t('system.members.inviteKeywordPlaceholder')}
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
                  onChange={(value: InviteStatus | undefined) =>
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
            columns={normalizeListColumns<Invite>([
              ...(isSuperAdmin
                ? [
                    {
                      title: t('system.members.tenant'),
                      dataIndex: 'tenantName',
                      width: 140,
                      render: (value?: string) => value || null,
                    },
                  ]
                : []),
              {
                title: t('system.members.email'),
                dataIndex: 'email',
                width: 220,
                render: (value: string) => value || null,
              },
              {
                title: t('invite.inviter'),
                dataIndex: 'inviterName',
                width: 160,
                render: (value?: string) => value || null,
              },
              {
                title: t('system.members.roles'),
                key: 'roles',
                width: 220,
                render: (_: unknown, row: Invite) => {
                  const names = (row.roleNames ?? []).filter(Boolean);
                  return <EntityTags items={names.map((name) => ({ name }))} />;
                },
              },
              {
                title: t('system.members.department'),
                key: 'department',
                width: 150,
                render: (_: unknown, row: Invite) => row.departmentName || null,
              },
              {
                title: t('system.members.post'),
                key: 'post',
                width: 180,
                render: (_: unknown, row: Invite) => (
                  <PositionTags items={invitePositions(row)} />
                ),
              },
              {
                title: t('system.members.expiresAt'),
                dataIndex: 'expiresAt',
                width: 180,
                render: (value: string) => (value ? formatDateTime(value) : null),
              },
              {
                title: t('system.members.acceptedAt'),
                dataIndex: 'acceptedAt',
                width: 180,
                render: (value?: string | null) => (value ? formatDateTime(value) : null),
              },
              {
                title: t('common.createdAt'),
                dataIndex: 'createdAt',
                width: 180,
                render: (value: string) => (value ? formatDateTime(value) : null),
              },
              {
                title: t('common.actions'),
                key: 'actions',
                width: actionColumnWidth(1),
                render: (_: unknown, row: Invite) => (
                  <TableActionGroup
                    actions={[
                      {
                        icon: <Trash2 size={16} />,
                        label: t('system.members.revoke'),
                        danger: true,
                        disabled: row.status !== 'pending',
                        onClick: () => confirmRevoke(row),
                      },
                    ]}
                  />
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
    </Page>
  );
}
