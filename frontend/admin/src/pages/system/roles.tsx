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
  Select,
  Space,
  Tag,
  Tree as AntTree,
  TreeSelect,
  message,
} from "antd";
import {
  FoldVertical,
  ShieldCheck,
  UnfoldVertical,
} from "lucide-react";
import {
  getRoleGrantsApi,
  listAssignableMenusApi,
  listDepartmentOptionsApi,
  listMenusApi,
  saveRoleGrantsApi,
  type ResourceRecord,
} from "@/api/system";
import { FormDrawer } from "@/components/FormDrawer";
import { ValidatedFormItem } from "@/components/FormItemLabel";
import { menuLabel, permLabel } from "@/utils/preset-labels";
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
import {
  buildMenuTree,
  menuTreeExpandableKeys,
  type MenuTreeNode,
} from "@/utils/menuTree";
import i18n from "@/i18n";
import { createdAtColumn, enabledField } from "./resource-page";

const Tree = (props: ComponentProps<typeof AntTree>) => (
  <AntTree expandAction="doubleClick" {...props} />
);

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
  type GrantMenu = ResourceRecord & {
    disabled?: boolean;
    outOfPermissionRange?: boolean;
  };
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
        // An enabled row missing from the assignable list is outside the
        // caller's own permission range, not merely disabled.
        outOfPermissionRange: notAssignable && !disabled,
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
      // Buttons carry a permission code (perm.<code> keys); pages and
      // directories carry a menu code (menu.<code>). The stored Chinese name
      // is the fallback for both.
      const label = isButton
        ? permLabel(String(item.code), String(item.name))
        : menuLabel(String(item.code), String(item.name));
      return (
        <span className="role-grant-tree-title">
          {icon ? iconNode(icon) : null}
          <span>{label}</span>
          {item.disabled ? (
            <span className="role-grant-tree-disabled">
              {i18n.t(
                item.outOfPermissionRange
                  ? "system.users.outOfPermissionRange"
                  : "common.disabledOption",
              )}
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
  assignableIds?: Set<number>,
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
    for (const childId of byParent.get(id) || []) {
      // Expanding a checked parent must not pull in children the caller
      // cannot grant (disabled or outside its own permission range).
      if (assignableIds && !assignableIds.has(childId)) continue;
      visit(childId);
    }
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
    { title: i18n.t("common.status"), dataIndex: "enabled", width: 90 },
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
        return selectableTreeRows(await listDepartmentOptionsApi(), keep).map(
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
    enabledField(),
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
  const [menuAssignableIds, setMenuAssignableIds] = useState<Set<number>>(new Set());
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
      listDepartmentOptionsApi(),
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
    setMenuAssignableIds(assignableIds);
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
      menuIds: expandSelectedMenuIds(
        menuResources,
        value.menuIds || [],
        menuAssignableIds,
      ),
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
        defaultValues={{ dataScope: 1, departmentIds: [], sort: 0, enabled: true }}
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
        // Disabling a role revokes every holder's permissions immediately (the
        // permission SQL filters enabled roles), so the confirm names that
        // blast radius before the operator commits. System roles never get
        // here: protectedField keeps their switch disabled.
        statusSwitchConfirm={(record, nextChecked) =>
          nextChecked
            ? null
            : t("system.users.roleDisableHint", {
                name: String(record.name ?? record.code ?? record.id),
                count: Number(record.userCount ?? 0),
              })
        }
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
