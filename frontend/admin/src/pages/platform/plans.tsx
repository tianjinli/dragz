import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Button,
  Card,
  Checkbox,
  Descriptions,
  Drawer,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Switch,
  Tag,
  Tooltip,
  Tree as AntTree,
  message,
} from "antd";
import {
  ArrowLeft,
  CircleAlert,
  Eye,
  FoldVertical,
  History,
  Pencil,
  Plus,
  RotateCcw,
  Search,
  UnfoldVertical,
} from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  createPlan,
  listPlanVersions,
  listPlans,
  updatePlan,
  updatePlanEnabled,
  type PlanEntitlement,
  type PlanVersion,
  type PlanWrite,
  type PlatformPlan,
} from "@/api/platform";
import {
  listAssignableMenusApi,
  listMenusApi,
  type ResourceRecord,
} from "@/api/system";
import { FormDrawer } from "@/components/FormDrawer";
import { ListPagePanel } from "@/components/ListPagePanel";
import { NumberStepper } from "@/components/NumberStepper";
import { Page } from "@/components/Page";
import {
  ENABLED_OPTIONS,
  isEnabled,
  reparentOrphanRows,
} from "@/components/ResourceCrudPage";
import { TableActionGroup, actionColumnWidth } from "@/components/TableActionGroup";
import { TablePanel } from "@/components/TablePanel";
import { useAccessStore } from "@/stores/access";
import { iconNode } from "@/router/menu-utils";
import { menuLabel, permLabel } from "@/utils/preset-labels";
import {
  buildMenuTree,
  menuTreeExpandableKeys,
  type MenuTreeNode,
} from "@/utils/menuTree";
import { formatDateTime } from "@/utils/format-time";
import { allFieldPlaceholder } from "@/utils/placeholders";
import { normalizeListColumns } from "@/utils/table-columns";
import { SuperAdminDenied } from "./super-admin";

interface PlanFormValues extends Record<string, unknown> {
  code: string;
  name: string;
  remark?: string;
  enabled: boolean;
  sort: number;
  /** 0 means the plan does not cap seats. */
  seats: number;
  /** Storage cap shown in GB; 0 means unlimited. */
  storageGb: number;
  menus: number[];
}

const CODE_PATTERN = /^[A-Za-z0-9_-]+$/;
const GIB = 1024 ** 3;

/**
 * The picker shows every assignable row plus the ancestors that give the tree
 * its shape. An ancestor can be disabled (or owned by a disabled plugin): it
 * stays in the tree as a structural, non-bindable node so its enabled children
 * do not disappear. The plan is the tenant's ceiling, so an operator may hand
 * it a single button without the rest of that page.
 *
 * The platform console subtree is dropped. Those pages write tables without a
 * tenant_id and their routes are Platform-gated, so the API refuses to bind
 * them; offering them here would only produce a 400 after the form is filled.
 */
function planPickerMenus(
  menus: ResourceRecord[],
  assignableIds: Set<number>,
  currentIds: Iterable<number> = [],
): ResourceRecord[] {
  const excluded = platformMenuIds(menus);
  const byId = new Map(menus.map((menu) => [Number(menu.id), menu]));
  const keep = new Set<number>();
  // Assignable rows plus already-bound ids (even when disabled / plugin-off)
  // and the ancestors that give the tree its shape — same grandfather rule as
  // the role grant picker.
  for (const id of [...assignableIds, ...currentIds]) {
    const start = Number(id);
    if (!Number.isFinite(start) || start <= 0) continue;
    if (excluded.has(start) || !byId.has(start)) continue;
    const seen = new Set<number>();
    for (let cursor = start; cursor > 0 && !seen.has(cursor); ) {
      if (excluded.has(cursor) || !byId.has(cursor)) break;
      seen.add(cursor);
      keep.add(cursor);
      cursor = Number(byId.get(cursor)?.parentId || 0);
    }
  }
  return menus.filter(
    (menu) => keep.has(Number(menu.id)) && !excluded.has(Number(menu.id)),
  );
}

/** The `platform` directory and everything below it. */
function platformMenuIds(menus: ResourceRecord[]): Set<number> {
  const excluded = new Set<number>();
  const roots = menus.filter((menu) => String(menu.code) === "platform");
  const queue = roots.map((menu) => Number(menu.id));
  while (queue.length) {
    const id = queue.shift() as number;
    if (excluded.has(id)) continue;
    excluded.add(id);
    for (const menu of menus) {
      if (Number(menu.parentId) === id) queue.push(Number(menu.id));
    }
  }
  return excluded;
}

const RESERVED_QUOTA_KEYS = new Set(["quota.seats", "quota.storage_bytes"]);

export function PlatformPlansPage() {
  const isSuperAdmin = useAccessStore((state) => !!state.userInfo?.isSuperAdmin);
  if (!isSuperAdmin) return <SuperAdminDenied />;
  return <PlanCatalog />;
}

function PlanCatalog() {
  const { t } = useTranslation();
  const [items, setItems] = useState<PlatformPlan[]>([]);
  const [menus, setMenus] = useState<ResourceRecord[]>([]);
  const [assignableMenus, setAssignableMenus] = useState<ResourceRecord[]>([]);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [pending, setPending] = useState<string>();
  const [createOpen, setCreateOpen] = useState(false);
  const [editing, setEditing] = useState<PlatformPlan>();
  const [versionPlan, setVersionPlan] = useState<PlatformPlan>();
  const [keywordDraft, setKeywordDraft] = useState("");
  const [enabledDraft, setEnabledDraft] = useState<boolean>();
  const [keywordFilter, setKeywordFilter] = useState("");
  const [enabledFilter, setEnabledFilter] = useState<boolean>();
  const [createForm] = Form.useForm<PlanFormValues>();
  const [editForm] = Form.useForm<PlanFormValues>();

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setItems(await listPlans({ keyword: keywordFilter }));
    } catch {
      setItems([]);
    } finally {
      setLoading(false);
    }
  }, [keywordFilter]);

  const loadMenus = useCallback(async () => {
    // The full catalog supplies disabled ancestors for tree shape; the
    // assignable subset decides which nodes can actually be bound.
    try {
      const [catalog, assignable] = await Promise.all([
        listMenusApi(),
        listAssignableMenusApi(),
      ]);
      setMenus(catalog);
      setAssignableMenus(assignable);
    } catch {
      setMenus([]);
      setAssignableMenus([]);
    }
  }, []);

  useEffect(() => {
    void load();
    void loadMenus();
  }, [load, loadMenus]);

  const assignableMenuIds = useMemo(
    () => new Set(assignableMenus.map((menu) => Number(menu.id))),
    [assignableMenus],
  );
  const currentPlanMenuIds = useMemo(
    () => (editing?.menus ?? []).map(Number).filter((id) => id > 0),
    [editing],
  );
  const pickerMenus = useMemo(
    () => planPickerMenus(menus, assignableMenuIds, currentPlanMenuIds),
    [menus, assignableMenuIds, currentPlanMenuIds],
  );
  const pickerMenuIds = assignableMenuIds;
  // A retired menu is absent from the catalog (its row is soft deleted), while
  // a disabled menu is still present there. Only the latter is grandfathered:
  // keeping a retired id would submit a menu the API rejects as nonexistent.
  const catalogMenuIds = useMemo(
    () => new Set(menus.map((menu) => Number(menu.id))),
    [menus],
  );
  const excludedMenuIds = useMemo(() => platformMenuIds(menus), [menus]);
  const preservedPlanMenuIds = useMemo(
    () =>
      new Set(
        currentPlanMenuIds.filter(
          (id) => catalogMenuIds.has(id) && !excludedMenuIds.has(id),
        ),
      ),
    [currentPlanMenuIds, catalogMenuIds, excludedMenuIds],
  );
  /**
   * Keep assignable selections and already-bound rows (grandfathered when the
   * menu or plugin was disabled later). Platform console ids still drop —
   * they are not in the tree and the API refuses them.
   */
  const boundToPicker = useCallback(
    (ids?: number[]) =>
      (ids ?? []).filter(
        (id) =>
          pickerMenuIds.has(Number(id)) || preservedPlanMenuIds.has(Number(id)),
      ),
    [pickerMenuIds, preservedPlanMenuIds],
  );
  /**
   * The workbench is granted to every signed-in member regardless of plan, so
   * the tree locks it on: always checked, never togglable.
   */
  const requiredMenuIds = useMemo(
    () =>
      pickerMenus
        .filter(
          (menu) =>
            String(menu.code) === "dashboard" && pickerMenuIds.has(Number(menu.id)),
        )
        .map((menu) => Number(menu.id)),
    [pickerMenus, pickerMenuIds],
  );
  const withRequiredMenus = useCallback(
    (ids?: number[]) => Array.from(new Set([...(ids ?? []), ...requiredMenuIds])),
    [requiredMenuIds],
  );
  /**
   * Every assignable row is checkable, buttons included. Disabled ancestors
   * are structural only; required rows are locked on because the bound
   * resolver adds them regardless of what the form says.
   */
  const treeData = useMemo(
    () =>
      buildMenuTree(reparentOrphanRows(pickerMenus), {
        disableCheckbox: (item) =>
          requiredMenuIds.includes(Number(item.id)) ||
          !pickerMenuIds.has(Number(item.id)),
        title: (item) => {
          const icon = String(item.icon || "");
          const isButton = String(item.type) === "button";
          const structural = !pickerMenuIds.has(Number(item.id));
          // Same code-based mapping as the role grant tree: built-in pages and
          // buttons follow the interface language, custom rows keep the
          // stored name as fallback.
          const label = isButton
            ? permLabel(String(item.code ?? ""), String(item.name ?? ""))
            : menuLabel(String(item.code ?? ""), String(item.name ?? ""));
          return (
            <span className="role-grant-tree-title">
              {icon ? iconNode(icon) : null}
              <span>{label}</span>
              {structural ? (
                <span className="role-grant-tree-disabled">
                  {t("common.disabledOption")}
                </span>
              ) : null}
              {isButton ? (
                <Tag className="role-grant-tree-button">
                  {t("system.users.button")}
                </Tag>
              ) : null}
              {isButton ? (
                <span className="role-grant-tree-code">{String(item.code)}</span>
              ) : null}
            </span>
          );
        },
      }),
    [pickerMenus, pickerMenuIds, requiredMenuIds, t],
  );

  const filteredItems = useMemo(
    () =>
      items.filter((item) => {
        if (enabledFilter === true || enabledFilter === false) {
          return isEnabled(item.enabled) === enabledFilter;
        }
        return true;
      }),
    [items, enabledFilter],
  );

  const applySearch = () => {
    setKeywordFilter(keywordDraft.trim());
    setEnabledFilter(enabledDraft);
  };

  const resetSearch = () => {
    setKeywordDraft("");
    setEnabledDraft(undefined);
    setKeywordFilter("");
    setEnabledFilter(undefined);
  };

  const toggleStatus = async (row: PlatformPlan, next: boolean) => {
    const key = `${row.id}:enabled`;
    setPending(key);
    try {
      await updatePlanEnabled(row.id, next);
      void message.success(t("platform.statusUpdated"));
      await load();
    } catch {
      await load();
    } finally {
      setPending(undefined);
    }
  };

  const submitCreate = async () => {
    let values: PlanFormValues;
    try {
      values = await createForm.validateFields();
    } catch {
      return;
    }
    setSaving(true);
    try {
      await createPlan(
        toPlanWrite(
          { ...EMPTY_PLAN_VALUES, ...values, menus: withRequiredMenus(boundToPicker(values.menus)) },
          values.code.trim(),
        ),
      );
      void message.success(t("platform.planCreated"));
      setCreateOpen(false);
      await load();
    } catch {
      /* interceptor surfaces the message */
    } finally {
      setSaving(false);
    }
  };

  const submitEdit = async () => {
    if (!editing) return;
    let values: PlanFormValues;
    try {
      values = await editForm.validateFields();
    } catch {
      return;
    }
    const nextMenus = withRequiredMenus(boundToPicker(values.menus));
    const removed = boundToPicker(editing.menus).filter(
      (id) => !nextMenus.includes(id),
    );
    if (removed.length > 0) {
      const confirmed = await new Promise<boolean>((resolve) => {
        Modal.confirm({
          title: t("platform.menuRemovalTitle"),
          content: t("platform.menuRemovalContent", { count: removed.length }),
          okText: t("common.confirm"),
          okButtonProps: { danger: true },
          cancelText: t("common.cancel"),
          onOk: () => resolve(true),
          onCancel: () => resolve(false),
        });
      });
      if (!confirmed) return;
    }
    setSaving(true);
    try {
      await updatePlan(
        editing.id,
        toPlanWrite(
          { ...planFormValues(editing), ...values, menus: nextMenus },
          editing.code,
          advancedQuotas(editing.entitlements),
        ),
      );
      void message.success(t("platform.planUpdated"));
      setEditing(undefined);
      await load();
    } catch {
      /* interceptor surfaces the message */
    } finally {
      setSaving(false);
    }
  };

  return (
    <Page title={t("platform.plansTitle")}>
      <Card className="table-card fit-list">
        <ListPagePanel
          title={t("platform.plansList")}
          toolbar={{
            actions: (
              <Tooltip title={t("common.add")}>
                <Button
                  aria-label={t("common.add")}
                  icon={<Plus size={16} />}
                  type="primary"
                  onClick={() => setCreateOpen(true)}
                />
              </Tooltip>
            ),
            search: (
              <Space wrap>
                <Input
                  allowClear
                  placeholder={t("platform.planKeywordPlaceholder")}
                  style={{ width: 200 }}
                  value={keywordDraft}
                  onChange={(event) => setKeywordDraft(event.target.value)}
                  onPressEnter={applySearch}
                />
                <Select
                  allowClear
                  options={ENABLED_OPTIONS()}
                  placeholder={allFieldPlaceholder(t("common.status"))}
                  style={{ width: 120 }}
                  value={enabledDraft}
                  onChange={(value) => setEnabledDraft(value)}
                />
                <Tooltip title={t("crud.query")}>
                  <Button
                    aria-label={t("crud.query")}
                    icon={<Search size={16} />}
                    type="primary"
                    onClick={applySearch}
                  />
                </Tooltip>
                <Tooltip title={t("common.reset")}>
                  <Button
                    aria-label={t("common.reset")}
                    icon={<RotateCcw size={16} />}
                    onClick={resetSearch}
                  />
                </Tooltip>
              </Space>
            ),
          }}
        >
          <TablePanel
            className="list-page-table"
            bordered
            sticky
            scroll={{ x: "max-content" }}
            rowKey="id"
            loading={loading}
            pagination={false}
            dataSource={filteredItems}
            columns={normalizeListColumns<PlatformPlan>([
              { title: t("platform.planName"), dataIndex: "name", width: 180 },
              { title: t("platform.planCode"), dataIndex: "code", width: 140 },
              {
                title: t("platform.planVersion"),
                dataIndex: "version",
                width: 80,
                render: (value: number | undefined) => (value ? `v${value}` : "—"),
              },
              {
                title: t("platform.seats"),
                dataIndex: "seats",
                width: 120,
                align: "right",
                render: (value: number) => limitText(value, t("platform.unlimited")),
              },
              {
                title: t("platform.storage"),
                dataIndex: "storageBytes",
                width: 140,
                align: "right",
                render: (value: number) => storageText(value, t("platform.unlimited")),
              },
              { title: t("platform.sort"), dataIndex: "sort", width: 90 },
              {
                title: t("common.status"),
                dataIndex: "enabled",
                width: 120,
                align: "center",
                ellipsis: false,
                render: (value: boolean, row: PlatformPlan) => (
                  <Switch
                    checked={value}
                    checkedChildren={t("common.enabled")}
                    loading={pending === `${row.id}:enabled`}
                    disabled={pending === `${row.id}:enabled`}
                    unCheckedChildren={t("common.disabled")}
                    onChange={(next) => void toggleStatus(row, next)}
                  />
                ),
              },
              { title: t("platform.remark"), dataIndex: "remark" },
              {
                title: t("common.createdAt"),
                dataIndex: "createdAt",
                width: 180,
                render: (value: string | undefined) =>
                  value ? formatDateTime(value) : "—",
              },
              {
                title: t("common.actions"),
                key: "actions",
                width: actionColumnWidth(1),
                ellipsis: false,
                render: (_: unknown, row: PlatformPlan) => (
                  <TableActionGroup
                    actions={[
                      {
                        icon: <Pencil size={16} />,
                        label: t("common.edit"),
                        onClick: () => setEditing(row),
                      },
                      {
                        icon: <History size={16} />,
                        label: t("platform.planVersionHistory"),
                        onClick: () => setVersionPlan(row),
                      },
                    ]}
                  />
                ),
              },
            ])}
          />
        </ListPagePanel>
      </Card>

      <FormDrawer
        confirmLoading={saving}
        form={createForm}
        initialValues={EMPTY_PLAN_VALUES}
        open={createOpen}
        title={t("platform.createPlan")}
        width={720}
        onClose={() => setCreateOpen(false)}
        onOk={() => void submitCreate()}
      >
        <Form
          key={createOpen ? "create-open" : "create-closed"}
          form={createForm}
          layout="vertical"
          preserve={false}
          initialValues={EMPTY_PLAN_VALUES}
        >
          <PlanFields
            includeCode
            requiredKeys={requiredMenuIds}
            treeData={treeData}
          />
        </Form>
      </FormDrawer>

      <FormDrawer
        confirmLoading={saving}
        form={editForm}
        initialValues={
          editing
            ? planFormValues(editing)
            : EMPTY_PLAN_VALUES
        }
        open={!!editing}
        title={t("platform.editPlan")}
        width={720}
        onClose={() => setEditing(undefined)}
        onOk={() => void submitEdit()}
      >
        <Form
          key={editing ? `edit-${editing.id}` : "edit-closed"}
          form={editForm}
          layout="vertical"
          preserve={false}
          initialValues={
            editing
              ? planFormValues(editing)
              : EMPTY_PLAN_VALUES
          }
        >
          <PlanFields requiredKeys={requiredMenuIds} treeData={treeData} />
        </Form>
      </FormDrawer>

      <PlanVersionDrawer
        plan={versionPlan}
        menus={menus}
        onClose={() => setVersionPlan(undefined)}
      />
    </Page>
  );
}

const EMPTY_PLAN_VALUES: PlanFormValues = {
  code: "",
  name: "",
  remark: "",
  enabled: true,
  sort: 0,
  seats: 0,
  storageGb: 0,
  menus: [],
};

/** Existing plan → form values: bytes become GB, reserved quota keys move to their own fields. */
function planFormValues(plan: PlatformPlan): PlanFormValues {
  return {
    code: plan.code,
    name: plan.name,
    remark: plan.remark ?? "",
    enabled: plan.enabled !== false,
    sort: plan.sort ?? 0,
    seats: plan.seats ?? 0,
    storageGb: plan.storageBytes ? Number((plan.storageBytes / GIB).toFixed(2)) : 0,
    menus: plan.menus ?? [],
  };
}

function advancedQuotas(entitlements: PlanEntitlement[] | null | undefined): PlanEntitlement[] {
  return (entitlements ?? [])
    .filter(
      (item) =>
        item.key.startsWith("quota.") && !RESERVED_QUOTA_KEYS.has(item.key),
    )
    .map((item) => ({ key: item.key, value: item.value }));
}

/** Advanced quotas are no longer editable in the drawer; pass them through so
 * saving seats/storage does not silently drop entitlements from older plans. */
function toPlanWrite(
  values: PlanFormValues,
  code: string,
  quotas: PlanEntitlement[] = [],
): PlanWrite {
  return {
    code,
    name: values.name.trim(),
    remark: values.remark?.trim() ?? "",
    enabled: values.enabled !== false,
    sort: values.sort,
    seats: Math.max(0, Math.round(values.seats ?? 0)),
    storageBytes: Math.max(0, Math.round((values.storageGb ?? 0) * GIB)),
    menus: values.menus ?? [],
    quotas,
  };
}

function limitText(value: number, unlimited: string): string {
  return value > 0 ? String(value) : unlimited;
}

function storageText(bytes: number, unlimited: string): string {
  if (!bytes) return unlimited;
  const gb = bytes / GIB;
  const text = Number.isInteger(gb) ? String(gb) : gb.toFixed(2).replace(/0+$/, "").replace(/\.$/, "");
  return `${text} GB`;
}

/**
 * Narrowing the menu bound silently prunes tenant role grants on the next
 * propagation, so the operator confirms the exact number of menus going away.
 */
function PlanFields({
  includeCode = false,
  requiredKeys,
  treeData,
}: {
  includeCode?: boolean;
  requiredKeys: number[];
  treeData: MenuTreeNode[];
}) {
  const { t } = useTranslation();
  return (
    <>
      <Form.Item
        name="name"
        label={t("platform.planName")}
        rules={[
          { required: true, whitespace: true, message: t("platform.nameRequired") },
          { max: 128, message: t("platform.nameRequired") },
        ]}
      >
        <Input
          maxLength={128}
        />
      </Form.Item>
      {includeCode ? (
        <Form.Item
          name="code"
          label={t("platform.planCode")}
          rules={[
            { required: true, whitespace: true, message: t("platform.planCodeRequired") },
            { max: 64, message: t("platform.codeInvalid") },
            { pattern: CODE_PATTERN, message: t("platform.codeInvalid") },
          ]}
        >
          <Input maxLength={64} />
        </Form.Item>
      ) : null}
      <Form.Item
        name="seats"
        label={t("platform.seats")}
        extra={t("platform.seatsHint")}
        rules={[
          { required: true, message: t("platform.seatsHint") },
          { type: "number", min: 0, max: 1000000, message: t("platform.seatsHint") },
        ]}
      >
        <InputNumber
          suffix={t("platform.seatsUnit")}
          className="full-width"
          max={1000000}
          min={0}
          precision={0}
        />
      </Form.Item>
      <Form.Item
        name="storageGb"
        label={t("platform.storage")}
        extra={t("platform.storageHint")}
        rules={[
          { required: true, message: t("platform.storageHint") },
          { type: "number", min: 0, max: 1000000, message: t("platform.storageHint") },
        ]}
      >
        <InputNumber
          suffix={t("platform.storageUnit")}
          className="full-width"
          max={1000000}
          min={0}
          precision={2}
        />
      </Form.Item>
      <Form.Item
        name="sort"
        label={t("platform.sort")}
        rules={[
          { required: true, message: t("platform.sortRequired") },
          { type: "number", min: -1000000, max: 1000000, message: t("platform.sortRequired") },
        ]}
      >
        <NumberStepper label={t("platform.sort")} />
      </Form.Item>
      <Form.Item
        name="menus"
        label={t("platform.planMenus")}
        extra={t("platform.planMenusHint")}
        style={{ marginBottom: 24 }}
        rules={[
          {
            // An empty binding falls back to the legacy tenant_admin pages, so
            // "no menus" is not a state an operator can actually get.
            validator: async (_, value: number[] | undefined) => {
              if (requiredKeys.length === 0 && (!value || value.length === 0)) {
                throw new Error(t("platform.planMenusRequired"));
              }
            },
          },
        ]}
      >
        <PlanMenuTree requiredKeys={requiredKeys} treeData={treeData} />
      </Form.Item>
      <Form.Item
        name="remark"
        label={t("platform.remark")}
        rules={[{ max: 500, message: t("platform.remarkTooLong") }]}
      >
        <Input.TextArea maxLength={500} rows={3} showCount />
      </Form.Item>
    </>
  );
}

/**
 * The plan's menu set is the tenant's upper bound: tenant_admin is granted it
 * verbatim and tenant-created roles may only pick inside it. Parent/child
 * cascade is on by default, so checking a directory also checks every
 * descendant; the switch restores independent selection for operators who
 * need a narrower bound.
 */
function PlanMenuTree({
  requiredKeys = [],
  treeData,
  value = [],
  onChange,
}: {
  onChange?: (value: number[]) => void;
  requiredKeys?: number[];
  treeData: MenuTreeNode[];
  value?: number[];
}) {
  const { t } = useTranslation();
  const [expandedKeys, setExpandedKeys] = useState<number[]>([]);
  const [cascade, setCascade] = useState(true);
  const expandableKeys = useMemo(() => menuTreeExpandableKeys(treeData), [treeData]);
  const checkableKeys = useMemo(() => {
    const walk = (nodes: MenuTreeNode[]): number[] =>
      nodes.flatMap((node) => [
        ...(node.disableCheckbox ? [] : [node.key]),
        ...(node.children ? walk(node.children) : []),
      ]);
    return walk(treeData);
  }, [treeData]);
  const descendants = useMemo(() => {
    const map = new Map<number, number[]>();
    const walk = (nodes: MenuTreeNode[]): number[] =>
      nodes.flatMap((node) => {
        const children = node.children ? walk(node.children) : [];
        if (children.length) map.set(node.key, children);
        return [node.key, ...children];
      });
    walk(treeData);
    return map;
  }, [treeData]);
  const checkedValue = useMemo(
    () => Array.from(new Set([...value, ...requiredKeys])),
    [value, requiredKeys],
  );
  const allSelected =
    checkableKeys.length > 0 &&
    checkableKeys.every((key) => checkedValue.includes(key));
  const allExpanded =
    expandableKeys.length > 0 && expandableKeys.every((key) => expandedKeys.includes(key));

  const toggleCascade = (next: boolean) => {
    setCascade(next);
    if (!next) return;
    // Turning cascade on must not leave a checked parent with unchecked
    // children, otherwise antd would show a half-checked node that the saved
    // menu set cannot explain.
    const expandedChecks = new Set<number>();
    for (const key of checkedValue) {
      expandedChecks.add(key);
      for (const child of descendants.get(key) ?? []) expandedChecks.add(child);
    }
    if (expandedChecks.size !== checkedValue.length) {
      onChange?.([...expandedChecks]);
    }
  };

  return (
    <div className="menu-bound-tree-wrapper">
      <Space className="role-grant-tree-actions" size={16} wrap>
        <Tooltip title={t("platform.planMenuCascadeHint")}>
          <Space size={8}>
            <Switch
              aria-label={t("platform.planMenuCascade")}
              checked={cascade}
              checkedChildren={t("common.enabled")}
              onChange={toggleCascade}
              unCheckedChildren={t("common.disabled")}
            />
            <span>{t("platform.planMenuCascade")}</span>
          </Space>
        </Tooltip>
        <Checkbox
          checked={allSelected}
          onChange={(event) =>
            onChange?.(
              event.target.checked
                ? Array.from(new Set([...checkableKeys, ...requiredKeys]))
                : [...requiredKeys],
            )
          }
        >
          {t("platform.selectAllMenus")}
        </Checkbox>
        <Button
          type="link"
          size="small"
          icon={allExpanded ? <FoldVertical size={14} /> : <UnfoldVertical size={14} />}
          onClick={() => setExpandedKeys(allExpanded ? [] : expandableKeys)}
        >
          {allExpanded ? t("common.collapse") : t("common.expand")}
        </Button>
      </Space>
      <div className="menu-bound-tree">
        {/* Switching checkStrictly changes how rc-tree derives half-checked
            nodes; remount so the display is rebuilt from checkedKeys. */}
        <AntTree
          key={cascade ? "cascade" : "independent"}
          blockNode
          checkable
          checkStrictly={!cascade}
          checkedKeys={checkedValue}
          expandedKeys={expandedKeys}
          selectable={false}
          treeData={treeData}
          onCheck={(keys) => {
            const checked = Array.isArray(keys) ? keys : keys.checked;
            const allowed = new Set(checkableKeys);
            const next = checked
              .map((key) => Number(key))
              .filter((key) => Number.isFinite(key) && key > 0 && allowed.has(key));
            onChange?.(Array.from(new Set([...next, ...requiredKeys])));
          }}
          onExpand={(keys) => setExpandedKeys(keys.map((key) => Number(key)))}
        />
      </div>
    </div>
  );
}


/**
 * Version history drawer: one row per catalog snapshot, newest first. Old
 * snapshots predate menu capture and carry no menus; they render an empty
 * menu section rather than a stale or invented binding.
 */
function PlanVersionDrawer({
  plan,
  menus,
  onClose,
}: {
  menus: ResourceRecord[];
  onClose: () => void;
  plan: PlatformPlan | undefined;
}) {
  const { t } = useTranslation();
  const [versions, setVersions] = useState<PlanVersion[]>([]);
  const [loading, setLoading] = useState(false);
  const [detail, setDetail] = useState<PlanVersion | null>(null);
  const [pageSize, setPageSize] = useState(20);
  const planId = plan?.id;

  useEffect(() => {
    setDetail(null);
    if (!planId) {
      setVersions([]);
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    setVersions([]);
    listPlanVersions(planId)
      .then((items) => {
        if (!cancelled) setVersions(items ?? []);
      })
      .catch(() => {
        if (!cancelled) setVersions([]);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [planId]);

  return (
    <Drawer
      className={`plan-version-drawer${detail ? "" : " version-list-drawer"}`}
      destroyOnHidden
      extra={
        detail ? (
          <Tooltip title={t("platform.planVersionBack")}>
            <Button
              aria-label={t("platform.planVersionBack")}
              icon={<ArrowLeft size={16} />}
              onClick={() => setDetail(null)}
            />
          </Tooltip>
        ) : null
      }
      open={!!plan}
      title={
        plan
          ? `${detail ? t("platform.planVersionDetail") : t("platform.planVersionHistory")} · ${plan.name}`
          : t("platform.planVersionHistory")
      }
      width={720}
      onClose={onClose}
    >
      {detail ? (
        <PlanVersionDetail version={detail} menus={menus} />
      ) : (
        <div className="list-table-main-wrapper fit-list">
          <TablePanel<PlanVersion>
            className="list-page-table version-list-table"
              bordered
              sticky
              scroll={{ x: "max-content" }}
              rowKey="id"
              loading={loading}
              pagination={{
                pageSize,
                // Keep the size changer visible even with a single page,
                // otherwise picking 100 per page hides the control that could
                // switch back to a smaller page size.
                hideOnSinglePage: false,
                showSizeChanger: true,
                showTotal: (total) => t("common.total", { count: total }),
                onShowSizeChange: (_current, size) => setPageSize(size),
              }}
              dataSource={versions}
              columns={normalizeListColumns<PlanVersion>([
                {
                  title: t("platform.planVersion"),
                  dataIndex: "version",
                  width: 100,
                  render: (value: number) => `v${value}`,
                },
                { title: t("platform.planName"), dataIndex: "name" },
                {
                  title: t("platform.planVersionOperator"),
                  dataIndex: "operator",
                  width: 140,
                },
                {
                  title: t("common.createdAt"),
                  dataIndex: "createdAt",
                  width: 180,
                },
                {
                  title: t("common.actions"),
                  key: "actions",
                  width: actionColumnWidth(1),
                  ellipsis: false,
                  render: (_value: unknown, row: PlanVersion) => (
                    <TableActionGroup
                      actions={[
                        {
                          icon: <Eye size={16} />,
                          label: t("platform.planVersionView"),
                          onClick: () => setDetail(row),
                        },
                      ]}
                    />
                  ),
                },
              ])}
            />
        </div>
      )}
    </Drawer>
  );
}

/** Synthetic root that groups snapshot rows whose parent is not part of the snapshot. */
const UNGROUPED_MENU_KEY = -1;

/**
 * Read-only snapshot tree. The snapshot is the authoritative menu set, so the
 * shape is derived from the bound rows only: a directory/page whose parent is
 * missing stays at the root, while buttons that lost their owning page (or
 * rows stuck in a parent cycle) are collected under "ungrouped" instead of
 * being silently promoted to top-level entries. Retired ids are listed below
 * the tree so the operator can tell them apart from live bindings.
 */
function PlanVersionDetail({
  version,
  menus,
}: {
  menus: ResourceRecord[];
  version: PlanVersion;
}) {
  const { t } = useTranslation();
  const otherQuotas = version.entitlements.filter(
    (item) => item.key.startsWith("quota.") && !RESERVED_QUOTA_KEYS.has(item.key),
  );

  const { presentRows, retiredIds, attachedRows, orphanRows } = useMemo(() => {
    const menuById = new Map(menus.map((menu) => [Number(menu.id), menu]));
    const seen = new Set<number>();
    const bound = new Set<number>();
    const retired: number[] = [];
    for (const raw of version.menus ?? []) {
      const id = Number(raw);
      if (!Number.isFinite(id) || seen.has(id)) continue;
      seen.add(id);
      if (menuById.has(id)) bound.add(id);
      else retired.push(id);
    }
    // Walk the catalog, not the snapshot: rows keep the same order and
    // hierarchy the edit form's picker shows.
    const present = menus.filter((menu) => bound.has(Number(menu.id)));
    const presentIds = new Set(present.map((menu) => Number(menu.id)));
    const childrenByParent = new Map<number, number[]>();
    for (const menu of present) {
      const parentId = Number(menu.parentId || 0);
      childrenByParent.set(parentId, [...(childrenByParent.get(parentId) ?? []), Number(menu.id)]);
    }
    // Reachability starts at non-button roots only: a button is never a root,
    // so one whose page is absent from the snapshot falls into the orphan set.
    const reachable = new Set<number>();
    const stack = present
      .filter((menu) => {
        if (String(menu.type) === "button") return false;
        const parentId = Number(menu.parentId || 0);
        return parentId === 0 || !presentIds.has(parentId);
      })
      .map((menu) => Number(menu.id));
    while (stack.length) {
      const id = stack.pop() as number;
      if (reachable.has(id)) continue;
      reachable.add(id);
      for (const childId of childrenByParent.get(id) ?? []) stack.push(childId);
    }
    return {
      presentRows: present,
      retiredIds: retired,
      attachedRows: present.filter((menu) => reachable.has(Number(menu.id))),
      orphanRows: present.filter((menu) => !reachable.has(Number(menu.id))),
    };
  }, [version.menus, menus]);

  const renderMenuTitle = (menu: ResourceRecord) => {
    const icon = String(menu.icon || "");
    const code = String(menu.code ?? "");
    const name = String(menu.name ?? "");
    const isButton = String(menu.type) === "button";
    const label = isButton ? permLabel(code, name) : menuLabel(code, name);
    return (
      <span className="role-grant-tree-title">
        {icon ? iconNode(icon) : null}
        <span>{label}</span>
        {isButton ? (
          <Tag className="role-grant-tree-button">{t("system.users.button")}</Tag>
        ) : null}
        {isButton ? <span className="role-grant-tree-code">{code}</span> : null}
      </span>
    );
  };

  const treeData = useMemo(() => {
    const mainTree = buildMenuTree(reparentOrphanRows(attachedRows), {
      title: renderMenuTitle,
    });
    const orphanTree = buildMenuTree(reparentOrphanRows(orphanRows), {
      title: renderMenuTitle,
    });
    if (orphanTree.length === 0) return mainTree;
    return [
      ...mainTree,
      {
        key: UNGROUPED_MENU_KEY,
        title: (
          <span className="role-grant-tree-title">
            <span className="plan-version-group-label">
              {t("platform.planVersionMenuUngrouped")}
            </span>
          </span>
        ),
        children: orphanTree,
      },
    ];
    // renderMenuTitle is a pure function of `t`; listing the inputs keeps the
    // memo honest without depending on its identity.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [attachedRows, orphanRows, t]);

  const expandableKeys = useMemo(() => menuTreeExpandableKeys(treeData), [treeData]);
  const [expandedKeys, setExpandedKeys] = useState<number[]>([]);
  const allExpanded =
    expandableKeys.length > 0 && expandableKeys.every((key) => expandedKeys.includes(key));
  const pageCount = presentRows.filter((menu) => String(menu.type) === "page").length;
  const buttonCount = presentRows.filter((menu) => String(menu.type) === "button").length;
  const hasMenus = presentRows.length > 0 || retiredIds.length > 0;

  return (
    <Space orientation="vertical" size={16} style={{ width: "100%" }}>
      <Descriptions column={1} bordered size="small">
        <Descriptions.Item label={t("platform.planVersion")}>
          v{version.version}
        </Descriptions.Item>
        <Descriptions.Item label={t("platform.planName")}>
          {version.name || "—"}
        </Descriptions.Item>
        <Descriptions.Item label={t("platform.planVersionOperator")}>
          {version.operator || "—"}
        </Descriptions.Item>
        <Descriptions.Item label={t("common.createdAt")}>
          {version.createdAt ? formatDateTime(version.createdAt) : "—"}
        </Descriptions.Item>
      </Descriptions>
      <div>
        <div className="plan-version-section-title">{t("platform.planVersionQuotas")}</div>
        <div className="plan-version-quota-tiles">
          <div className="plan-version-quota-tile">
            <span className="plan-version-quota-label">{t("platform.seats")}</span>
            <span className="plan-version-quota-value">
              {limitText(version.seats ?? 0, t("platform.unlimited"))}
            </span>
          </div>
          <div className="plan-version-quota-tile">
            <span className="plan-version-quota-label">{t("platform.storage")}</span>
            <span className="plan-version-quota-value">
              {storageText(version.storageBytes ?? 0, t("platform.unlimited"))}
            </span>
          </div>
        </div>
        {otherQuotas.length > 0 ? (
          <div className="plan-version-quota-extra">
            {otherQuotas.map((item) => (
              <div key={item.key} className="plan-version-quota-row">
                <span className="plan-version-quota-key">{item.key}</span>
                <span>{item.value}</span>
              </div>
            ))}
          </div>
        ) : null}
      </div>
      <div>
        <div className="plan-version-section-head">
          <span className="plan-version-section-title">{t("platform.planVersionMenus")}</span>
          {hasMenus ? (
            <span className="plan-version-menu-tools">
              <span className="plan-version-menu-count">
                {t("platform.planVersionMenuSummary", {
                  pages: pageCount,
                  buttons: buttonCount,
                })}
              </span>
              {expandableKeys.length > 0 ? (
                <Button
                  type="link"
                  size="small"
                  icon={allExpanded ? <FoldVertical size={14} /> : <UnfoldVertical size={14} />}
                  onClick={() => setExpandedKeys(allExpanded ? [] : expandableKeys)}
                >
                  {allExpanded ? t("common.collapse") : t("common.expand")}
                </Button>
              ) : null}
            </span>
          ) : null}
        </div>
        {!hasMenus ? (
          <div className="plan-version-empty">{t("platform.planVersionMenusEmpty")}</div>
        ) : (
          <div className="menu-bound-tree">
            {treeData.length > 0 ? (
              <AntTree
                blockNode
                selectable={false}
                expandedKeys={expandedKeys}
                treeData={treeData}
                onExpand={(keys) => setExpandedKeys(keys.map((key) => Number(key)))}
              />
            ) : null}
            {retiredIds.map((id) => (
              <div key={`retired-${id}`} className="plan-version-menu-retired">
                <span className="role-grant-tree-title">
                  <CircleAlert aria-hidden size={15} />
                  <span className="plan-version-retired-label">#{id}</span>
                  <Tag className="role-grant-tree-button">
                    {t("platform.planVersionMenuRetired")}
                  </Tag>
                </span>
              </div>
            ))}
          </div>
        )}
      </div>
    </Space>
  );
}
