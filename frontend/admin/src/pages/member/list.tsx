import { useEffect, useMemo, useState } from 'react';
import { Drawer, Form, Input, InputNumber, message, Modal, Typography } from 'antd';
import { useTranslation } from 'react-i18next';
import { Coins, FileText, Unlink } from 'lucide-react';
import { apiGet, apiPost } from '@/api/request';
import { storageFileContentUrl, type ResourceRecord } from '@/api/system';
import { FilePreviewOverlay } from '@/components/FilePreviewOverlay';
import { Page } from '@/components/Page';
import {
  ResourceCrudPage,
  type ColumnConfig,
  type FieldConfig,
  type SearchFilterConfig,
  type SelectOption,
} from '@/components/ResourceCrudPage';
import { TablePanel } from '@/components/TablePanel';
import { UserAvatarCell } from '@/components/UserAvatar';
import { EMPTY_CELL } from '@/utils/display';
import { formatDateTime } from '@/utils/format-time';
import { memberNoOf } from '@/utils/member-no';
import { PROVIDER_TYPES, PROVIDER_TYPE_LABEL_KEYS } from '@/utils/provider-label';
import { normalizeListColumns } from '@/utils/table-columns';

interface MemberLevelOption {
  id: number;
  name: string;
  code: string;
  minGrowth: number;
}

interface LedgerRow {
  id: number;
  bizType: string;
  bizNo: string;
  pointsDelta: number;
  growthDelta: number;
  pointsAfter: number;
  growthAfter: number;
  remark: string;
  createdAt: string;
}

type Translate = (key: string, options?: Record<string, string | number>) => string;

const CHANNEL_PROVIDER_KEYS: Record<string, string> = {
  wechat: 'pages.member_list.channelWechat',
  wecom: 'pages.member_list.channelWechat',
  alipay: 'pages.member_list.channelAlipay',
  douyin: 'pages.member_list.channelDouyin',
};

/** Same channel tokens the backend `source_channel` expression produces. */
const CHANNEL_OPTIONS: Array<{ value: string; labelKey: string }> = [
  { value: 'wechat', labelKey: 'pages.member_list.channelWechat' },
  { value: 'alipay', labelKey: 'pages.member_list.channelAlipay' },
  { value: 'douyin', labelKey: 'pages.member_list.channelDouyin' },
  ...PROVIDER_TYPES.filter((type) => type !== 'wechat' && type !== 'wecom').map(
    (type) => ({ value: type, labelKey: PROVIDER_TYPE_LABEL_KEYS[type] }),
  ),
  { value: 'mobile', labelKey: 'pages.member_list.channelMobile' },
  { value: 'email', labelKey: 'pages.member_list.channelEmail' },
  { value: 'manual', labelKey: 'pages.member_list.sourceManual' },
  { value: 'import', labelKey: 'pages.member_list.sourceImport' },
  { value: 'register', labelKey: 'pages.member_list.sourceRegister' },
  { value: 'order', labelKey: 'pages.member_list.sourceOrder' },
];

function channelLabel(t: Translate, channel: string): string {
  const option = CHANNEL_OPTIONS.find((item) => item.value === channel);
  if (option) return t(option.labelKey);
  return PROVIDER_TYPE_LABEL_KEYS[channel] ? t(PROVIDER_TYPE_LABEL_KEYS[channel]) : channel;
}

async function loadLevelOptions(): Promise<SelectOption[]> {
  const result = await apiGet<{ items: MemberLevelOption[] }>('/member/levels');
  return (result.items ?? []).map((item) => ({
    label: item.name,
    value: item.id,
  }));
}

/**
 * Prefer the backend's derived `sourceChannel`; fall back to local derivation
 * for legacy payloads and test fixtures that only carry socialProviders/mobile.
 */
function sourceChannelLabel(t: Translate, row: Record<string, unknown>): string {
  const channel = String(row.sourceChannel ?? '').trim();
  if (channel) return channelLabel(t, channel);

  const providers = Array.isArray(row.socialProviders)
    ? row.socialProviders.map((provider) => String(provider))
    : [];
  for (const [type, key] of Object.entries(CHANNEL_PROVIDER_KEYS)) {
    if (providers.includes(type)) return t(key);
  }
  const knownProvider = providers.find((provider) => PROVIDER_TYPE_LABEL_KEYS[provider]);
  if (knownProvider) return t(PROVIDER_TYPE_LABEL_KEYS[knownProvider]);
  if (providers.length > 0) return providers[0];

  if (String(row.mobile ?? '').trim()) return t('pages.member_list.channelMobile');
  if (String(row.email ?? '').trim()) return t('pages.member_list.channelEmail');

  if (CHANNEL_OPTIONS.some((item) => item.value === row.source)) {
    return channelLabel(t, String(row.source));
  }
  return EMPTY_CELL;
}

/** Member list, adjustment and ledger (plugins/member). */
export function MemberListPage() {
  const { t } = useTranslation();
  const [previewFile, setPreviewFile] = useState<ResourceRecord | null>(null);
  const [adjustTarget, setAdjustTarget] = useState<Record<string, unknown> | null>(null);
  const [adjustForm] = Form.useForm();
  const [ledgerTarget, setLedgerTarget] = useState<Record<string, unknown> | null>(null);
  const [ledgerRows, setLedgerRows] = useState<LedgerRow[]>([]);
  const [ledgerLoading, setLedgerLoading] = useState(false);
  const [levelOptions, setLevelOptions] = useState<SelectOption[]>([]);
  const [reloadToken, setReloadToken] = useState(0);

  useEffect(() => {
    let active = true;
    void loadLevelOptions()
      .then((options) => {
        if (active) setLevelOptions(options);
      })
      .catch(() => {
        // Keep the level filter empty if options cannot be loaded.
      });
    return () => {
      active = false;
    };
  }, []);

  const extraSearchFilters = useMemo<SearchFilterConfig[]>(
    () => [
      {
        key: 'levelId',
        label: t('pages.member_list.level'),
        options: levelOptions,
        width: 150,
      },
      {
        key: 'sourceChannel',
        label: t('pages.member_list.source'),
        options: CHANNEL_OPTIONS.map(({ value, labelKey }) => ({
          label: t(labelKey),
          value,
        })),
        width: 150,
      },
      {
        key: 'joinedAt',
        label: t('pages.member_list.joinedAt'),
        type: 'dateRange',
        rangeKeys: ['joinedFrom', 'joinedTo'],
        inputReadOnly: true,
        width: 244,
      },
    ],
    [levelOptions, t],
  );

  const openAdjust = async (row: Record<string, unknown>) => {
    adjustForm.resetFields();
    setAdjustTarget(row);
  };

  const submitAdjust = async () => {
    let values: { pointsDelta?: number | null; growthDelta?: number | null; remark?: string };
    try {
      values = await adjustForm.validateFields();
    } catch {
      // Inline field errors are shown by the form itself.
      return;
    }
    if (!adjustTarget) return;
    await apiPost(`/member/members/${adjustTarget.id}/adjust`, {
      pointsDelta: Number(values.pointsDelta ?? 0),
      growthDelta: Number(values.growthDelta ?? 0),
      remark: String(values.remark ?? '').trim(),
    });
    void message.success(t('common.saveSuccess'));
    setAdjustTarget(null);
    setReloadToken((token) => token + 1);
  };

  const openLedger = async (row: Record<string, unknown>) => {
    setLedgerTarget(row);
    setLedgerLoading(true);
    try {
      const result = await apiGet<{ items: LedgerRow[] }>(`/member/members/${row.id}/ledger`);
      setLedgerRows(result.items ?? []);
    } finally {
      setLedgerLoading(false);
    }
  };

  const columns: ColumnConfig[] = [
    {
      title: t('system.users.avatar'),
      dataIndex: 'avatarFileId',
      width: 72,
      render: (value, record) => {
        const fileId = Number(value) || 0;
        return (
          <UserAvatarCell
            label={t('common.preview')}
            name={String(record.nickname || record.mobile || '')}
            src={fileId ? storageFileContentUrl(fileId) : undefined}
            onClick={
              fileId
                ? () =>
                    setPreviewFile({
                      id: fileId,
                      name: String(record.nickname || record.mobile || fileId),
                      mimeType: 'image/*',
                      accessType: 'public',
                    })
                : undefined
            }
          />
        );
      },
    },
    {
      title: t('pages.member_list.id'),
      dataIndex: 'id',
      width: 140,
      render: (value) => memberNoOf(value),
    },
    { title: t('pages.member_list.nickname'), dataIndex: 'nickname', width: 160 },
    { title: t('pages.member_list.mobile'), dataIndex: 'mobile', width: 150 },
    { title: t('pages.member_list.level'), dataIndex: 'levelName', width: 130 },
    { title: t('pages.member_list.points'), dataIndex: 'points', width: 100 },
    { title: t('pages.member_list.growth'), dataIndex: 'growth', width: 100 },
    {
      title: t('pages.member_list.source'),
      dataIndex: 'source',
      width: 110,
      render: (_, record) => sourceChannelLabel(t, record),
    },
    { title: t('common.status'), dataIndex: 'enabled', width: 100, align: 'center' },
    {
      title: t('pages.member_list.joinedAt'),
      dataIndex: 'joinedAt',
      width: 180,
      render: (value) => (value ? formatDateTime(String(value)) : EMPTY_CELL),
    },
    { title: t('common.remark'), dataIndex: 'remark', width: 180 },
  ];

  const fields: FieldConfig[] = [
    {
      key: 'memberNo',
      label: t('pages.member_list.id'),
      type: 'input',
      disabledOnEdit: true,
      hiddenOnCreate: true,
    },
    {
      key: 'levelId',
      label: t('pages.member_list.level'),
      type: 'select',
      optionLoader: async () => {
        const result = await apiGet<{ items: MemberLevelOption[] }>('/member/levels');
        return (result.items ?? []).map((item) => ({
          label: `${item.name} (${item.minGrowth})`,
          value: item.id,
        }));
      },
    },
    { key: 'remark', label: t('common.remark'), type: 'textarea' },
  ];

  return (
    <Page title={t('pages.member_list.title')}>
      <ResourceCrudPage
        title={t('pages.member_list.listTitle')}
        endpoint="/member/members"
        extraSearchFilters={extraSearchFilters}
        reloadToken={reloadToken}
        hideStatusFilter
        searchMode="submit"
        searchPlaceholder={t('pages.member_list.searchPlaceholder')}
        createCode=""
        hideCreate
        updateCode="member:user:update"
        deleteCode="member:user:delete"
        deleteIcon={<Unlink size={16} />}
        deleteLabel={t('common.remove')}
        deleteConfirmation={{
          title: (name) => t('pages.member_list.removeConfirmTitle', { name }),
          description: t('pages.member_list.removeConfirmDesc'),
          okText: t('common.remove'),
        }}
        deleteSuccessMessage={t('pages.member_list.removed')}
        columns={columns}
        fields={fields}
        mapRecordValues={(values, record) => ({
          ...values,
          memberNo: memberNoOf(record.memberNo, record.id),
        })}
        mapSubmitValues={(values) => {
          const payload = { ...values };
          delete payload.memberNo;
          return payload;
        }}
        rowLabel={(record) =>
          String(record.nickname || record.mobile || memberNoOf(record.memberNo, record.id))
        }
        rowActions={[
          {
            icon: <Coins size={16} />,
            label: t('pages.member_list.adjust'),
            reload: false,
            onClick: openAdjust,
          },
          {
            icon: <FileText size={16} />,
            label: t('pages.member_list.ledger'),
            reload: false,
            onClick: openLedger,
          },
        ]}
      />

      <FilePreviewOverlay
        file={previewFile}
        onClose={() => setPreviewFile(null)}
      />

      <Modal
        open={adjustTarget !== null}
        title={t('pages.member_list.adjustTitle')}
        onCancel={() => setAdjustTarget(null)}
        onOk={submitAdjust}
        destroyOnHidden
      >
        <Typography.Paragraph type="secondary">
          {t('pages.member_list.adjustHint', {
            id: memberNoOf(adjustTarget?.memberNo, adjustTarget?.id),
          })}
        </Typography.Paragraph>
        <Form form={adjustForm} layout="vertical">
          <Form.Item
            name="pointsDelta"
            label={t('pages.member_list.pointsDelta')}
            initialValue={0}
            dependencies={['growthDelta']}
            rules={[
              {
                validator: async () => {
                  const points = Number(adjustForm.getFieldValue('pointsDelta') ?? 0);
                  const growth = Number(adjustForm.getFieldValue('growthDelta') ?? 0);
                  if (points === 0 && growth === 0) {
                    throw new Error(t('pages.member_list.adjustDeltaRequired'));
                  }
                },
              },
            ]}
          >
            <InputNumber style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item
            name="growthDelta"
            label={t('pages.member_list.growthDelta')}
            initialValue={0}
          >
            <InputNumber style={{ width: '100%' }} />
          </Form.Item>
          <Form.Item
            name="remark"
            label={t('common.remark')}
            rules={[{ required: true, whitespace: true }]}
          >
            <Input.TextArea rows={3} />
          </Form.Item>
        </Form>
      </Modal>

      <Drawer
        className="member-ledger-drawer"
        open={ledgerTarget !== null}
        title={
          <span style={{ whiteSpace: 'nowrap' }}>
            {t('pages.member_list.ledgerTitle', {
              id: memberNoOf(ledgerTarget?.memberNo, ledgerTarget?.id),
            })}
          </span>
        }
        onClose={() => setLedgerTarget(null)}
        size="min(1160px, 100vw)"
        destroyOnHidden
      >
        {/* Mirrors the token list drawer: list-table-main-wrapper is what
            TablePanel measures for scroll.y, keeping the header fixed. */}
        <div className="list-table-main-wrapper fit-list">
          <TablePanel<LedgerRow>
            className="list-page-table member-ledger-table"
            bordered
            sticky
            tableLayout="fixed"
            loading={ledgerLoading}
            rowKey="id"
            dataSource={ledgerRows}
            pagination={false}
            scroll={{ x: 1105 }}
            columns={normalizeListColumns<LedgerRow>([
              {
                title: t('pages.member_list.ledgerTime'),
                dataIndex: 'createdAt',
                width: 185,
                render: (value) => (value ? formatDateTime(String(value)) : EMPTY_CELL),
              },
              {
                title: t('pages.member_list.ledgerType'),
                dataIndex: 'bizType',
                width: 130,
              },
              {
                title: t('pages.member_list.ledgerNo'),
                dataIndex: 'bizNo',
                width: 120,
              },
              {
                title: t('pages.member_list.pointsDelta'),
                dataIndex: 'pointsDelta',
                width: 100,
              },
              {
                title: t('pages.member_list.growthDelta'),
                dataIndex: 'growthDelta',
                width: 125,
              },
              {
                title: t('pages.member_list.pointsAfter'),
                dataIndex: 'pointsAfter',
                width: 125,
              },
              {
                title: t('pages.member_list.growthAfter'),
                dataIndex: 'growthAfter',
                width: 140,
              },
              {
                title: t('common.remark'),
                dataIndex: 'remark',
                width: 180,
                ellipsis: { showTitle: false },
              },
            ])}
          />
        </div>
      </Drawer>
    </Page>
  );
}
