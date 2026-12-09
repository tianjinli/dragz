import { type ComponentProps, type ReactNode, useMemo } from "react";
import { Plus } from "lucide-react";
import {
  ResourceCrudPage,
  reparentOrphanRows,
  selectableTreeRows,
  type ColumnConfig,
  type FieldConfig,
  type RowAction,
  type SearchFilterConfig,
  type SelectOption,
  type SelectTreeNode,
} from "@/components/ResourceCrudPage";
import {
  listAssignableMenusApi,
  listDepartmentsApi,
  listMenusApi,
  listUsersApi,
} from "@/api/system";
import i18n from "@/i18n";
import { iconNode } from "@/router/menu-utils";
import { formatDateTime } from "@/utils/format-time";
import type { ResourceRecord } from "@/api/system";

const enabledField = (): FieldConfig => ({
  key: "enabled",
  label: i18n.t("common.status"),
  type: "switch",
});
const sort = (): FieldConfig => ({
  key: "sort",
  label: i18n.t("common.sort"),
  numeric: true,
  type: "number",
});
const visible = (): FieldConfig => ({
  key: "visible",
  label: i18n.t("common.visible"),
  listOnly: true,
  type: "switch",
  switchDescriptionOn: i18n.t("system.org.menuVisibleOn"),
  switchDescriptionOff: i18n.t("system.org.menuVisibleOff"),
});
/** Created-at columns use the configured `system.dateTimeFormat`. */
const createdAtColumn = (): ColumnConfig => ({
  title: i18n.t("common.createdAt"),
  dataIndex: "createdAt",
  width: 180,
  render: (value) =>
    value == null || value === ""
      ? "—"
      : formatDateTime(value as string | number | Date),
});
function departmentPathIds(department: ResourceRecord | null): number[] {
  if (!department) return [];
  const ids = String(department.ancestors || "")
    .split(",")
    .map((id) => Number(id))
    .filter((id) => Number.isFinite(id) && id > 0);
  ids.push(Number(department.id));
  return Array.from(new Set(ids));
}
async function resolveLeaderDepartmentIds(
  editing: ResourceRecord | null,
  parentId: unknown,
) {
  if (editing) return departmentPathIds(editing).reverse();
  const selectedParentId = Number(parentId || 0);
  if (!selectedParentId) return [];
  const departments = await listDepartmentsApi();
  const parent =
    departments.find((item) => Number(item.id) === selectedParentId) || null;
  return departmentPathIds(parent).reverse();
}
function currentLeaderDepartmentId(
  editing: ResourceRecord | null,
  parentId: unknown,
) {
  return Number(editing?.id || parentId || 0);
}
interface ResourceOptions {
  cascadeEnabled?: boolean;
  /** Guard for the delete action (rows owned by the route-table sync). */
  deleteDisabled?: (row: ResourceRecord) => boolean;
  extraSearchFilters?: SearchFilterConfig[];
  /**
   * manage: the module is guarded by a single `${code}:manage` permission
   * instead of the create/update/delete trio. Used where the backend route
   * table declares one manage code for all three verbs.
   */
  manage?: boolean;
  paged?: boolean;
  rowActions?: RowAction[];
  searchMode?: "auto" | "local" | "local-submit" | "none" | "submit";
  /** Fields the keyword box matches (local search modes only). */
  searchKeys?: readonly string[];
  searchPlaceholder?: string;
  sidePanel?: ComponentProps<typeof ResourceCrudPage>["sidePanel"];
  statusFilterAfterExtra?: boolean;
  statusSwitchDisabled?: (row: ResourceRecord) => boolean;
  statusSwitchConfirm?: ComponentProps<typeof ResourceCrudPage>["statusSwitchConfirm"];
  tree?: boolean;
}

interface ResourceConfig {
  code: string;
  columns: ColumnConfig[];
  defaultValues?: Record<string, unknown>;
  endpoint: string;
  fields: FieldConfig[];
  mapRecordValues?: (
    values: Record<string, unknown>,
    record: ResourceRecord,
  ) => Record<string, unknown>;
  mapSubmitValues?: (
    values: Record<string, unknown>,
    editing: ResourceRecord | null,
  ) => Record<string, unknown>;
  options?: ResourceOptions;
  title: string;
}

/**
 * The config is produced per render (not at import) so a language switch
 * relabels an already-mounted page instead of showing the strings captured
 * when the module was first evaluated.
 */
function resource(config: () => ResourceConfig) {
  return function ResourcePage() {
    const {
      code,
      columns,
      defaultValues,
      endpoint,
      fields,
      mapRecordValues,
      mapSubmitValues,
      options,
      title,
    } = useMemo(config, [config, i18n.language]);
    const createCode = options?.manage ? `${code}:manage` : `${code}:create`;
    const updateCode = options?.manage ? `${code}:manage` : `${code}:update`;
    const deleteCode = options?.manage ? `${code}:manage` : `${code}:delete`;
    return (
      <ResourceCrudPage
        cascadeEnabled={options?.cascadeEnabled}
        columns={columns}
        createCode={createCode}
        deleteCode={deleteCode}
        deleteDisabled={options?.deleteDisabled}
        defaultValues={defaultValues}
        endpoint={endpoint}
        extraSearchFilters={options?.extraSearchFilters}
        fields={fields}
        mapRecordValues={mapRecordValues}
        mapSubmitValues={mapSubmitValues}
        paged={options?.paged}
        rowActions={options?.rowActions}
        searchMode={options?.searchMode}
        searchKeys={options?.searchKeys}
        searchPlaceholder={options?.searchPlaceholder}
        sidePanel={options?.sidePanel}
        statusFilterAfterExtra={options?.statusFilterAfterExtra}
        statusSwitchDisabled={options?.statusSwitchDisabled}
        statusSwitchConfirm={options?.statusSwitchConfirm}
        title={title}
        tree={options?.tree}
        updateCode={updateCode}
      />
    );
  };
}
export const DepartmentPage = resource(() => ({
  title: i18n.t("system.org.department"),
  endpoint: "/system/departments",
  code: "system:department",
  columns: [
    {
      title: i18n.t("system.org.departmentName"),
      dataIndex: "name",
      width: 220,
      align: "left",
    },
    {
      title: i18n.t("system.org.departmentCode"),
      dataIndex: "code",
      width: 120,
    },
    { title: i18n.t("system.org.leader"), dataIndex: "leaderName", width: 140 },
    { title: i18n.t("common.sort"), dataIndex: "sort", width: 90 },
    { title: i18n.t("common.status"), dataIndex: "enabled", width: 90 },
    {
      title: i18n.t("common.remark"),
      dataIndex: "remark",
      width: 220,
    },
    createdAtColumn(),
  ],
  fields: [
    {
      key: "parentId",
      label: i18n.t("system.org.parentDepartment"),
      type: "tree-select",
      optionLoader: async ({ editing }) =>
        selectableTreeRows(
          await listDepartmentsApi(),
          editing?.parentId ? [Number(editing.parentId)] : [],
        ).map(({ row: item, disabled }) => ({
          label: `${String(item.name)}${disabled ? ` · ${i18n.t("common.disabledOption")}` : ""}`,
          parentId: Number(item.parentId || 0),
          value: item.id,
          disabled,
        })),
    },
    {
      key: "name",
      label: i18n.t("system.org.departmentName"),
      required: true,
    },
    { key: "code", label: i18n.t("system.org.departmentCode"), required: true },
    {
      key: "leaderUserId",
      label: i18n.t("system.org.leader"),
      type: "select",
      allowClear: true,
      optionDependencies: ["parentId"],
      extra: i18n.t("system.org.leaderSearchPlaceholder"),
      remoteSearch: true,
      optionLoader: async ({ editing, keyword, values }) => {
        const departmentIds = await resolveLeaderDepartmentIds(
          editing,
          values.parentId,
        );
        const currentLeaderId = Number(editing?.leaderUserId || 0);
        if (!departmentIds.length)
          return currentLeaderId
            ? [
                {
                  disabled: true,
                  label: `${String(editing?.leaderName || currentLeaderId)} · ${i18n.t("common.disabledOption")}`,
                  value: currentLeaderId,
                },
              ]
            : [];
        const currentDepartmentId = currentLeaderDepartmentId(
          editing,
          values.parentId,
        );
        const results = await Promise.all(
          departmentIds.map((departmentId) =>
            listUsersApi({
              departmentId,
              keyword,
              page: 1,
              pageSize: 500,
              enabled: true,
            }),
          ),
        );
        const users = new Map<number, ResourceRecord>();
        results
          .flatMap((result) => result.items)
          .forEach((item) => users.set(Number(item.id), item));
        const options: SelectOption[] = Array.from(users.values()).map((item) => {
          const username = String(item.username || "");
          const nickname = String(item.nickname || username || item.id);
          const outsideCurrentDepartment =
            Number(item.departmentId || 0) !== currentDepartmentId;
          return {
            className: outsideCurrentDepartment
              ? "department-leader-option-outside-current"
              : undefined,
            label: nickname,
            value: item.id,
          };
        });
        // Current leader missing from the enabled search (disabled or moved):
        // keep the reference visible and greyed so save does not drop it.
        if (currentLeaderId && !users.has(currentLeaderId))
          options.unshift({
            className: undefined,
            disabled: true,
            label: `${String(editing?.leaderName || currentLeaderId)} · ${i18n.t("common.disabledOption")}`,
            value: currentLeaderId,
          });
        return options;
      },
    },
    sort(),
    enabledField(),
    {
      key: "remark",
      label: i18n.t("common.remark"),
      type: "textarea",
    },
  ],
  options: {
    tree: true,
    cascadeEnabled: true,
    // Disabling a department cascades to its whole subtree server-side, and
    // re-enabling the parent does not restore the children. The confirm names
    // that blast radius before the operator commits.
    statusSwitchConfirm: (record, nextChecked) =>
      nextChecked ? null : i18n.t("system.org.disableCascadeHint", {
        name: String(record.name ?? record.code ?? record.id),
      }),
    rowActions: [
      {
        icon: <Plus size={16} />,
        label: i18n.t("system.org.addChild"),
        createValues: (row: ResourceRecord) => ({ parentId: row.id }),
      },
    ],
    searchMode: "local-submit",
  },
}));
export const PositionPage = resource(() => ({
  title: i18n.t("system.org.position"),
  endpoint: "/system/positions",
  code: "system:position",
  columns: [
    { title: i18n.t("system.org.positionName"), dataIndex: "name", width: 220 },
    { title: i18n.t("system.org.positionCode"), dataIndex: "code", width: 180 },
    { title: i18n.t("system.org.userCount"), dataIndex: "userCount", width: 100 },
    { title: i18n.t("common.sort"), dataIndex: "sort", width: 90 },
    { title: i18n.t("common.status"), dataIndex: "enabled", width: 90 },
    { title: i18n.t("common.remark"), dataIndex: "remark", width: 260 },
    createdAtColumn(),
  ],
  fields: [
    { key: "name", label: i18n.t("system.org.positionName"), required: true },
    { key: "code", label: i18n.t("system.org.positionCode"), required: true },
    sort(),
    enabledField(),
    { key: "remark", label: i18n.t("common.remark"), type: "textarea" },
  ],
  options: {
    paged: true,
    searchMode: "submit",
    // Disabling a position never detaches the members who already hold it, so
    // the confirm names that non-effect instead of warning about a cascade.
    statusSwitchConfirm: (record, nextChecked) =>
      nextChecked
        ? null
        : i18n.t("system.org.positionDisableHint", {
            name: String(record.name ?? record.code ?? record.id),
            count: Number(record.userCount ?? 0),
          }),
  },
}));
const menuTypeLabels = (): Record<string, string> => ({
  directory: i18n.t("system.org.menuType.directory"),
  page: i18n.t("system.org.menuType.page"),
  button: i18n.t("system.org.menuType.button"),
});
/** The keyword box on the menu list searches names only (not permission codes). */
const MENU_SEARCH_KEYS = ["name"] as const;
/**
 * A menu target may be an off-site URL (e.g. routePath = `https://…`). Those
 * open in a new tab so the console stays where it was; internal routes and API
 * paths stay plain text.
 */
function pathCell(value: unknown): ReactNode {
  const text = String(value ?? "");
  if (!/^https?:\/\//i.test(text)) return text;
  return (
    <a href={text} rel="noopener noreferrer" target="_blank">
      {text}
    </a>
  );
}
function menuChildrenOf(menus: ResourceRecord[], id: number): ResourceRecord[] {
  return menus.filter((menu) => Number(menu.parentId) === id);
}
function menuDescendantIds(menus: ResourceRecord[], id: number): number[] {
  return menuChildrenOf(menus, id).flatMap((child) => [
    Number(child.id),
    ...menuDescendantIds(menus, Number(child.id)),
  ]);
}
/**
 * A permission button the startup sync owns: its code, endpoint and parent come
 * from the route table, so the form locks them. A button an administrator
 * created by hand (managed = 0) is an ordinary row and stays fully editable.
 */
const isManagedButton = (row: ResourceRecord | null) =>
  String(row?.type ?? "") === "button" && row?.managed === true;
function menuAllowedTypes(
  menus: ResourceRecord[],
  editing: ResourceRecord | null,
  parentId: unknown,
): string[] {
  const editingType = editing ? String(editing.type) : "";
  // A button is a leaf: its type never changes and it may not own anything.
  if (editingType === "button") return ["button"];
  const parentType = menus.find(
    (menu) => Number(menu.id) === Number(parentId),
  )?.type;
  // Children may only be added below a directory or a page, and a page's
  // children are permission buttons.
  if (parentType === "button") return [];
  if (editing && menuChildrenOf(menus, Number(editing.id)).length)
    return [String(editing.type)];
  if (parentType === "page") return ["button"];
  return ["directory", "page"];
}
function menuTreeOption(menu: ResourceRecord): SelectOption {
  return {
    icon: String(menu.icon || ""),
    label: String(menu.name || ""),
    parentId: Number(menu.parentId || 0),
    value: menu.id,
  };
}
const menuParentField = (): FieldConfig => ({
  key: "parentId",
  label: i18n.t("system.org.parentMenu"),
  type: "tree-select",
  treeDefaultExpandAll: false,
  optionLoader: async ({ editing }) => {
    const [catalog, assignable] = await Promise.all([
      listMenusApi(),
      listAssignableMenusApi(),
    ]);
    const excluded = new Set<number>(
      editing
        ? [Number(editing.id), ...menuDescendantIds(catalog, Number(editing.id))]
        : [],
    );
    const assignableIds = new Set(
      assignable.map((menu) => Number(menu.id)),
    );
    // Directories and pages may own children; a button may not. Pages are
    // included so an existing button can show its parent instead of an empty
    // field. The full catalog keeps disabled ancestors so enabled children
    // stay in the tree; only assignable rows can be newly picked.
    return reparentOrphanRows(
      selectableTreeRows(
        catalog,
        editing?.parentId ? [Number(editing.parentId)] : [],
      )
        .filter(
          ({ row: menu }) =>
            menu.type !== "button" && !excluded.has(Number(menu.id)),
        )
        .map(({ row: menu, disabled }) => ({
          ...menuTreeOption(menu),
          label: `${String(menu.name || "")}${disabled ? ` · ${i18n.t("common.disabledOption")}` : ""}`,
          disabled: disabled || !assignableIds.has(Number(menu.id)),
        })),
    );
  },
  treeTitleRender: (node: SelectTreeNode) => (
    <span className="department-tree-title">
      {node.icon ? iconNode(node.icon) : null}
      <span>{node.label}</span>
    </span>
  ),
});
const menuTypeField = (): FieldConfig => ({
  key: "type",
  label: i18n.t("common.type"),
  required: true,
  type: "select",
  optionDependencies: ["parentId"],
  optionLoader: async ({ editing, values }) => {
    const menus = await listMenusApi();
    const labels = menuTypeLabels();
    return menuAllowedTypes(menus, editing, values.parentId).map((type) => ({
      label: labels[type] ?? type,
      value: type,
    }));
  },
});
// Route-shaped fields only make sense for directories and pages.
const routeOnly = (getFieldValue: (name: string) => unknown) =>
  getFieldValue("type") !== "button";
// Only a page renders a component; a directory groups routes and mounts nothing.
const pageOnly = (getFieldValue: (name: string) => unknown) =>
  getFieldValue("type") === "page";
const buttonOnly = (getFieldValue: (name: string) => unknown) =>
  getFieldValue("type") === "button";
/** Must stay aligned with backend isValidMenuRoutePath. */
function isValidMenuRoutePath(value: string) {
  const text = value.trim();
  if (!text) return false;
  return (
    text.startsWith("/") ||
    text.startsWith("http://") ||
    text.startsWith("https://")
  );
}
function sanitizeMenuCodeSegment(segment: string) {
  const lowered = segment.trim().toLowerCase();
  if (!lowered) return "";
  let result = "";
  let lastUnderscore = false;
  for (const ch of lowered) {
    if (/[a-z0-9]/.test(ch)) {
      result += ch;
      lastUnderscore = false;
      continue;
    }
    if (!lastUnderscore && result) {
      result += "_";
      lastUnderscore = true;
    }
  }
  return result.replace(/^_+|_+$/g, "");
}
/** Mirrors backend store.MenuCodeFromName for directory/page fallbacks. */
function menuCodeFromName(name: string) {
  const parts: string[] = [];
  let current = "";
  const flush = () => {
    if (current) {
      parts.push(current);
      current = "";
    }
  };
  for (const ch of name.trim()) {
    if (/[a-z]/.test(ch)) current += ch;
    else if (/[A-Z]/.test(ch)) {
      flush();
      current += ch.toLowerCase();
    } else if (/[0-9]/.test(ch)) current += ch;
    else flush();
  }
  flush();
  const slug = parts.join("_").replace(/^_+|_+$/g, "").slice(0, 120);
  return slug || `menu_${Date.now().toString(36)}`;
}
/** Mirrors backend store.MenuCodeFromRoutePath for directory/page rows. */
function menuCodeFromRoutePath(routePath: string, name: string) {
  const trimmed = routePath.trim();
  if (!trimmed) return menuCodeFromName(name);
  const segments: string[] = [];
  if (trimmed.startsWith("http://") || trimmed.startsWith("https://")) {
    try {
      const url = new URL(trimmed);
      const host = url.hostname.replace(/^www\./i, "").toLowerCase();
      for (const part of host.split(".")) {
        const slug = sanitizeMenuCodeSegment(part);
        if (slug) segments.push(slug);
      }
      const path = url.pathname.replace(/^\/+|\/+$/g, "");
      if (path) {
        for (const part of path.split("/")) {
          const slug = sanitizeMenuCodeSegment(part);
          if (slug) segments.push(slug);
        }
      }
    } catch {
      return menuCodeFromName(name);
    }
  } else if (trimmed.startsWith("/")) {
    const path = trimmed.replace(/^\//, "");
    for (const part of path.split("/")) {
      const slug = sanitizeMenuCodeSegment(part);
      if (slug) segments.push(slug);
    }
  } else {
    return menuCodeFromName(name);
  }
  let code = segments.join("_").replace(/^_+|_+$/g, "").slice(0, 120);
  if (!code) return menuCodeFromName(name);
  return code;
}
function mapMenuSubmitValues(
  values: Record<string, unknown>,
  editing: ResourceRecord | null,
) {
  const type = String(values.type ?? "");
  if (type === "directory" || type === "page") {
    const existingCode = String(editing?.code ?? "").trim();
    const routePath = String(values.routePath ?? "").trim();
    const code =
      String(values.code ?? "").trim() ||
      existingCode ||
      (routePath
        ? menuCodeFromRoutePath(routePath, String(values.name ?? ""))
        : menuCodeFromName(String(values.name ?? "")));
    return { ...values, code };
  }
  return values;
}
export const MenuPage = resource(() => ({
  title: i18n.t("system.org.menu"),
  endpoint: "/system/menus",
  code: "system:menu",
  // Overriding defaultValues replaces the shared { sort: 0, enabled: true }, so
  // keep sort here: a new menu lands at the same 0 as every other resource.
  defaultValues: { sort: 0, enabled: true, visible: true },
  mapSubmitValues: mapMenuSubmitValues,
  columns: [
    {
      title: i18n.t("system.org.menuName"),
      dataIndex: "name",
      align: "left",
      width: 220,
      iconDataIndex: "icon",
    },
    {
      title: i18n.t("common.type"),
      dataIndex: "type",
      width: 150,
      render: (value, row) => {
        const label = menuTypeLabels()[String(value)] ?? String(value);
        if (value !== "button") return <span>{label}</span>;
        return (
          <span className="menu-type-cell">
            <span>{label}</span>
            <span className="menu-type-source">
              {row.managed === true
                ? i18n.t("system.org.menuSourceSynced")
                : i18n.t("system.org.menuSourceManual")}
            </span>
          </span>
        );
      },
    },
    {
      title: i18n.t("system.org.route"),
      dataIndex: "routePath",
      width: 200,
      render: (value) => pathCell(value),
    },
    {
      title: i18n.t("system.org.menuCodeColumn"),
      dataIndex: "code",
      width: 220,
      render: (value, row) => {
        if (row.type === "button") {
          return String(value ?? "");
        }
        return (
          <span title={i18n.t("system.org.menuCodeLockedHint")}>
            {String(value ?? "")}
          </span>
        );
      },
    },
    { title: i18n.t("system.org.method"), dataIndex: "method", width: 90 },
    {
      title: i18n.t("system.org.path"),
      dataIndex: "path",
      width: 240,
      render: (value) => pathCell(value),
    },
    { title: i18n.t("common.sort"), dataIndex: "sort", width: 80 },
    { title: i18n.t("common.status"), dataIndex: "enabled", width: 100 },
    {
      title: i18n.t("common.visible"),
      dataIndex: "visible",
      width: 120,
    },
  ],
  fields: [
    menuParentField(),
    menuTypeField(),
    { key: "name", label: i18n.t("system.org.menuName"), required: true },
    {
      key: "code",
      label: i18n.t("system.org.permissionCode"),
      required: true,
      dependencies: ["type"],
      // Directory/page codes stay in the database but are auto-filled on save.
      visibleWhen: buttonOnly,
      // The route table owns a synced button's code; a hand-made one is free.
      disabledOnEdit: isManagedButton,
    },
    // Owned by the route table: shown for reference, never editable.
    {
      key: "method",
      label: i18n.t("system.org.requestMethod"),
      disabledOnEdit: isManagedButton,
      dependencies: ["type"],
      visibleWhen: (getFieldValue) => getFieldValue("type") === "button",
    },
    {
      key: "path",
      label: i18n.t("system.org.apiPath"),
      disabledOnEdit: isManagedButton,
      dependencies: ["type"],
      visibleWhen: (getFieldValue) => getFieldValue("type") === "button",
    },
    {
      key: "routePath",
      label: i18n.t("system.org.routePath"),
      // Required for routes; the field is not rendered for buttons, so the
      // static flag stays harmless there.
      required: true,
      extra: i18n.t("system.org.routePathHint"),
      dependencies: ["type"],
      visibleWhen: routeOnly,
      rules: () => [
        {
          validator: async (_rule, value) => {
            const text = String(value ?? "").trim();
            // Empty is the `required` rule's job; only the shape is checked here.
            if (!text) return;
            if (!isValidMenuRoutePath(text)) {
              throw new Error(i18n.t("system.org.routePathInvalid"));
            }
          },
        },
      ],
    },
    {
      key: "component",
      label: i18n.t("system.org.componentPath"),
      dependencies: ["type"],
      visibleWhen: pageOnly,
    },
    {
      key: "icon",
      label: i18n.t("system.org.icon"),
      type: "icon",
      dependencies: ["type"],
      visibleWhen: routeOnly,
    },
    sort(),
    enabledField(),
    visible(),
  ],
  options: {
    deleteDisabled: isManagedButton,
    manage: true,
    tree: true,
    rowActions: [
      {
        icon: <Plus size={16} />,
        label: i18n.t("system.org.addChild"),
        // Directories get sub-menus, pages get permission buttons.
        disabled: (row: ResourceRecord) => row.type !== "directory" && row.type !== "page",
        createValues: (row: ResourceRecord) => ({ parentId: row.id }),
      },
    ],
    // The list is loaded whole (it is a tree), so filtering stays local and
    // keeps the matched nodes' ancestors on screen.
    searchMode: "local-submit",
    searchKeys: MENU_SEARCH_KEYS,
    searchPlaceholder: i18n.t("system.org.menuName"),
    // Name uses the keyword box, status uses the built-in select, and this
    // text filter covers both the API path and the front-end route path.
    extraSearchFilters: [
      {
        key: "path",
        label: i18n.t("system.org.path"),
        matchKeys: ["path", "routePath"],
        type: "text",
        width: 200,
      },
    ],
  },
}));
