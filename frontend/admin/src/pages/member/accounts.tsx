import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Modal, Table, Tag, type TableColumnsType } from 'antd';
import { Eye } from 'lucide-react';
import {
  storageFileContentUrl,
  type ResourceRecord,
  type UserSocialBinding,
} from '@/api/system';
import {
  getMemberAccountApi,
  unbindMemberAccountSocialApi,
  type MemberAccountDetail,
  type MemberAccountMembership,
} from '@/api/member';
import { FilePreviewOverlay } from '@/components/FilePreviewOverlay';
import {
  ResourceCrudPage,
  type ColumnConfig,
  type FieldConfig,
} from '@/components/ResourceCrudPage';
import { UserAvatarCell } from '@/components/UserAvatar';
import { useDetailRecord } from '@/hooks/useDetailRecord';
import { useAccessStore } from '@/stores/access';
import { EMPTY_CELL } from '@/utils/display';
import { formatDateTime } from '@/utils/format-time';
import { memberNoOf } from '@/utils/member-no';
import { emailError, formValidator } from '@/utils/user-validation';
import { SuperAdminDenied } from '@/pages/platform/super-admin';
import { enabledField } from '@/pages/system/resource-page';
import { accountSearchFilters } from '@/pages/system/account-filters';
import {
  SocialBindingsCell,
  SocialBindingsSection,
} from '@/pages/system/SocialBindingCards';
import { UserDetailDrawer } from '@/pages/system/UserDetailDrawer';

function sourceLabel(t: (key: string) => string, source: string) {
  switch (source) {
    case 'manual':
      return t('pages.member_list.sourceManual');
    case 'import':
      return t('pages.member_list.sourceImport');
    case 'register':
      return t('pages.member_list.sourceRegister');
    default:
      return source || '—';
  }
}

/** Tenant-membership table columns for the tenant modal. */
function memberTenantColumns(t: (key: string) => string): TableColumnsType<MemberAccountMembership> {
  return [
    {
      title: t('system.users.tenantName'),
      dataIndex: 'tenantName',
      width: 160,
      align: 'center',
      render: (value: string, row) =>
        value || row.tenantCode || `#${row.tenantId}`,
    },
    {
      title: t('system.users.tenantCode'),
      dataIndex: 'tenantCode',
      width: 120,
      align: 'center',
      render: (value: string) => value || EMPTY_CELL,
    },
    {
      title: t('system.users.tenantStatus'),
      dataIndex: 'tenantLive',
      width: 100,
      align: 'center',
      render: (value: boolean) =>
        value ? (
          <Tag color="success">{t('system.users.tenantLive')}</Tag>
        ) : (
          <Tag>{t('system.users.tenantUnavailable')}</Tag>
        ),
    },
    {
      title: t('system.users.memberStatus'),
      dataIndex: 'enabled',
      width: 100,
      align: 'center',
      render: (value: boolean) =>
        value ? (
          <Tag color="success">{t('common.enabled')}</Tag>
        ) : (
          <Tag>{t('common.disabled')}</Tag>
        ),
    },
    {
      title: t('pages.member_account.levelName'),
      dataIndex: 'levelName',
      width: 110,
      align: 'center',
      render: (value: string) => value || EMPTY_CELL,
    },
    {
      title: t('pages.member_list.points'),
      dataIndex: 'points',
      width: 80,
      align: 'center',
    },
    {
      title: t('pages.member_list.growth'),
      dataIndex: 'growth',
      width: 80,
      align: 'center',
    },
    {
      title: t('pages.member_list.source'),
      dataIndex: 'source',
      width: 100,
      align: 'center',
      render: (value: string) => sourceLabel(t, value),
    },
    {
      title: t('system.users.joinedAt'),
      dataIndex: 'joinedAt',
      width: 160,
      align: 'center',
      render: (value: string) => (value ? formatDateTime(value) : EMPTY_CELL),
    },
  ];
}

/** Platform console: global member accounts across every tenant. */
export function MemberAccountsPage() {
  const isSuperAdmin = useAccessStore((state) => !!state.userInfo?.isSuperAdmin);
  if (!isSuperAdmin) return <SuperAdminDenied />;
  return <MemberAccountsConsole />;
}

function MemberAccountsConsole() {
  const { t } = useTranslation();
  const [previewFile, setPreviewFile] = useState<ResourceRecord | null>(null);
  const [tenantsTarget, setTenantsTarget] = useState<ResourceRecord | null>(null);
  const {
    detail,
    loading: detailLoading,
    open: openRecordDetail,
    close: closeDetail,
  } = useDetailRecord(getMemberAccountApi);
  const {
    detail: tenantDetail,
    loading: tenantLoading,
    open: openTenantDetail,
    close: closeTenantDetail,
  } = useDetailRecord(getMemberAccountApi);
  const openDetail = (record: ResourceRecord) => {
    void openRecordDetail(record as unknown as MemberAccountDetail);
  };
  const openTenants = (record: ResourceRecord) => {
    setTenantsTarget(record);
    void openTenantDetail(record as unknown as MemberAccountDetail);
  };
  const closeTenants = () => {
    setTenantsTarget(null);
    closeTenantDetail();
  };

  const genderLabelMap = {
    '0': t('system.users.genderSecret'),
    '1': t('system.users.genderMale'),
    '2': t('system.users.genderFemale'),
  };

  const columns: ColumnConfig[] = [
    {
      title: t('pages.member_list.id'),
      dataIndex: 'id',
      width: 140,
      render: (value) => memberNoOf(value),
    },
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
    { title: t('pages.member_list.nickname'), dataIndex: 'nickname', width: 140 },
    { title: t('pages.profile.mobile'), dataIndex: 'mobile', width: 140 },
    { title: t('pages.profile.email'), dataIndex: 'email', width: 200 },
    {
      title: t('system.users.gender'),
      dataIndex: 'gender',
      width: 80,
      labelMap: genderLabelMap,
    },
    {
      title: t('pages.member_account.membershipCount'),
      dataIndex: 'membershipCount',
      width: 110,
      render: (value, record) => {
        const count = Number(value) || 0;
        if (count <= 0) return 0;
        return (
          <Button
            style={{ padding: 0 }}
            type="link"
            onClick={() => openTenants(record)}
          >
            {count}
          </Button>
        );
      },
    },
    {
      title: t('system.users.socialBindings'),
      dataIndex: 'socialBindings',
      width: 150,
      render: (value) => (
        <SocialBindingsCell
          bindings={Array.isArray(value) ? (value as UserSocialBinding[]) : []}
        />
      ),
    },
    { title: t('common.status'), dataIndex: 'enabled', width: 90 },
    {
      title: t('pages.member_account.registeredAt'),
      dataIndex: 'registeredAt',
      width: 180,
      render: (value) => (value ? formatDateTime(String(value)) : EMPTY_CELL),
    },
  ];

  const fields: FieldConfig[] = [
    {
      key: 'nickname',
      label: t('pages.member_list.nickname'),
      rules: [
        { max: 64, message: t('pages.member_account.nicknameTooLong') },
      ],
    },
    {
      key: 'mobile',
      label: t('pages.profile.mobile'),
      extra: ({ editing }) =>
        editing ? t('pages.member_account.mobileEditHint') : undefined,
      requiredWhen: ({ editing }) => !editing,
      rules: ({ editing }) => [
        ...(editing
          ? []
          : [
              {
                required: true,
                whitespace: true,
                message: t('pages.member_account.mobileRequired'),
              },
            ]),
        { max: 32, message: t('pages.member_account.mobileTooLong') },
      ],
    },
    {
      key: 'email',
      label: t('pages.profile.email'),
      rules: [{ validator: formValidator(emailError) }],
    },
    {
      key: 'gender',
      label: t('system.users.gender'),
      type: 'segmented',
      options: [
        { label: t('system.users.genderSecret'), value: 0 },
        { label: t('system.users.genderMale'), value: 1 },
        { label: t('system.users.genderFemale'), value: 2 },
      ],
    },
    enabledField(),
    {
      key: 'remark',
      label: t('common.remark'),
      type: 'textarea',
      rules: [
        { max: 500, message: t('pages.member_account.remarkTooLong') },
      ],
    },
  ];

  const extraSearchFilters = useMemo(
    () =>
      accountSearchFilters(t, {
        label: t('pages.member_account.registeredAt'),
        rangeKeys: ['registeredFrom', 'registeredTo'],
      }),
    [t],
  );

  return (
    <>
      <ResourceCrudPage
        columns={columns}
        createCode="member:user:create"
        defaultValues={{ gender: 0, enabled: true }}
        deleteCode="member:user:delete"
        deleteDisabled={(record) => Number(record.membershipCount ?? 0) > 0}
        deleteDisabledReason={() =>
          t('pages.member_account.deleteBlockedMemberships')
        }
        drawerExtra={({ editing, reloadDetail, reloadList }) => {
          if (!editing) return null;
          const bindings = Array.isArray(editing.socialBindings)
            ? (editing.socialBindings as UserSocialBinding[])
            : [];
          return (
            <SocialBindingsSection
              bindings={bindings}
              canUnbind
              user={{
                id: Number(editing.id),
                username: String(
                  editing.nickname || editing.mobile || editing.id,
                ),
              }}
              onUnbind={async (user, binding) => {
                await unbindMemberAccountSocialApi(Number(user.id), binding.id);
              }}
              onUnbound={async () => {
                await reloadDetail();
                await reloadList();
              }}
            />
          );
        }}
        endpoint="/member/accounts"
        extraSearchFilters={extraSearchFilters}
        fields={fields}
        loadDetailOnEdit
        paged
        rowActions={[
          {
            icon: <Eye size={16} />,
            label: t('system.users.detail'),
            onClick: (row) => {
              void openDetail(row);
            },
            reload: false,
          },
        ]}
        rowLabel={(record) =>
          String(record.nickname || record.mobile || memberNoOf(record.memberNo, record.id))
        }
        searchMode="submit"
        searchPlaceholder={t('pages.member_account.searchPlaceholder')}
        showFieldErrors
        statusSwitchConfirm={(record, nextChecked) =>
          nextChecked
            ? null
            : t('pages.member_account.disableConfirm', {
                name: String(record.nickname || record.mobile || record.id),
              })
        }
        title={t('pages.member_account.title')}
        updateCode="member:user:update"
      />
      <FilePreviewOverlay
        file={previewFile}
        onClose={() => setPreviewFile(null)}
      />
      <UserDetailDrawer
        detail={detail}
        loading={detailLoading}
        open={detail !== null}
        onClose={closeDetail}
      />
      <Modal
        footer={null}
        open={!!tenantsTarget}
        title={t('system.users.userTenantsTitle', {
          name: String(tenantsTarget?.nickname || tenantsTarget?.mobile || ''),
        })}
        width={1120}
        onCancel={closeTenants}
      >
        <Table<MemberAccountMembership>
          columns={memberTenantColumns(t)}
          dataSource={
            Array.isArray(tenantDetail?.memberships)
              ? tenantDetail.memberships
              : []
          }
          loading={tenantLoading}
          locale={{ emptyText: t('pages.member_account.membershipsEmpty') }}
          pagination={false}
          rowKey={(row) => `${row.tenantId}-${row.levelId}`}
          scroll={{ x: 'max-content' }}
          size="small"
        />
      </Modal>
    </>
  );
}
