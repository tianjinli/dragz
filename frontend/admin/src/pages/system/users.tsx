import {
  useMemo,
  useState,
  type ComponentProps,
  type Key,
} from "react";
import { useTranslation } from "react-i18next";
import {
  Button,
  Checkbox,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Tag,
  Tree as AntTree,
  TreeSelect,
  message,
} from "antd";
import {
  FoldVertical,
  KeyRound,
  ShieldCheck,
  UnfoldVertical,
} from "lucide-react";
import {
  getRoleGrantsApi,
  getUserApi,
  listAssignableMenusApi,
  listDepartmentsApi,
  listMenusApi,
  resetUserPasswordApi,
  saveRoleGrantsApi,
  storageFileContentUrl,
  type ResourceRecord,
} from "@/api/system";
import {
  GENDER_CODE_TO_NUMBER,
  useDictionaryValues,
} from "@/hooks/useDictionary";
import { FormDrawer } from "@/components/FormDrawer";
import { FilePreviewOverlay } from "@/components/FilePreviewOverlay";
import { ValidatedFormItem } from "@/components/FormItemLabel";
import { SwitchSettingRow } from "@/components/SwitchSettingRow";
import { UserAvatarCell } from "@/components/UserAvatar";
import {
  ResourceCrudPage,
  normalizeTreeSelectIds,
  reparentOrphanRows,
  selectableTreeRows,
  type ColumnConfig,
  type FieldConfig,
  type RowAction,
  type SelectOption,
} from "@/components/ResourceCrudPage";
import { iconNode } from "@/router/menu-utils";
import { formatDateTime } from "@/utils/format-time";
import {
  buildMenuTree,
  menuTreeExpandableKeys,
  menuTreeNumericKeys,
  type MenuTreeNode,
} from "@/utils/menuTree";
import i18n from "@/i18n";
import { useAccessStore } from "@/stores/access";
import {
  emailError,
  formValidator,
  mobileError,
  passwordError,
  usernameError,
} from "@/utils/user-validation";

const Tree = (props: ComponentProps<typeof AntTree>) => (
  <AntTree expandAction="doubleClick" {...props} />
);

function statusField(labelKey = "common.status"): FieldConfig {
  return {
    key: "status",
    label: i18n.t(labelKey),
    numeric: true,
    type: "switch",
  };
}

/** Created-at columns use the configured `system.dateTimeFormat`. */
function createdAtColumn(): ColumnConfig {
  return {
    title: i18n.t("common.createdAt"),
    dataIndex: "createdAt",
    width: 180,
    render: (value) =>
      value == null || value === ""
        ? null
        : formatDateTime(value as string | number | Date),
  };
}


function userColumns(
  onPreviewAvatar: (file: ResourceRecord) => void,
  genderNumberLabelMap: Record<number, string>,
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
    },
    {
      title: i18n.t("common.status"),
      dataIndex: "status",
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
    statusField(),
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
  const [resetSaving, setResetSaving] = useState(false);
  const [resetForm] = Form.useForm();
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
  const columns = useMemo(
    () => userColumns(setPreviewFile, genderNumberLabelMap),
    [genderNumberLabelMap, i18n.language],
  );
  // The platform user console lists every global account. The backend honours
  // this only on the Platform-gated user routes.
  const extraQuery = useMemo(() => ({ allTenants: true }), []);
  const extraSearchFilters = useMemo(
    () => [
      {
        key: "createdAt",
        label: t("common.createdAt"),
        options: [],
        type: "dateRange" as const,
        rangeKeys: ["createdFrom", "createdTo"] as [string, string],
        inputReadOnly: true,
        // Fits `YYYY-MM-DD 至 YYYY-MM-DD` without ellipsis; keep compact.
        width: 244,
      },
    ],
    [i18n.language],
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
          status: 1,
          mustChangePassword: true,
        }}
        deleteCode="system:user:delete"
        deleteDisabled={(record) => Number(record.membershipCount ?? 0) > 0}
        deleteDisabledReason={() => t("system.users.deleteBlockedMemberships")}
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

function treeOptions(
  items: ResourceRecord[],
  currentIds: Iterable<number> = [],
): Array<{
  children?: ReturnType<typeof treeOptions>;
  disabled?: boolean;
  label: string;
  value: number;
}> {
  const rows = selectableTreeRows(items, currentIds);
  const build = (parentId: number): ReturnType<typeof treeOptions> =>
    rows
      .filter(({ row }) => Number(row.parentId || 0) === parentId)
      .map(({ row: item, disabled }) => {
        const children = build(Number(item.id));
        return {
          label: `${String(item.name)}${disabled ? ` · ${i18n.t("common.disabledOption")}` : ""}`,
          value: Number(item.id),
          ...(disabled ? { disabled: true } : {}),
          ...(children.length ? { children } : {}),
        };
      });
  return build(0);
}

/** Keep assignable + already-granted menus and the ancestors that give them shape. */
function menuGrantPickerMenus(
  menus: ResourceRecord[],
  assignableIds: Set<number>,
  currentIds: Iterable<number>,
): ResourceRecord[] {
  const byId = new Map(menus.map((menu) => [Number(menu.id), menu]));
  const keep = new Set<number>();
  for (const id of [...assignableIds, ...currentIds]) {
    let cursor = Number(id);
    const seen = new Set<number>();
    while (cursor > 0 && byId.has(cursor) && !seen.has(cursor)) {
      seen.add(cursor);
      keep.add(cursor);
      cursor = Number(byId.get(cursor)?.parentId || 0);
    }
  }
  return menus.filter((menu) => keep.has(Number(menu.id)));
}

function menuGrantTreeOptions(
  items: ResourceRecord[],
  currentIds: Iterable<number> = [],
  assignableIds?: Set<number>,
): MenuTreeNode[] {
  // Keep already-granted rows even when the menu or its plugin was disabled;
  // status is a display flag, not a revocation. Their ancestors stay in the
  // tree so the enabled children remain reachable. assignableIds mirrors the
  // plan picker: only live rows under enabled plugins can be newly checked.
  type GrantMenu = ResourceRecord & { disabled?: boolean };
  const current = [...currentIds]
    .map(Number)
    .filter((id) => Number.isFinite(id) && id > 0);
  const pickerMenus = assignableIds
    ? menuGrantPickerMenus(items, assignableIds, current)
    : items;
  const rows: GrantMenu[] = selectableTreeRows(pickerMenus, current).map(
    ({ row, disabled }) => {
      const id = Number(row.id);
      const notAssignable = !!assignableIds && !assignableIds.has(id);
      return {
        ...row,
        disabled: disabled || notAssignable,
      };
    },
  );
  return buildMenuTree(reparentOrphanRows(rows), {
    // disableCheckbox (not disabled) keeps grandfathered checks visible while
    // blocking new picks — same pattern as the plan menu ceiling tree.
    disableCheckbox: (item) => !!item.disabled,
    title: (item) => {
      const icon = String(item.icon || "");
      const isButton = item.type === "button";
      return (
        <span className="role-grant-tree-title">
          {icon ? iconNode(icon) : null}
          <span>{String(item.name)}</span>
          {item.disabled ? (
            <span className="role-grant-tree-disabled">
              {i18n.t("common.disabledOption")}
            </span>
          ) : null}
          {isButton ? (
            <Tag className="role-grant-tree-button">
              {i18n.t("system.users.button")}
            </Tag>
          ) : null}
          {isButton ? (
            <span className="role-grant-tree-code">{String(item.code)}</span>
          ) : null}
        </span>
      );
    },
  });
}

function numericCheckedKeys(keys: Key[]): number[] {
  return keys
    .map((key) => Number(key))
    .filter((key) => Number.isFinite(key) && key > 0);
}

function expandSelectedMenuIds(
  items: ResourceRecord[],
  selectedIds: unknown[],
): number[] {
  const selected = new Set(
    selectedIds
      .map((id) => Number(id))
      .filter((id) => Number.isFinite(id) && id > 0),
  );
  const byParent = items.reduce((map, item) => {
    const parentId = Number(item.parentId || 0);
    map.set(parentId, [...(map.get(parentId) || []), Number(item.id)]);
    return map;
  }, new Map<number, number[]>());
  const parentById = items.reduce((map, item) => {
    map.set(Number(item.id), Number(item.parentId || 0));
    return map;
  }, new Map<number, number>());
  const visit = (id: number) => {
    selected.add(id);
    for (const childId of byParent.get(id) || []) visit(childId);
  };
  for (const id of Array.from(selected)) {
    for (
      let parentId = parentById.get(id) || 0;
      parentId > 0;
      parentId = parentById.get(parentId) || 0
    )
      selected.add(parentId);
    visit(id);
  }
  return Array.from(selected);
}

function RoleGrantTree({
  treeData,
  value = [],
  onChange,
}: {
  onChange?: (value: number[]) => void;
  treeData: MenuTreeNode[];
  value?: Key[];
}) {
  const { t } = useTranslation();
  const [expandedKeys, setExpandedKeys] = useState<Key[] | null>(null);
  const expandableKeys = useMemo(
    () => menuTreeExpandableKeys(treeData),
    [treeData],
  );
  const expanded = expandedKeys ?? expandableKeys;
  const allKeys = useMemo(() => menuTreeNumericKeys(treeData), [treeData]);
  // Select-all only toggles checkable nodes so grandfathered/disabled rows are
  // neither force-checked nor wiped when the operator clears the tree.
  const checkableKeys = useMemo(() => {
    const collect = (nodes: MenuTreeNode[]): number[] =>
      nodes.flatMap((node) => [
        ...(node.disableCheckbox || node.disabled ? [] : [node.key]),
        ...(node.children ? collect(node.children) : []),
      ]);
    return collect(treeData);
  }, [treeData]);
  const allSelected =
    checkableKeys.length > 0 &&
    checkableKeys.every((key) => value.includes(key));
  const allExpanded =
    expandableKeys.length > 0 &&
    expandableKeys.every((key) => expanded.includes(key));
  return (
    <div className="role-grant-tree-wrapper">
      <Space className="role-grant-tree-actions" size={16}>
        <Checkbox
          checked={allSelected}
          onChange={(event) => {
            if (event.target.checked) {
              onChange?.(
                Array.from(new Set([...value.map(Number), ...checkableKeys])),
              );
              return;
            }
            const drop = new Set(checkableKeys);
            onChange?.(
              value.map(Number).filter((key) => !drop.has(key)),
            );
          }}
        >
          {t("system.users.selectAll")}
        </Checkbox>
        <Button
          type="link"
          size="small"
          icon={
            allExpanded ? (
              <FoldVertical size={14} />
            ) : (
              <UnfoldVertical size={14} />
            )
          }
          onClick={() => setExpandedKeys(allExpanded ? [] : expandableKeys)}
        >
          {allExpanded
            ? t("system.users.collapse")
            : t("common.expand")}
        </Button>
      </Space>
      <div className="role-grant-tree">
        <Tree
          blockNode
          checkable
          checkedKeys={value}
          expandedKeys={expanded}
          selectable={false}
          treeData={treeData}
          onCheck={(keys) =>
            onChange?.(
              numericCheckedKeys(Array.isArray(keys) ? keys : keys.checked),
            )
          }
          onExpand={(keys) => setExpandedKeys([...keys])}
        />
      </div>
    </div>
  );
}

/** sys_role.data_scope enum: 0 ALL, 1 SELF, 2 DEPT, 3 DEPT_AND_CHILDREN, 4 CUSTOM. */
const ROLE_DATA_SCOPE_CUSTOM = 4;

function dataScopeOptions(): SelectOption[] {
  return [
    { label: i18n.t("system.users.dataScopeAll"), value: 0 },
    { label: i18n.t("system.users.dataScopeSelf"), value: 1 },
    { label: i18n.t("system.users.dataScopeDept"), value: 2 },
    {
      label: i18n.t("system.users.dataScopeDeptChildren"),
      value: 3,
    },
    { label: i18n.t("system.users.dataScopeCustom"), value: 4 },
  ] satisfies SelectOption[];
}

function roleColumns(): ColumnConfig[] {
  return [
    { title: i18n.t("system.users.roleName"), dataIndex: "name", width: 180 },
    { title: i18n.t("system.users.roleCode"), dataIndex: "code", width: 160 },
    {
      title: i18n.t("system.users.dataScope"),
      dataIndex: "dataScope",
      width: 160,
      labelMap: Object.fromEntries(
        dataScopeOptions().map((option) => [String(option.value), option.label]),
      ),
    },
    { title: i18n.t("system.users.userCount"), dataIndex: "userCount", width: 100 },
    { title: i18n.t("common.status"), dataIndex: "status", width: 90 },
    { title: i18n.t("common.remark"), dataIndex: "remark", width: 160 },
    createdAtColumn(),
  ];
}

function roleFields(): FieldConfig[] {
  return [
    { key: "name", label: i18n.t("system.users.roleName"), required: true },
    { key: "code", label: i18n.t("system.users.roleCode"), required: true },
    {
      key: "dataScope",
      label: i18n.t("system.users.dataScope"),
      // SCOPE-008: audit logs and online sessions stay tenant-wide on purpose;
      // the note makes that boundary explicit so a scoped operator does not
      // assume the log pages are filtered too.
      extra: i18n.t("system.users.dataScopeBoundaryNote"),
      type: "select",
      required: true,
      options: dataScopeOptions(),
      selectAsDropdown: true,
      showSearch: false,
    },
    {
      key: "departmentIds",
      label: i18n.t("system.users.departmentField"),
      type: "tree-select",
      mode: "multiple",
      showSearch: false,
      treeCheckable: false,
      treeCheckStrictly: true,
      dependencies: ["dataScope"],
      visibleWhen: (get) => get("dataScope") === ROLE_DATA_SCOPE_CUSTOM,
      optionLoader: async ({ editing }) => {
        const keep = new Set(
          (Array.isArray(editing?.departmentIds) ? editing.departmentIds : [])
            .map(Number)
            .filter((id) => Number.isFinite(id) && id > 0),
        );
        return selectableTreeRows(await listDepartmentsApi(), keep).map(
          ({ row: item, disabled }) => ({
            label: `${String(item.name)}${disabled ? ` · ${i18n.t("common.disabledOption")}` : ""}`,
            parentId: Number(item.parentId || 0),
            value: item.id,
            disabled,
          }),
        );
      },
      rules: ({ getFieldValue }) => [
        {
          validator: async (_rule, value) => {
            if (getFieldValue("dataScope") !== ROLE_DATA_SCOPE_CUSTOM) return;
            const ids = normalizeTreeSelectIds(value);
            if (!ids.length) {
              throw new Error(
                i18n.t("common.selectPlaceholder", {
                  label: i18n.t("system.users.departmentField"),
                }),
              );
            }
          },
        },
      ],
    },
    statusField(),
    {
      key: "remark",
      label: i18n.t("common.remark"),
      type: "textarea",
    },
  ];
}

export function RolePage() {
  const { t } = useTranslation();
  const [grant, setGrant] = useState<ResourceRecord | null>(null);
  const [grantValues, setGrantValues] = useState<Record<string, unknown>>({});
  const columns = useMemo(() => roleColumns(), [i18n.language]);
  const fields = useMemo(() => roleFields(), [i18n.language]);
  const [grantForm] = Form.useForm();
  const grantDataScope = Form.useWatch("dataScope", grantForm);
  const [menuResources, setMenuResources] = useState<ResourceRecord[]>([]);
  const [menuTree, setMenuTree] = useState<MenuTreeNode[]>([]);
  const [departments, setDepartments] = useState<
    ReturnType<typeof treeOptions>
  >([]);

  const openGrant = async (row: ResourceRecord) => {
    // Full catalog keeps disabled ancestors for tree shape; assignable decides
    // which nodes can be newly bound — same split as the plan menu picker.
    const [value, menus, assignable, depts] = await Promise.all([
      getRoleGrantsApi(row.id),
      listMenusApi(),
      listAssignableMenusApi(),
      listDepartmentsApi(),
    ]);
    const currentMenuIds = Array.isArray(value?.menuIds)
      ? value.menuIds.map((id) => Number(id))
      : [];
    const assignableIds = new Set(
      assignable.map((menu) => Number(menu.id)),
    );
    setGrant(row);
    setGrantValues(value);
    grantForm.setFieldsValue(value);
    setMenuResources(menus);
    setMenuTree(menuGrantTreeOptions(menus, currentMenuIds, assignableIds));
    setDepartments(treeOptions(depts, normalizeTreeSelectIds(value?.departmentIds)));
  };

  const saveGrant = async () => {
    if (!grant) return;
    const value = await grantForm.validateFields();
    const departmentIds = normalizeTreeSelectIds(value.departmentIds);
    await saveRoleGrantsApi(grant.id, {
      ...value,
      departmentIds:
        value.dataScope === ROLE_DATA_SCOPE_CUSTOM ? departmentIds : [],
      menuIds: expandSelectedMenuIds(menuResources, value.menuIds || []),
    });
    setGrant(null);
    void message.success(t("system.users.grantUpdated"));
  };

  const rowActions: RowAction[] = [
    {
      icon: <ShieldCheck size={16} />,
      label: t("system.users.grant"),
      disabled: (row) => !!row.isSystem,
      reload: false,
      onClick: (row) => void openGrant(row),
    },
  ];

  return (
    <>
      <ResourceCrudPage
        columns={columns}
        createCode="system:role:create"
        defaultValues={{ dataScope: 1, departmentIds: [], sort: 0, status: 1 }}
        deleteCode="system:role:delete"
        endpoint="/system/roles"
        enrichRecordOnEdit={async (record) => {
          const grants = await getRoleGrantsApi(Number(record.id));
          return {
            ...record,
            departmentIds: Array.isArray(grants.departmentIds)
              ? grants.departmentIds
              : [],
          };
        }}
        fields={fields}
        mapSubmitValues={(values) => {
          const dataScope = Number(values.dataScope);
          const departmentIds = normalizeTreeSelectIds(values.departmentIds);
          return {
            ...values,
            departmentIds:
              dataScope === ROLE_DATA_SCOPE_CUSTOM ? departmentIds : [],
          };
        }}
        protectedField="isSystem"
        rowActions={rowActions}
        searchMode="local-submit"
        title={t("pages.profile.role")}
        updateCode="system:role:update"
      />
      <FormDrawer
        form={grantForm}
        initialValues={grantValues}
        open={!!grant}
        title={t("system.users.roleGrant")}
        width={720}
        okText={t("common.save")}
        onClose={() => setGrant(null)}
        onOk={saveGrant}
      >
        <Form
          key={grant ? `grant-${grant.id}` : "grant-closed"}
          form={grantForm}
          initialValues={grantValues}
          layout="vertical"
          preserve={false}
        >
          <Form.Item
            name="dataScope"
            label={t("system.users.dataScopeRange")}
          >
            <Select
              showSearch={false}
              options={[
                { label: t("system.users.dataScopeAll"), value: 0 },
                {
                  label: t("system.users.dataScopeSelfData"),
                  value: 1,
                },
                {
                  label: t("system.users.dataScopeDeptData"),
                  value: 2,
                },
                {
                  label: t("system.users.dataScopeDeptChildren"),
                  value: 3,
                },
                {
                  label: t("system.users.dataScopeCustom"),
                  value: 4,
                },
              ]}
            />
          </Form.Item>
          {grantDataScope === ROLE_DATA_SCOPE_CUSTOM && (
            <ValidatedFormItem
              getValueFromEvent={normalizeTreeSelectIds}
              isEmptyValue={(value) =>
                !Array.isArray(value) || value.length === 0
              }
              label={t("system.users.grantDepartments")}
              name="departmentIds"
              rules={[
                {
                  validator: async (_rule, value) => {
                    const ids = normalizeTreeSelectIds(value);
                    if (!ids.length) {
                      throw new Error(
                        t("common.selectPlaceholder", {
                          label: t("system.users.grantDepartments"),
                        }),
                      );
                    }
                  },
                },
              ]}
            >
              <TreeSelect
                allowClear
                className="full-width"
                classNames={{
                  popup: { root: "department-tree-select-dropdown" },
                }}
                multiple
                showSearch={false}
                treeData={departments}
                treeDefaultExpandAll
                treeNodeFilterProp="label"
                treeNodeLabelProp="label"
                treeTitleRender={(node) => (
                  <span className="department-tree-title">
                    <span>{String(node.label)}</span>
                  </span>
                )}
              />
            </ValidatedFormItem>
          )}
          <Form.Item
            name="menuIds"
            label={t("system.users.menusAndButtons")}
          >
            <RoleGrantTree treeData={menuTree} />
          </Form.Item>
        </Form>
      </FormDrawer>
    </>
  );
}
