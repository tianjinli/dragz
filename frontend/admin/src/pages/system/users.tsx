import { useCallback, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Button, Form, Input, Modal, Table, Tag, message } from "antd";
import { Eye, KeyRound } from "lucide-react";
import {
  getUserApi,
  listUserTenantsApi,
  resetUserPasswordApi,
  storageFileContentUrl,
  type ResourceRecord,
  type UserSocialBinding,
  type UserTenant,
} from "@/api/system";
import {
  GENDER_CODE_TO_NUMBER,
  useDictionaryValues,
} from "@/hooks/useDictionary";
import { FilePreviewOverlay } from "@/components/FilePreviewOverlay";
import { ValidatedFormItem } from "@/components/FormItemLabel";
import { SwitchSettingRow } from "@/components/SwitchSettingRow";
import { UserAvatarCell } from "@/components/UserAvatar";
import {
  ResourceCrudPage,
  type ColumnConfig,
  type FieldConfig,
  type RowAction,
  type SelectOption,
} from "@/components/ResourceCrudPage";
import i18n from "@/i18n";
import { hasAccessByCodes, useAccessStore } from "@/stores/access";
import {
  emailError,
  formValidator,
  mobileError,
  passwordError,
  usernameError,
} from "@/utils/user-validation";
import { createdAtColumn, enabledField } from "./resource-page";
import { formatDateTime } from "@/utils/format-time";
import { useDetailRecord } from "@/hooks/useDetailRecord";
import { accountSearchFilters } from "./account-filters";
import {
  SocialBindingsCell,
  SocialBindingsSection,
} from "./SocialBindingCards";
import { UserDetailDrawer } from "./UserDetailDrawer";

function userColumns(
  onPreviewAvatar: (file: ResourceRecord) => void,
  onShowTenants: (record: ResourceRecord) => void,
  genderNumberLabelMap: Record<number, string>,
  onShowUserDetail: (record: ResourceRecord) => void,
): ColumnConfig[] {
  return [
    {
      title: i18n.t("system.users.avatar"),
      dataIndex: "avatarFileId",
      width: 72,
      render: (value, record) => {
        const fileId = Number(value) || 0;
        return (
          <UserAvatarCell
            label={i18n.t("common.preview")}
            name={String(record.nickname || record.username || "")}
            src={fileId ? storageFileContentUrl(fileId) : undefined}
            onClick={
              fileId
                ? () =>
                    onPreviewAvatar({
                      id: fileId,
                      name: String(record.nickname || record.username || fileId),
                      mimeType: "image/*",
                      accessType: "public",
                    })
                : undefined
            }
          />
        );
      },
    },
    { title: i18n.t("pages.profile.account"), dataIndex: "username", width: 140 },
    { title: i18n.t("pages.profile.nickname"), dataIndex: "nickname", width: 120 },
    { title: i18n.t("pages.profile.mobile"), dataIndex: "mobile", width: 140 },
    { title: i18n.t("pages.profile.email"), dataIndex: "email", width: 200 },
    {
      title: i18n.t("system.users.gender"),
      dataIndex: "gender",
      width: 80,
      labelMap: {
        "0": genderNumberLabelMap[0] ?? i18n.t("system.users.genderSecret"),
        "1": genderNumberLabelMap[1] ?? i18n.t("system.users.genderMale"),
        "2": genderNumberLabelMap[2] ?? i18n.t("system.users.genderFemale"),
      },
    },
    {
      title: i18n.t("system.users.membershipCount"),
      dataIndex: "membershipCount",
      width: 110,
      render: (value, record) => {
        const count = Number(value) || 0;
        if (count <= 0) return 0;
        return (
          <Button
            style={{ padding: 0 }}
            type="link"
            onClick={() => onShowTenants(record)}
          >
            {count}
          </Button>
        );
      },
    },
    {
      title: i18n.t("system.users.socialBindings"),
      dataIndex: "socialBindings",
      width: 150,
      render: (value, record) => (
        <SocialBindingsCell
          bindings={Array.isArray(value) ? (value as UserSocialBinding[]) : []}
          onShowDetail={() => onShowUserDetail(record)}
        />
      ),
    },
    {
      title: i18n.t("common.status"),
      dataIndex: "enabled",
      width: 90,
    },
    createdAtColumn(),
  ];
}

function userFields(
  passwordMinLength: number,
  genderOptions: SelectOption[],
): FieldConfig[] {
  return [
    {
      key: "username",
      label: i18n.t("system.users.loginAccount"),
      extra: i18n.t("validation.username"),
      required: true,
      disabledOnEdit: true,
      // The account is immutable on edit, so validating its format there only
      // blocks saving legacy accounts that predate the current rule. Validate
      // on create only.
      rules: ({ editing }) =>
        editing ? [] : [{ validator: formValidator(usernameError) }],
    },
    {
      key: "password",
      label: i18n.t("system.users.initialPassword"),
      extra: i18n.t("system.users.initialPasswordHint"),
      type: "password",
      required: true,
      hiddenOnEdit: true,
      dependencies: ["username"],
      rules: ({ getFieldValue }) => [
        {
          validator: formValidator((value) =>
            passwordError(
              value || "",
              passwordMinLength,
              String(getFieldValue("username") || ""),
            ),
          ),
        },
      ],
    },
    {
      key: "nickname",
      label: i18n.t("system.users.nickname"),
      required: true,
    },
    {
      key: "gender",
      label: i18n.t("system.users.gender"),
      type: "segmented",
      options: genderOptions,
    },
    {
      key: "mobile",
      label: i18n.t("pages.profile.mobile"),
      rules: [{ validator: formValidator(mobileError) }],
    },
    {
      key: "email",
      label: i18n.t("pages.profile.email"),
      rules: [{ validator: formValidator(emailError) }],
    },
    enabledField(),
    {
      key: "mustChangePassword",
      label: i18n.t("system.users.mustChangePassword"),
      type: "switch",
      switchDescriptionOn: i18n.t("system.users.mustChangePasswordOnSummary"),
      switchDescriptionOff: i18n.t("system.users.mustChangePasswordOffSummary"),
      // First-login password change is only meaningful on create / password
      // reset. Hiding it on edit avoids implying the flag can be toggled here.
      hiddenOnEdit: true,
    },
    {
      key: "remark",
      label: i18n.t("common.remark"),
      type: "textarea",
    },
  ];
}

// generateRandomPassword builds a 12+ char password with one guaranteed
// character from each class (upper/lower/digit/symbol), shuffled with
// crypto randomness. Ambiguous glyphs (O0Il1) are excluded.
function generateRandomPassword(minLength: number) {
  const sets = [
    "ABCDEFGHJKMNPQRSTUVWXYZ",
    "abcdefghijkmnpqrstuvwxyz",
    "23456789",
    "!@#$%^&*_-+=?",
  ];
  const length = Math.max(12, minLength);
  const bytes = new Uint32Array(length);
  crypto.getRandomValues(bytes);
  const all = sets.join("");
  const chars = sets.map((set, i) => set[bytes[i] % set.length]);
  while (chars.length < length) {
    chars.push(all[bytes[chars.length] % all.length]);
  }
  for (let i = chars.length - 1; i > 0; i--) {
    const j = bytes[i] % (i + 1);
    [chars[i], chars[j]] = [chars[j], chars[i]];
  }
  return chars.join("");
}

export function UserPage() {
  const { t } = useTranslation();
  const passwordMinLength = useAccessStore(
    (state) => state.userInfo?.passwordMinLength ?? 8,
  );
  const currentUserId = useAccessStore((state) => state.userInfo?.userId);
  const [resetTarget, setResetTarget] = useState<ResourceRecord | null>(null);
  const [previewFile, setPreviewFile] = useState<ResourceRecord | null>(null);
  const {
    detail: userDetail,
    loading: detailLoading,
    open: openUserDetail,
    close: closeUserDetail,
  } = useDetailRecord(getUserApi);
  const [resetSaving, setResetSaving] = useState(false);
  const [resetForm] = Form.useForm();
  const [tenantsTarget, setTenantsTarget] = useState<ResourceRecord | null>(null);
  const [userTenants, setUserTenants] = useState<UserTenant[]>([]);
  const [tenantsLoading, setTenantsLoading] = useState(false);
  const tenantsRequestRef = useRef(0);
  const { items: genderDict } = useDictionaryValues("user_sex");
  // Dictionary value is a string code; the user record stores a SMALLINT.
  // Build both directions once so the table and the form stay in sync.
  const genderNumberLabelMap = useMemo(() => {
    const map: Record<number, string> = {};
    genderDict.forEach((item) => {
      const num = GENDER_CODE_TO_NUMBER[item.value];
      if (num !== undefined) map[num] = item.label;
    });
    return map;
  }, [genderDict]);
  const genderOptions = useMemo<SelectOption[]>(
    () =>
      genderDict
        .map((item) => ({
          label: item.label,
          value: GENDER_CODE_TO_NUMBER[item.value],
        }))
        .filter((option) => typeof option.value === "number"),
    [genderDict],
  );
  const fields = useMemo(
    () => userFields(passwordMinLength, genderOptions),
    [passwordMinLength, genderOptions, i18n.language],
  );
  const openTenants = useCallback(async (record: ResourceRecord) => {
    const requestId = ++tenantsRequestRef.current;
    setTenantsTarget(record);
    setUserTenants([]);
    setTenantsLoading(true);
    try {
      const result = await listUserTenantsApi(Number(record.id));
      if (requestId === tenantsRequestRef.current) {
        setUserTenants(result?.items ?? []);
      }
    } catch {
      if (requestId === tenantsRequestRef.current) setUserTenants([]);
    } finally {
      if (requestId === tenantsRequestRef.current) setTenantsLoading(false);
    }
  }, []);
  const closeTenants = () => {
    tenantsRequestRef.current += 1;
    setTenantsTarget(null);
    setUserTenants([]);
    setTenantsLoading(false);
  };
  const columns = useMemo(
    () =>
      userColumns(
        setPreviewFile,
        (record) => void openTenants(record),
        genderNumberLabelMap,
        (record) => void openUserDetail(record),
      ),
    [genderNumberLabelMap, openTenants, openUserDetail, i18n.language],
  );
  const tenantColumns = useMemo(
    () => [
      {
        title: t("system.users.tenantName"),
        dataIndex: "tenantName",
        width: 180,
        align: "center" as const,
        render: (value: string, row: UserTenant) =>
          value || row.tenantCode || `#${row.tenantId}`,
      },
      {
        title: t("system.users.tenantCode"),
        dataIndex: "tenantCode",
        width: 130,
        align: "center" as const,
      },
      {
        title: t("system.users.tenantStatus"),
        dataIndex: "tenantEnabled",
        width: 110,
        align: "center" as const,
        render: (value: boolean, row: UserTenant) =>
          !row.tenantDeleted && value ? (
            <Tag color="success">{t("system.users.tenantLive")}</Tag>
          ) : (
            <Tag>{t("system.users.tenantUnavailable")}</Tag>
          ),
      },
      {
        title: t("system.users.memberStatus"),
        dataIndex: "memberEnabled",
        width: 110,
        align: "center" as const,
        render: (value: boolean) =>
          value ? (
            <Tag color="success">{t("common.enabled")}</Tag>
          ) : (
            <Tag>{t("common.disabled")}</Tag>
          ),
      },
      {
        title: t("system.users.tenantAdmin"),
        dataIndex: "isTenantAdmin",
        width: 110,
        align: "center" as const,
        render: (value: boolean) =>
          value ? (
            <Tag color="processing">{t("system.users.tenantAdminYes")}</Tag>
          ) : (
            t("system.users.tenantAdminNo")
          ),
      },
      {
        title: t("system.users.joinedAt"),
        dataIndex: "joinedAt",
        width: 170,
        align: "center" as const,
        render: (value: string) => (value ? formatDateTime(value) : "—"),
      },
    ],
    [i18n.language],
  );
  // The platform user console lists every global account. The backend honours
  // this only on the Platform-gated user routes.
  const extraQuery = useMemo(() => ({ allTenants: true }), []);
  const canUnbindSocial = hasAccessByCodes(["system:user:social-unbind"]);
  const extraSearchFilters = useMemo(
    () =>
      accountSearchFilters(t, {
        label: t("common.createdAt"),
        rangeKeys: ["createdFrom", "createdTo"],
      }),
    [t],
  );

  const openReset = (row: ResourceRecord) => {
    setResetTarget(row);
    resetForm.resetFields();
  };
  const closeReset = () => {
    setResetTarget(null);
    resetForm.resetFields();
  };
  const submitReset = async () => {
    if (!resetTarget) return;
    const values = await resetForm.validateFields();
    setResetSaving(true);
    try {
      await resetUserPasswordApi(
        Number(resetTarget.id),
        values.password,
        !!values.mustChangePassword,
      );
      void message.success(t("system.users.passwordReset"));
      closeReset();
    } finally {
      setResetSaving(false);
    }
  };

  // Disabling a global account deactivates it in every tenant at once. The
  // backend guard refuses only when a tenant would lose its LAST active
  // administrator; this confirm surfaces the wider blast radius before the
  // operator commits. Tenant view detail omits other tenancies by design, so
  // the guard stays the only line of defense there.
  const confirmDisableUser = async (
    record: ResourceRecord,
    nextChecked: boolean,
  ) => {
    if (nextChecked) return null;
    try {
      const detail = await getUserApi(Number(record.id));
      const adminTenants = (detail?.adminTenantNames ?? []) as string[];
      if (adminTenants.length === 0) return null;
      return (
        <div>
          <p>{t("system.users.disableAdminDesc")}</p>
          <ul style={{ margin: 0, paddingLeft: 18 }}>
            {adminTenants.map((name) => (
              <li key={name}>{name}</li>
            ))}
          </ul>
        </div>
      );
    } catch {
      // Detail fetch failed: fall through and let the backend guard decide.
      return null;
    }
  };

  const rowActions: RowAction[] = [
    {
      icon: <Eye size={16} />,
      label: t("system.users.detail"),
      onClick: (row) => {
        void openUserDetail(row);
      },
      reload: false,
    },
    {
      icon: <KeyRound size={16} />,
      label: t("system.users.resetPassword"),
      // The backend refuses to reset the built-in super administrator's
      // password (ResetUserPassword excludes is_super_admin). Reset is also
      // tenant-scoped, so users outside the current tenant have no target here.
      // Keep this action disabled so the UI never offers a guaranteed 404.
      disabled: (row) => !!row.isSuperAdmin || !row.tenantMember,
      onClick: (row) => {
        openReset(row);
      },
      reload: false,
    },
  ];

  return (
    <>
      <ResourceCrudPage
        columns={columns}
        createCode="system:user:create"
        defaultValues={{
          gender: 0,
          enabled: true,
          mustChangePassword: true,
        }}
        deleteCode="system:user:delete"
        deleteDisabled={(record) => Number(record.membershipCount ?? 0) > 0}
        deleteDisabledReason={() => t("system.users.deleteBlockedMemberships")}
        drawerExtra={({ editing, reloadDetail, reloadList }) => {
          if (!editing) return null;
          const bindings = Array.isArray(editing.socialBindings)
            ? (editing.socialBindings as UserSocialBinding[])
            : [];
          return (
            <SocialBindingsSection
              bindings={bindings}
              canUnbind={canUnbindSocial}
              user={editing}
              onUnbound={async () => {
                await reloadDetail();
                await reloadList();
              }}
            />
          );
        }}
        endpoint="/system/users"
        extraQuery={extraQuery}
        extraSearchFilters={extraSearchFilters}
        fields={fields}
        loadDetailOnEdit
        // The first-login flag is hidden on edit, so it is not in the form
        // values. Restore it from the loaded record to keep the backend's
        // full-record update from clearing it back to false.
        mapSubmitValues={(values, editing) =>
          editing && typeof editing.mustChangePassword === "boolean"
            ? { ...values, mustChangePassword: editing.mustChangePassword }
            : values
        }
        paged
        protectedField="isSuperAdmin"
        rowActions={rowActions}
        searchMode="submit"
        searchPlaceholder={t("system.users.searchPlaceholder")}
        // Account/password/mobile/email rules reject values the operator has
        // already typed, so the reason has to be readable in the drawer — a
        // placeholder can only carry "required" on an empty control.
        showFieldErrors
        statusSwitchDisabled={(record) =>
          String(record.id) === currentUserId || !record.tenantMember
        }
        statusSwitchConfirm={confirmDisableUser}
        title={t("system.users.title")}
        updateCode="system:user:update"
        updateDisabled={(record) => !record.tenantMember}
      />
      <FilePreviewOverlay
        file={previewFile}
        onClose={() => setPreviewFile(null)}
      />
      <UserDetailDrawer
        detail={userDetail}
        genderNumberLabelMap={genderNumberLabelMap}
        loading={detailLoading}
        open={userDetail !== null}
        onClose={closeUserDetail}
      />
      <Modal
        footer={null}
        open={!!tenantsTarget}
        title={t("system.users.userTenantsTitle", {
          name: String(tenantsTarget?.username ?? ""),
        })}
        width={860}
        onCancel={closeTenants}
      >
        <Table<UserTenant>
          columns={tenantColumns}
          dataSource={userTenants}
          loading={tenantsLoading}
          locale={{ emptyText: t("system.users.userTenantsEmpty") }}
          pagination={false}
          rowKey="tenantId"
          size="small"
        />
      </Modal>
      <Modal
        confirmLoading={resetSaving}
        okText={t("common.confirm")}
        cancelText={t("common.cancel")}
        open={!!resetTarget}
        title={t("system.users.resetPassword")}
        width={560}
        onCancel={closeReset}
        onOk={() => void submitReset()}
      >
        <Form form={resetForm} layout="vertical" preserve={false}>
          <Form.Item label={t("system.users.userAccount")}>
            <Input disabled value={String(resetTarget?.username ?? "")} />
          </Form.Item>
          <Form.Item
            extra={t("system.users.initialPasswordHint")}
            label={t("system.users.newPassword")}
            required
          >
            <div style={{ display: "flex", gap: 8 }}>
              <ValidatedFormItem
                name="password"
                noStyle
                rules={[
                  {
                    validator: formValidator((value) =>
                      passwordError(String(value || ""), passwordMinLength),
                    ),
                  },
                ]}
              >
                <Input.Password
                  autoComplete="new-password"
                  style={{ flex: 1 }}
                />
              </ValidatedFormItem>
              <Button
                type="primary"
                onClick={() => {
                  resetForm.setFieldValue(
                    "password",
                    generateRandomPassword(passwordMinLength),
                  );
                  void resetForm
                    .validateFields(["password"])
                    .catch(() => undefined);
                }}
              >
                {t("system.users.generateRandomPassword")}
              </Button>
            </div>
          </Form.Item>
          <Form.Item
            className="form-switch-setting-item"
            name="mustChangePassword"
            valuePropName="checked"
          >
            <SwitchSettingRow
              descriptionOff={t("system.users.mustChangePasswordOffSummary")}
              descriptionOn={t("system.users.mustChangePasswordOnSummary")}
              title={t("system.users.mustChangePassword")}
            />
          </Form.Item>
        </Form>
      </Modal>
    </>
  );
}
