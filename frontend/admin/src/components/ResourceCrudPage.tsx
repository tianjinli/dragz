import { ListPagePanel } from "@/components/ListPagePanel";
import { resolveSearchDateRangeValue } from "@/components/searchDateRange";
import {
  useCallback,
  useEffect,
  useMemo,
  useState,
  useRef,
  cloneElement,
  Fragment,
  isValidElement,
  type ReactElement,
  type CSSProperties,
  type ReactNode,
  type MouseEvent as ReactMouseEvent,
  type PointerEvent as ReactPointerEvent,
} from "react";
import { CloseOutlined } from "@ant-design/icons";
import { useTranslation } from "react-i18next";
import i18n from "@/i18n";
import {
  Button,
  Card,
  DatePicker,
  Form,
  Input,
  Modal,
  Segmented,
  Select,
  Space,
  Switch,
  Tag,
  Tooltip,
  TreeSelect,
  message,
  type FormRule,
  type TableColumnsType,
} from "antd";
import dayjs, { type Dayjs } from "dayjs";
import {
  disabledDateBefore,
  disabledTimeBefore,
  isBeforeMinFromNow,
  minDateTimeFromNow,
} from "@/utils/datetime-constraints";
import {
  PanelLeftClose,
  PanelLeftOpen,
  Pencil,
  Plus,
  RotateCcw,
  Search,
  Trash2,
} from "lucide-react";
import { getDateTimeFormat } from "@/stores/system-config";
import { SCROLL_TO_FIRST_ERROR } from "@/constants/forms";
import {
  createResourceApi,
  deleteResourceApi,
  getResourceApi,
  listResourceApi,
  updateResourceApi,
  updateResourceEnabledApi,
  updateResourceVisibleApi,
  type ResourceRecord,
} from "@/api/system";
import { hasAccessByCodes } from "@/stores/access";
import { usePreferencesStore } from "@/stores/preferences";
import { displayText, EMPTY_CELL } from "@/utils/display";
import { allFieldPlaceholder } from "@/utils/placeholders";
import { listRowClassName, normalizeListColumns } from "@/utils/table-columns";
import { hasRichTextContent, sanitizeRichText } from "@/utils/rich-text";
import { iconNode } from "@/router/menu-utils";
import {
  formFieldValueEmpty,
  ValidatedFormItem,
} from "./FormItemLabel";
import { SwitchSettingRow } from "./SwitchSettingRow";
import { TableEllipsisTip } from "./TableEllipsisTip";
import { FormDrawer } from "./FormDrawer";
import { IconPicker } from "./IconPicker";
import { NumberStepper } from "./NumberStepper";
import { Page } from "./Page";
import { RichTextEditor } from "./RichTextEditor";
import { StorageImageUpload } from "./StorageImageUpload";
import { TablePanel } from "./TablePanel";
import {
  actionColumnWidth,
  TableActionGroup,
  type TableAction,
} from "./TableActionGroup";

const EMPTY_FILTERS: Record<string, unknown> = {};
const EMPTY_ROW_ACTIONS: RowAction[] = [];
const EMPTY_SEARCH_FILTERS: SearchFilterConfig[] = [];
const DEFAULT_SIDE_PANEL_WIDTH = 242;
const MIN_SIDE_PANEL_WIDTH = 180;
const MAX_SIDE_PANEL_WIDTH = 560;

export const ENABLED_OPTIONS = (): SelectOption[] => [
  { label: i18n.t("common.enabled"), value: true },
  { label: i18n.t("crud.disabled"), value: false },
];
/** @deprecated Use `ENABLED_OPTIONS`. */
export const STATUS_OPTIONS = ENABLED_OPTIONS;

export interface SelectOption {
  className?: string;
  disabled?: boolean;
  icon?: string;
  label: string;
  parentId?: number;
  value: boolean | number | string;
}

/** Missing `enabled` counts as enabled (legacy rows default to on). */
export function isEnabled(enabled: unknown): boolean {
  return enabled !== false;
}
/** @deprecated Use `isEnabled`. */
export const isEnabledStatus = isEnabled;

/**
 * Flat picker rows: enabled rows plus the current ids that have since been
 * disabled. A disabled current value is kept so an edit form does not silently
 * drop a legacy reference; callers flag it as disabled and label it.
 */
export function selectableRows<T extends { id: number; enabled?: unknown }>(
  rows: T[],
  currentIds: Iterable<number>,
): Array<{ disabled: boolean; row: T }> {
  const keep = new Set(currentIds);
  return rows
    .filter((row) => isEnabled(row.enabled) || keep.has(Number(row.id)))
    .map((row) => ({ row, disabled: !isEnabled(row.enabled) }));
}

/**
 * Select/TreeSelect tag renderer for pickers that preserve disabled references
 * (`selectableRows` / `selectableTreeRows`). antd 6 hides the × on any tag whose
 * option is disabled (`closable = !disabled && !itemDisabled` in
 * @rc-component/select), so a preserved-but-disabled reference could be seen
 * but never removed. `onClose` itself is safe to call — Select only filters the
 * value out and never re-checks `disabled` — so we mirror antd's default tag
 * markup and force the remove button on. The option stays disabled in the
 * dropdown, so a dropped reference still cannot be picked again.
 *
 * `canRemove` opts individual values out of the forced × (e.g. a role pinned by
 * a business rule that would re-add it anyway). Defaults to every value.
 * The `+N` overflow tag has `onClose === undefined` and is always left plain.
 */
export function selectableTagRender(
  {
    label,
    value,
    disabled,
    onClose,
    isMaxTag,
  }: {
    label: ReactNode;
    value: unknown;
    disabled: boolean;
    onClose: (event?: ReactMouseEvent<HTMLElement, MouseEvent>) => void;
    isMaxTag: boolean;
  },
  canRemove: (value: unknown) => boolean = () => true,
): ReactElement {
  // The +N summary tag isn't a real value; a pinned option must keep antd's
  // greyed-out look without a × so it can't be removed.
  if (
    isMaxTag ||
    typeof onClose !== "function" ||
    (disabled && !canRemove(value))
  ) {
    return (
      <span
        className={`ant-select-selection-item${disabled ? " ant-select-selection-item-disabled" : ""}`}
      >
        <span className="ant-select-selection-item-content">{label}</span>
      </span>
    );
  }
  return (
    <span
      className={`ant-select-selection-item${disabled ? " ant-select-selection-item-disabled" : ""}`}
      title={typeof label === "string" ? label : undefined}
    >
      <span className="ant-select-selection-item-content">{label}</span>
      <span
        role="button"
        aria-label={`remove${value === undefined ? "" : ` ${String(value)}`}`}
        className="ant-select-selection-item-remove"
        onMouseDown={(event) => {
          // Keep focus/selection on the Select; mirror antd's TransBtn.
          event.preventDefault();
        }}
        onClick={(event) => {
          event.stopPropagation();
          onClose(event);
        }}
        style={{ userSelect: "none", WebkitUserSelect: "none" }}
      >
        <CloseOutlined />
      </span>
    </span>
  );
}

/**
 * Tree picker rows: same rule as selectableRows, but an enabled child keeps its
 * ancestors even when they are disabled, otherwise the tree loses its shape.
 */
export function selectableTreeRows<
  T extends { id: number; parentId?: unknown; enabled?: unknown },
>(rows: T[], currentIds: Iterable<number>): Array<{ disabled: boolean; row: T }> {
  const byId = new Map(rows.map((row) => [Number(row.id), row]));
  const keep = new Set<number>();
  // Every enabled row is a seed, not just the current form values: an enabled
  // child under a disabled parent would otherwise be orphaned and disappear
  // from the tree on create forms too.
  const seeds = [
    ...currentIds,
    ...rows.filter((row) => isEnabled(row.enabled)).map((row) => Number(row.id)),
  ];
  for (const id of seeds) {
    let current = Number(id);
    while (current > 0 && !keep.has(current)) {
      keep.add(current);
      current = Number(byId.get(current)?.parentId || 0);
    }
  }
  return rows
    .filter((row) => isEnabled(row.enabled) || keep.has(Number(row.id)))
    .map((row) => ({ row, disabled: !isEnabled(row.enabled) }));
}

/**
 * Reattach rows whose parent was filtered out to the tree root. Call this at
 * picker boundaries that deliberately drop rows; the generic tree builders
 * must keep their original "missing parent means hidden" semantics so one
 * picker cannot accidentally resurrect another picker's excluded subtree.
 */
export function reparentOrphanRows<
  T extends { parentId?: unknown; id?: unknown; value?: unknown },
>(rows: T[]): T[] {
  const rowID = (row: T): number => Number((row as { id?: unknown }).id ?? (row as { value?: unknown }).value);
  const byId = new Map(rows.map((row) => [rowID(row), row]));
  return rows.map((row) => {
    let parent = Number(row.parentId || 0);
    if (!parent || !byId.has(parent)) {
      return parent ? ({ ...row, parentId: 0 } as T) : row;
    }
    // Break dirty parent cycles as well: every row in the loop goes to root.
    const seen = new Set<number>([rowID(row)]);
    while (parent > 0 && !seen.has(parent)) {
      seen.add(parent);
      parent = Number(byId.get(parent)?.parentId || 0);
      if (parent > 0 && !byId.has(parent)) return row;
    }
    return parent > 0 ? ({ ...row, parentId: 0 } as T) : row;
  });
}
interface FieldOptionLoaderContext {
  editing: ResourceRecord | null;
  keyword?: string;
  values: Record<string, unknown>;
}
interface FieldRulesContext {
  editing: ResourceRecord | null;
  getFieldValue: (name: string) => unknown;
}
interface FieldChangeContext {
  getFieldValue: (name: string) => unknown;
  setFieldValue: (name: string, value: unknown) => void;
}
/**
 * Context for a control rendered inside a text field's trailing slot. The
 * handlers read and write the form directly, so a button can act on the field it
 * sits in and on the field it fills.
 */
interface FieldSuffixContext extends FieldChangeContext {
  editing: ResourceRecord | null;
}
export type FieldType =
  | "datetime"
  | "icon"
  | "image"
  | "input"
  | "number"
  | "password"
  | "rich-text"
  | "select"
  | "switch"
  | "textarea"
  | "tree-select"
  | "segmented";

function asDayjs(value: unknown): Dayjs | undefined {
  if (value == null || value === "") return undefined;
  if (dayjs.isDayjs(value)) return value;
  const parsed = dayjs(value as string | number | Date);
  return parsed.isValid() ? parsed : undefined;
}

/** Explicit empty values for create forms — antd skips `undefined` in setFieldsValue. */
function emptyValueForField(field: FieldConfig): unknown {
  switch (field.type) {
    case "switch":
      return field.numeric ? 0 : false;
    case "rich-text":
    case "textarea":
    case "password":
    case "input":
      return "";
    case "select":
    case "tree-select":
      return field.mode === "multiple" ? [] : undefined;
    default:
      return undefined;
  }
}

function applyCreateEmptyDefaults(
  values: Record<string, unknown>,
  fields: FieldConfig[],
): Record<string, unknown> {
  const next = { ...values };
  fields.forEach((field) => {
    if (next[field.key] === undefined)
      next[field.key] = emptyValueForField(field);
  });
  return next;
}

export function isListOperableSwitchField(field: FieldConfig): boolean {
  if (field.type !== "switch") return false;
  if (field.listOnly) return true;
  return field.key === "enabled";
}

export interface FieldConfig {
  allowClear?: boolean;
  dependencies?: string[];
  /**
   * Read-only while editing. `true` locks the field for every record; a
   * function decides per record, for rows the backend owns only in some cases
   * (e.g. a route-synced permission button vs. one an admin created).
   * Locked fields are still sent: the update endpoint owns a full record, and
   * the server keeps its own copy of anything it owns.
   */
  disabledOnEdit?: boolean | ((editing: ResourceRecord | null) => boolean);
  hiddenOnCreate?: boolean;
  /** Hide this field while editing (e.g. create-only password). */
  hiddenOnEdit?: boolean;
  /**
   * Boolean toggles that operators change from the list, not create/edit drawers.
   * `enabled` switches are treated as list-only by default.
   */
  listOnly?: boolean;
  /** Summary under the title when a boolean switch is on. */
  switchDescriptionOn?: string;
  /** Summary under the title when a boolean switch is off. */
  switchDescriptionOff?: string;
  /**
   * Help text shown on hover of the icon beside a switch setting row's title.
   * Only rendered for switch fields that use SwitchSettingRow.
   */
  tooltip?: string;
  /**
   * 字段说明，直接展示在控件下方（Form.Item extra，样式同 `.config-form-extra`）。
   * 例如 Cron / 邮箱 / URL 示例、「留空保持不变」、校验规则等。
   */
  extra?: string | ((ctx: { editing: boolean }) => string | undefined);
  /** Unit text rendered inside a number field's trailing slot, e.g. `MB` / `天`. */
  unit?: string;
  key: string;
  label: string;
  mode?: "multiple" | "tags";
  numeric?: boolean;
  /**
   * Called after this field's value changes, with helpers for writing sibling
   * fields — e.g. fill a source-text field from the option that was picked.
   */
  onChange?: (value: unknown, helpers: FieldChangeContext) => void;
  optionDependencies?: string[];
  /**
   * Dropdown selects only: value to adopt when the current one is no longer
   * offered after `optionDependencies` change (e.g. scope=inherit is invalid
   * once the menu type becomes a directory). A function picks from the fresh
   * options; `{ value: undefined }` clears the field.
   */
  optionFallback?:
    | { value?: unknown }
    | ((available: readonly SelectOption[]) => unknown);
  optionLoader?: (context: FieldOptionLoaderContext) => Promise<SelectOption[]>;
  options?: SelectOption[];
  /**
   * @deprecated Use `extra` for example copy; only `placeholderLoader` keeps
   * dynamic select placeholders (e.g. inherited menu scope).
   */
  placeholder?: string;
  /**
   * Dynamic placeholder for selects (e.g. menu scope shows the parent's
   * effective scope while the stored value stays empty for inherit).
   * Reloaded with `optionDependencies`.
   */
  placeholderLoader?: (
    context: FieldOptionLoaderContext,
  ) => Promise<string | undefined>;
  remoteSearch?: boolean;
  required?: boolean;
  /**
   * Conditional required marker (asterisk) derived from other form values —
   * e.g. local storage needs a path while S3 uses endpoint/bucket instead.
   * Pair with `rules` for the actual validation message; this only decides
   * whether the field is marked required.
   */
  requiredWhen?: (context: FieldRulesContext) => boolean;
  /** Keep required fixed-option selects as a dropdown instead of a segmented control. */
  selectAsDropdown?: boolean;
  /** Select / TreeSelect: allow typing to filter options (default true). */
  showSearch?: boolean;
  /**
   * Datetime fields only: earliest selectable time is now + N minutes
   * (disabledDate / disabledTime + form validation). 0 means strictly after
   * now — at minute precision, the next minute is the earliest choice.
   */
  minFromNowMinutes?: number;
  /**
   * Datetime fields only: pre-fill `minFromNowMinutes` on create (default true).
   * Set false for optional fields whose empty state means "publish now".
   */
  autoFillMinFromNow?: boolean;
  /** Hide the picker's "Today / 此刻" shortcut when set to false. */
  showToday?: boolean;
  rules?: FormRule[] | ((context: FieldRulesContext) => FormRule[]);
  /**
   * Renders a control inside the text field's trailing slot — e.g. a per-field
   * action button. It sits in the input rather than in a row of its own so the
   * action reads as belonging to that field.
   */
  suffix?: (context: FieldSuffixContext) => ReactNode;
  treeTitleRender?: (node: SelectTreeNode) => ReactNode;
  /** TreeSelect: expand every branch when the dropdown opens (default true). */
  treeDefaultExpandAll?: boolean;
  /** Show checkboxes in the tree dropdown; defaults to true when `mode` is multiple. */
  treeCheckable?: boolean;
  /** When checkable, parent and child selections do not cascade. */
  treeCheckStrictly?: boolean;
  /**
   * TreeSelect multiple: which checked nodes end up in the value. Defaults to
   * SHOW_CHILD (leaf ids only). For consumers that match ids exactly — e.g. the
   * notice audience, where a department id is compared as-is — use SHOW_ALL so
   * a checked parent is submitted alongside its children.
   */
  treeCheckedStrategy?: "SHOW_ALL" | "SHOW_CHILD" | "SHOW_PARENT";
  /**
   * Select/TreeSelect multiple: cap the visible tags. `"responsive"` fits as
   * many as the control width allows; a number caps them explicitly.
   */
  maxTagCount?: number | "responsive";
  /** Summary tag for hidden selections, e.g. `+2` instead of antd's `+ 2 ...`. */
  maxTagPlaceholder?: (omittedValues: unknown[]) => ReactNode;
  type?: FieldType;
  /**
   * Pick the control from the current form values, overriding `type` /
   * `typeOnCreate`. Used where one stored field has to look different per case
   * — e.g. the notice audience is a tree of departments but a flat
   * multi-select of people and roles. Re-evaluated on every form change, so
   * declare the fields it reads in `dependencies`.
   */
  typeWhen?: (getFieldValue: (name: string) => unknown) => FieldType;
  /**
   * Render as this control while creating, and as `type` while editing — e.g. a
   * business key that is picked from a list on create and locked afterwards.
   */
  typeOnCreate?: FieldType;
  /** Hide the field based on current form values (re-evaluated via dependencies). */
  visibleWhen?: (getFieldValue: (name: string) => unknown) => boolean;
}

function resolveFieldHelpText(
  field: FieldConfig,
  editing: boolean,
): string | undefined {
  const extra =
    typeof field.extra === "function"
      ? field.extra({ editing })
      : field.extra;
  return extra ?? field.placeholder;
}

function isSwitchSettingField(
  field: FieldConfig,
  type: FieldConfig["type"] | undefined,
): boolean {
  return (
    type === "switch" &&
    (field.switchDescriptionOn != null || field.switchDescriptionOff != null)
  );
}

function resolveControlPlaceholder(
  field: FieldConfig,
  loadedPlaceholder: string | undefined,
): string | undefined {
  if (loadedPlaceholder != null) return loadedPlaceholder;
  // Select / date controls otherwise inherit antd locale "请选择…" copy.
  if (
    field.type === "select" ||
    field.type === "tree-select" ||
    field.type === "datetime"
  ) {
    return "";
  }
  return undefined;
}

export interface ColumnConfig {
  align?: "center" | "left" | "right";
  dataIndex: string;
  /** Stable React/antd column key; required when several columns share a dataIndex. */
  key?: string;
  title: string;
  width?: number;
  render?: (value: unknown, record: ResourceRecord) => ReactNode;
  /**
   * Overrides the cell's display text, for code-defined preset labels whose
   * stored Chinese name is only a fallback (see menuLabel / permLabel). The
   * icon and ellipsis wrapper are still rendered by the page component.
   */
  displayLabel?: (record: ResourceRecord) => string;
  /** dataIndex of the icon field on the record. Renders an icon node before the cell text. */
  iconDataIndex?: string;
  /** Maps raw cell values to display labels (e.g. { directory: "目录", menu: "菜单" }). */
  labelMap?: Record<string, string>;
  /**
   * Wrap the cell text instead of truncating it with an ellipsis. For columns
   * whose value is a whole sentence the reader has to see at once (translations,
   * remarks): a tip on hover is no substitute for the text itself.
   */
  wrap?: boolean;
}
export interface SearchFilterConfig {
  key: string;
  label: string;
  options?: SelectOption[];
  placeholder?: string;
  width?: number;
  /** Render a date-range picker or a text input instead of a select. Text
   * filters match substrings; date ranges stage an ISO `start|end` value. */
  type?: "dateRange" | "text";
  /** For text filters, row fields matched against the value. Defaults to [key]. */
  matchKeys?: string[];
  /** Query-param keys written for the lower / upper bounds of a date range. */
  rangeKeys?: [string, string];
  /** For date ranges, prevent typing dates directly — calendar selection only.
   * Defaults to true for search filters (picker opens as one control). */
  inputReadOnly?: boolean;
}
export interface RowAction {
  danger?: boolean;
  /** 返回 true 时该行操作按钮置灰但仍显示。 */
  disabled?: (row: ResourceRecord) => boolean;
  hidden?: (row: ResourceRecord) => boolean;
  /** Icon-only control; label is tooltip / aria text. */
  icon: ReactNode;
  /** Force this action into the 「更多」overflow menu. */
  inMore?: boolean;
  label: string;
  onClick?: (row: ResourceRecord) => Promise<void> | void;
  /** When false, skip list reload after onClick (e.g. open a secondary drawer). */
  reload?: boolean;
  /** 打开新增弹窗并预填由该行派生出的默认值（如“新增下级”）。 */
  createValues?: (row: ResourceRecord) => Record<string, unknown>;
}
interface Props {
  columns: ColumnConfig[];
  cascadeEnabled?: boolean;
  createCode: string;
  /** Merge side-panel / filter values into create-form defaults. */
  createDefaultsFromFilters?: (
    filters: Record<string, unknown>,
  ) => Promise<Record<string, unknown>> | Record<string, unknown>;
  defaultValues?: Record<string, unknown>;
  deleteCode: string;
  /** Override the built-in delete action label (e.g. "移除" for tenant membership). */
  deleteLabel?: string;
  /** Override the built-in delete action icon. */
  deleteIcon?: ReactNode;
  /** Override the destructive confirmation copy for the built-in delete action. */
  deleteConfirmation?: {
    title: (name: string) => string;
    description?: string;
    okText?: string;
  };
  /** Override the toast shown after a successful built-in delete. */
  deleteSuccessMessage?: string;
  /** One-line explanation under the page heading (page scope, not a field hint). */
  description?: ReactNode;
  endpoint: string;
  extraSearchFilters?: SearchFilterConfig[];
  /**
   * Fixed query params merged into every list request, beside the search
   * filters (e.g. a language the page itself controls from its toolbar).
   */
  extraQuery?: Record<string, unknown>;
  fields: FieldConfig[];
  /** Hide the "add" button even when the account may create (e.g. a list that
   *  already contains every possible row, so there is nothing left to add). */
  hideCreate?: boolean;
  /** Hide the delete action even when the account may delete. */
  hideDelete?: boolean;
  /** Extra class on the list card (page-specific table layout). */
  listClassName?: string;
  /** When true, edit loads GET `${endpoint}/:id` and fills the form from detail. */
  loadDetailOnEdit?: boolean;
  /** Merge extra fields into the edit record before the drawer opens (e.g. grant-side data). */
  enrichRecordOnEdit?: (
    record: ResourceRecord,
  ) => Promise<ResourceRecord>;
  /**
   * Extra content rendered inside the drawer below the form (e.g. a user's
   * social bindings section). `reloadDetail` re-fetches the record being
   * edited without touching the form values, and `reloadList` refreshes the
   * table while the drawer stays open.
   */
  drawerExtra?: (context: {
    editing: ResourceRecord | null;
    reloadDetail: () => Promise<void>;
    reloadList: () => Promise<void>;
  }) => ReactNode;
  /** Map API record values into form fields (e.g. bytes → MB). */
  mapRecordValues?: (
    values: Record<string, unknown>,
    record: ResourceRecord,
  ) => Record<string, unknown>;
  /** Extra guard for the delete action (e.g. rows owned by a startup sync). */
  deleteDisabled?: (record: ResourceRecord) => boolean;
  /** Tooltip shown when deleteDisabled rejects the row. */
  deleteDisabledReason?: (record: ResourceRecord) => string;
  /** Map form values before create/update submit (e.g. MB → bytes). */
  mapSubmitValues?: (
    values: Record<string, unknown>,
    editing: ResourceRecord | null,
  ) => Record<string, unknown>;
  /**
   * Replace the built-in `DELETE ${endpoint}/:id` for rows addressed by a
   * business key rather than the id the list displays (e.g. a list whose rows
   * are preset entities and whose id is a display key).
   */
  onDelete?: (record: ResourceRecord) => Promise<void>;
  /** Fired after any successful write (create/update/delete/switch/row action). */
  onChanged?: () => void;
  paged?: boolean;
  parentKey?: string;
  /**
   * Field that addresses a row. Defaults to `id`; key-addressed pages (e.g.
   * translations) pass their business key so the table and edit/save actions
   * do not depend on a synthetic numeric id.
   */
  rowKey?: string;
  protectedField?: string;
  rowActions?: RowAction[];
  /**
   * Display name of a row, used by the delete confirmation so the dialog names
   * the object instead of just saying “删除”. Defaults to the first of
   * name / title / username / code the record actually has.
   */
  rowLabel?: (record: ResourceRecord) => string;
  /**
   * auto: filter on every keystroke, server-side.
   * submit: stage input, apply on query click / Enter, server-side.
   * local: filter on every keystroke against the loaded rows (keeps trees whole).
   * local-submit: stage input, apply on query click / Enter, against loaded rows.
   * none: no search controls.
   */
  searchMode?: "auto" | "local" | "local-submit" | "none" | "submit";
  /**
   * Fields the keyword box matches in local search modes. Defaults to
   * `name` + `code`; pass e.g. `["name"]` when the box is labelled as one
   * single field. Server-side modes ignore it (the endpoint decides).
   */
  searchKeys?: readonly string[];
  searchPlaceholder?: string;
  /**
   * Render Ant Design's inline error line under invalid fields. Defaults to
   * false (the resting placeholder carries empty/required messages). Turn it on
   * where the operator must see why a value was rejected — an invalid non-empty
   * value has no placeholder slot to show it.
   */
  showFieldErrors?: boolean;
  sidePanel?: (context: {
    filters: Record<string, unknown>;
    items: ResourceRecord[];
    searchedItems: ResourceRecord[];
    setFilter: (key: string, value: unknown) => void;
  }) => ReactNode;
  statusFilterAfterExtra?: boolean;
  /** Extra guard for the status Switch (e.g. block self-disable). */
  statusSwitchDisabled?: (record: ResourceRecord) => boolean;
  /**
   * Extra confirmation before a status switch applies. Return the modal
   * content to confirm (shown via Modal.confirm), or null to proceed
   * silently. The switch never applies while the modal is open.
   */
  statusSwitchConfirm?: (
    record: ResourceRecord,
    nextChecked: boolean,
  ) => Promise<ReactNode> | ReactNode;
  /** Bump to make the list reload without touching page/filter state. */
  reloadToken?: number;
  title: string;
  /** Override the drawer title when creating (defaults to crud.createTitle). */
  createTitle?: ReactNode;
  /** Override the create button's label (defaults to common.add). */
  createButtonLabel?: ReactNode;
  /** Override the drawer title when editing (defaults to crud.editTitle). */
  editTitle?: ReactNode;
  /** Extra controls rendered next to the create button in the list toolbar. */
  toolbarExtra?: ReactNode;
  /** Tabs (or similar) rendered flush atop the list panel, e.g. a group switch. */
  headerTabs?: ReactNode;
  tree?: boolean;
  updateCode: string;
  /** Per-row guard that greys out the built-in edit button (e.g. published rows are read-only). */
  updateDisabled?: (row: ResourceRecord) => boolean;
  /** Skip the built-in enabled/disabled status filter (string-status lists filter via extraSearchFilters). */
  hideStatusFilter?: boolean;
  /** Hide the generic keyword box when the page searches only via named filters. */
  hideKeyword?: boolean;
  /** Render every row action as an icon instead of collapsing extras into 「更多」. Defaults on. */
  actionsShowAll?: boolean;
}

function mapEnabledInPlace(
  items: ResourceRecord[],
  id: string | number,
  enabled: boolean,
  cascade: boolean,
  rowKey: string,
): ResourceRecord[] {
  return items.map((item) => {
    if (item[rowKey] === id) {
      const next: ResourceRecord = { ...item, enabled };
      if (cascade && !enabled && Array.isArray(item.children)) {
        next.children = disableEnabledTree(item.children as ResourceRecord[]);
      }
      return next;
    }
    return Array.isArray(item.children)
      ? {
          ...item,
          children: mapEnabledInPlace(
            item.children as ResourceRecord[],
            id,
            enabled,
            cascade,
            rowKey,
          ),
        }
      : item;
  });
}

function mapRecordInPlace(
  items: ResourceRecord[],
  id: string | number,
  values: Record<string, unknown>,
  rowKey: string,
): ResourceRecord[] {
  return items.map((item) => {
    if (item[rowKey] === id) return { ...item, ...values };
    return Array.isArray(item.children)
      ? {
          ...item,
          children: mapRecordInPlace(
            item.children as ResourceRecord[],
            id,
            values,
            rowKey,
          ),
        }
      : item;
  });
}

function disableEnabledTree(items: ResourceRecord[]): ResourceRecord[] {
  return items.map((item) => ({
    ...item,
    enabled: false,
    ...(Array.isArray(item.children)
      ? { children: disableEnabledTree(item.children as ResourceRecord[]) }
      : {}),
  }));
}

function buildTree(
  items: ResourceRecord[],
  parentKey: string,
  depth = 0,
): ResourceRecord[] {
  const map = new Map<
    number,
    ResourceRecord & { children?: ResourceRecord[] }
  >();
  const roots: Array<ResourceRecord & { children?: ResourceRecord[] }> = [];
  items.forEach((item) => map.set(item.id, { ...item, __treeDepth: depth }));
  items.forEach((item) => {
    const node = map.get(item.id);
    if (!node) return;
    const parent = map.get(Number(item[parentKey] || 0));
    if (parent) (parent.children ||= []).push(node);
    else roots.push(node);
  });
  const assignDepth = (
    nodes: Array<ResourceRecord & { children?: ResourceRecord[] }>,
    level: number,
  ) =>
    nodes.forEach((node) => {
      node.__treeDepth = level;
      if (node.children)
        assignDepth(
          node.children as Array<
            ResourceRecord & { children?: ResourceRecord[] }
          >,
          level + 1,
        );
    });
  assignDepth(roots, depth);
  return roots;
}

/** Fields a keyword search looks at unless the page narrows them. */
const DEFAULT_SEARCH_KEYS: readonly string[] = ["name", "code"];

function recordMatchesKeyword(
  item: ResourceRecord,
  keyword: string,
  keys: readonly string[] = DEFAULT_SEARCH_KEYS,
): boolean {
  const value = keyword.trim().toLowerCase();
  if (!value) return true;
  return keys.some((key) =>
    String(item[key] ?? "")
      .toLowerCase()
      .includes(value),
  );
}

function recordMatchesFilters(
  item: ResourceRecord,
  keyword: string,
  enabledFilter: boolean | undefined,
  filters: Record<string, unknown>,
  keys: readonly string[] = DEFAULT_SEARCH_KEYS,
  textFilters: readonly SearchFilterConfig[] = [],
): boolean {
  if (!recordMatchesKeyword(item, keyword, keys)) return false;
  if (enabledFilter === true || enabledFilter === false) {
    if (isEnabled(item.enabled) !== enabledFilter) return false;
  }
  return Object.entries(filters).every(([key, value]) => {
    if (value === undefined || value === null || value === "") return true;
    const textFilter = textFilters.find((filter) => filter.key === key);
    if (!textFilter) return String(item[key] ?? "") === String(value);
    const needle = String(value).trim().toLowerCase();
    if (!needle) return true;
    return (textFilter.matchKeys ?? [key]).some((field) =>
      String(item[field] ?? "")
        .toLowerCase()
        .includes(needle),
    );
  });
}

function localFilterItems(
  items: ResourceRecord[],
  keyword: string,
  enabledFilter: boolean | undefined,
  filters: Record<string, unknown>,
  parentKey: string,
  keys: readonly string[] = DEFAULT_SEARCH_KEYS,
  textFilters: readonly SearchFilterConfig[] = [],
): ResourceRecord[] {
  const hasFilters =
    keyword.trim() ||
    enabledFilter === true ||
    enabledFilter === false ||
    Object.values(filters).some(
      (value) => value !== undefined && value !== null && value !== "",
    );
  if (!hasFilters) return items;
  const byID = new Map(items.map((item) => [Number(item.id), item]));
  const included = new Set<number>();
  items.forEach((item) => {
    if (
      !recordMatchesFilters(
        item,
        keyword,
        enabledFilter,
        filters,
        keys,
        textFilters,
      )
    )
      return;
    let current: ResourceRecord | undefined = item;
    while (current) {
      const id = Number(current.id);
      if (!Number.isFinite(id) || included.has(id)) break;
      included.add(id);
      current = byID.get(Number(current[parentKey] || 0));
    }
  });
  return items.filter((item) => included.has(Number(item.id)));
}

export interface SelectTreeNode {
  children?: SelectTreeNode[];
  disabled?: boolean;
  icon?: string;
  key: string | number;
  label: string;
  title?: ReactNode;
  value: string | number;
}
/** Flat id list from TreeSelect values (plain ids or labelInValue with treeCheckStrictly). */
export function normalizeTreeSelectIds(value: unknown): number[] {
  if (!Array.isArray(value)) return [];
  return value
    .map((item) => {
      if (item != null && typeof item === "object" && "value" in item) {
        return Number((item as { value: unknown }).value);
      }
      return Number(item);
    })
    .filter((id) => Number.isFinite(id) && id > 0);
}

/** Strict TreeSelect values are label/value objects even when the form stores ids. */
function toStrictTreeValue(value: unknown): Array<{ value: number }> {
  return normalizeTreeSelectIds(value).map((id) => ({ value: id }));
}

export function buildSelectTree(
  items: SelectOption[],
  parentId = 0,
  renderTitle?: (node: SelectTreeNode) => ReactNode,
): SelectTreeNode[] {
  return items
    .filter((item) => Number(item.parentId || 0) === parentId)
    .map((item) => {
      const children = buildSelectTree(items, Number(item.value), renderTitle);
      const value = item.value as string | number;
      const node: SelectTreeNode = {
        key: value,
        label: item.label,
        value,
        ...(item.icon ? { icon: item.icon } : {}),
        ...(item.disabled ? { disabled: true } : {}),
        ...(children.length ? { children } : {}),
      };
      node.title = renderTitle ? (
        renderTitle(node)
      ) : (
        <span className="department-tree-title">
          <span>{node.label}</span>
        </span>
      );
      return node;
    });
}

export function ResourceCrudPage({
  cascadeEnabled = false,
  columns,
  createCode,
  createDefaultsFromFilters,
  defaultValues = { sort: 0, enabled: true },
  deleteCode,
  deleteConfirmation,
  deleteDisabled,
  deleteDisabledReason,
  deleteIcon,
  deleteLabel,
  deleteSuccessMessage,
  description,
  endpoint,
  extraSearchFilters = EMPTY_SEARCH_FILTERS,
  extraQuery,
  fields,
  hideCreate = false,
  hideDelete = false,
  listClassName,
  loadDetailOnEdit = false,
  enrichRecordOnEdit,
  drawerExtra,
  mapRecordValues,
  mapSubmitValues,
  onDelete,
  onChanged,
  paged = false,
  parentKey = "parentId",
  rowKey = "id",
  protectedField = "isSystem",
  rowActions = EMPTY_ROW_ACTIONS,
  rowLabel,
  searchMode = "auto",
  searchKeys = DEFAULT_SEARCH_KEYS,
  searchPlaceholder,
  showFieldErrors = false,
  sidePanel,
  statusFilterAfterExtra = false,
  statusSwitchDisabled,
  statusSwitchConfirm,
  reloadToken,
  title,
  createTitle,
  createButtonLabel,
  editTitle,
  toolbarExtra,
  headerTabs,
  tree = false,
  updateCode,
  updateDisabled,
  hideStatusFilter = false,
  hideKeyword = false,
  actionsShowAll = true,
}: Props) {
  const { t } = useTranslation();
  const [sidePanelCollapsed, setSidePanelCollapsed] = useState(false);
  const [sidePanelWidth, setSidePanelWidth] = useState(DEFAULT_SIDE_PANEL_WIDTH);
  const sidePanelLayoutRef = useRef<HTMLDivElement>(null);
  const sidePanelDragRef = useRef<{
    pointerId: number;
    startX: number;
    startWidth: number;
    bodyCursor: string;
    bodyUserSelect: string;
  } | null>(null);
  // local modes filter against already-loaded rows; staged modes wait for the
  // query button / Enter before applying the typed value.
  const isLocalSearch = searchMode === "local" || searchMode === "local-submit";
  const isStagedSearch = searchMode === "submit" || searchMode === "local-submit";
  const resolvedSearchPlaceholder =
    searchPlaceholder ?? t("crud.searchPlaceholder");
  const defaults = useMemo(() => defaultValues, []);
  const [form] = Form.useForm<Record<string, unknown>>();
  /** Invalidates in-flight edit detail loads after create opens or another edit starts. */
  const editLoadGenRef = useRef(0);
  const [items, setItems] = useState<ResourceRecord[]>([]);
  const [sourceItems, setSourceItems] = useState<ResourceRecord[]>([]);
  const [total, setTotal] = useState(0);
  const [keyword, setKeyword] = useState("");
  const [searchKeyword, setSearchKeyword] = useState("");
  const [enabledFilter, setEnabledFilter] = useState<boolean>();
  const [searchEnabledFilter, setSearchEnabledFilter] = useState<boolean>();
  const [filterValues, setFilterValues] = useState<Record<string, unknown>>({});
  const [searchFilterValues, setSearchFilterValues] = useState<
    Record<string, unknown>
  >({});
  /** Bumped on reset so RangePicker remounts and cannot keep a stale display. */
  const [searchFilterEpoch, setSearchFilterEpoch] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(
    usePreferencesStore.getState().preferences.custom.defaultTableSize,
  );
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [editing, setEditing] = useState<ResourceRecord | null>(null);
  const [open, setOpen] = useState(false);
  const [switchUpdatingKey, setSwitchUpdatingKey] = useState<string | null>(null);
  const [createOverrides, setCreateOverrides] = useState<
    Record<string, unknown>
  >({});
  // Baseline-only corrections (e.g. a scope fallback that drops `inherit` on
  // a directory) must not change the keyed Form's createOverrides, or the
  // form would remount and lose the operator's type/parent selection.
  const [baselineOverrides, setBaselineOverrides] = useState<
    Record<string, unknown>
  >({});
  const [options, setOptions] = useState<Record<string, SelectOption[]>>({});
  const [fieldPlaceholders, setFieldPlaceholders] = useState<
    Record<string, string | undefined>
  >({});
  const [optionSearch, setOptionSearch] = useState<Record<string, string>>({});
  const watchedValues = Form.useWatch([], form) as
    | Record<string, unknown>
    | undefined;
  const optionDependencyKey = JSON.stringify(
    fields.map((field) => [
      field.key,
      ...(field.optionDependencies || []).map(
        (dependency) => watchedValues?.[dependency],
      ),
    ]),
  );
  const optionSearchKey = JSON.stringify(
    fields.map((field) => [
      field.key,
      field.remoteSearch ? optionSearch[field.key] || "" : "",
    ]),
  );
  const setFilter = useCallback((key: string, value: unknown) => {
    setFilterValues((previous) => ({ ...previous, [key]: value }));
  }, []);
  const searchedItems = useMemo(
    () =>
      isLocalSearch
        ? sourceItems.filter((item) =>
            recordMatchesFilters(
              item,
              keyword,
              enabledFilter,
              Object.fromEntries(
                Object.entries(filterValues).filter(
                  ([key]) => key !== "groupName",
                ),
              ),
              searchKeys,
              extraSearchFilters,
            ),
          )
        : items,
    [extraSearchFilters, filterValues, isLocalSearch, items, keyword, searchKeys, sourceItems, enabledFilter],
  );
  const activeFilters = filterValues;
  const remoteKeyword =
    isLocalSearch || searchMode === "none" ? "" : keyword;
  const remoteEnabled =
    isLocalSearch || searchMode === "none" ? undefined : enabledFilter;
  const remoteFilters = useMemo(
    () =>
      isLocalSearch || searchMode === "none" ? EMPTY_FILTERS : activeFilters,
    [activeFilters, isLocalSearch, searchMode],
  );
  // Pages pass `extraQuery` inline, so its identity changes on every render;
  // the serialized form is the stable dependency that reloads the list only
  // when a param actually changes.
  const extraQueryKey = JSON.stringify(extraQuery ?? null);
  const stableExtraQuery = useMemo(
    () =>
      extraQuery
        ? (JSON.parse(extraQueryKey) as Record<string, unknown>)
        : EMPTY_FILTERS,
    [extraQueryKey],
  );
  // 外部固定参数变化（如分组 tab 切换）时回到第一页再加载
  const extraQueryFirstRun = useRef(true);
  useEffect(() => {
    if (extraQueryFirstRun.current) {
      extraQueryFirstRun.current = false;
      return;
    }
    setPage(1);
  }, [extraQueryKey]);
  const load = useCallback(async () => {
    setLoading(true);
    try {
      const result = await listResourceApi<
        ResourceRecord[] | { items: ResourceRecord[]; total: number }
      >(endpoint, {
        keyword: remoteKeyword,
        page,
        pageSize,
        enabled: remoteEnabled,
        ...remoteFilters,
        ...stableExtraQuery,
      });
      const next = Array.isArray(result) ? result : result.items;
      setSourceItems(next);
      setItems(tree ? buildTree(next, parentKey) : next);
      setTotal(
        isLocalSearch
          ? next.length
          : Array.isArray(result)
            ? result.length
            : result.total,
      );
    } finally {
      setLoading(false);
    }
  }, [
    endpoint,
    page,
    pageSize,
    parentKey,
    remoteFilters,
    remoteKeyword,
    remoteEnabled,
    stableExtraQuery,
    reloadToken,
    tree,
  ]);
  useEffect(() => {
    void load();
  }, [load]);
  useEffect(() => {
    if (!isLocalSearch) return;
    const filtered = localFilterItems(
      sourceItems,
      keyword,
    enabledFilter,
    filterValues,
      parentKey,
      searchKeys,
      extraSearchFilters,
    );
    setItems(tree ? buildTree(filtered, parentKey) : filtered);
    setTotal(filtered.length);
  }, [
    extraSearchFilters,
    filterValues,
    isLocalSearch,
    keyword,
    parentKey,
    searchKeys,
    sourceItems,
    enabledFilter,
    tree,
  ]);
  useEffect(() => {
    if (!open) return;
    const values = form.getFieldsValue();
    void Promise.all(
      fields.map(async (field) => {
        if (field.hiddenOnCreate && !editing) return [field.key, []] as const;
        return [
          field.key,
          field.options ||
            (await field.optionLoader?.({
              editing,
              keyword: optionSearch[field.key],
              values,
            })) ||
            [],
        ] as const;
      }),
    ).then((entries) => {
      setOptions(Object.fromEntries(entries));
      void Promise.all(
        fields.map(async (field) => {
          if (!field.placeholderLoader) return [field.key, undefined] as const;
          const text = await field.placeholderLoader({
            editing,
            keyword: optionSearch[field.key],
            values,
          });
          return [field.key, text] as const;
        }),
      ).then((placeholderEntries) => {
        setFieldPlaceholders(Object.fromEntries(placeholderEntries));
      });
      // A required single select renders as a Segmented, which highlights its
      // first option without the form ever learning about it. Adopt what the
      // operator sees, otherwise the drawer shows 目录 and saving still
      // reports the field as unset. The same rule has to hold when the offered
      // options change underneath a value that was already adopted: picking a
      // page as the parent leaves 按钮 as the only type, and a stale 目录 must
      // not survive behind an unselected control and be submitted.
      entries.forEach(([key, available]) => {
        const field = fields.find((item) => item.key === key);
        if (
          field &&
          field.selectAsDropdown &&
          field.type === "select" &&
          "optionFallback" in field &&
          available.length
        ) {
          // Select-backed fields keep a value only while the current
          // dependencies still offer it. The menu scope field uses this to
          // drop `inherit` when the type becomes a directory, and to restore
          // it for pages/buttons.
          const current = form.getFieldValue(key);
          if (available.some((item) => item.value === current)) return;
          const configured = field.optionFallback;
          if (configured === undefined) return;
          const next =
            typeof configured === "function"
              ? configured(available)
              : configured.value;
          form.setFieldValue(key, next);
          if (editing) {
            setEditing((prev) =>
              !prev || Object.is(prev[key], next) ? prev : { ...prev, [key]: next },
            );
          } else {
            setBaselineOverrides((prev) =>
              Object.is(prev[key], next) ? prev : { ...prev, [key]: next },
            );
          }
          return;
        }
        if (
          !field?.required ||
          field.selectAsDropdown ||
          field.type !== "select" ||
          field.remoteSearch ||
          field.mode ||
          key === parentKey ||
          !available.length
        )
          return;
        // Hidden fields (e.g. notice targetType on announcements) must keep
        // their defaults — adopting the first option would dirty the drawer.
        if (
          field.visibleWhen &&
          !field.visibleWhen((name) => form.getFieldValue(name))
        )
          return;
        const current = form.getFieldValue(key);
        const stillOffered = available.some((item) => item.value === current);
        if (current != null && stillOffered) return;
        const next = available[0].value;
        form.setFieldValue(key, next);
        // Keep FormDrawer's initialValues baseline in sync: antd 6 treats
        // setFieldValue as touched, so the guard compares values, not touch.
        // When the segmented type switches after a parent change, carry the
        // current parent into createOverrides so the keyed form remount keeps
        // the tree selection the operator just made.
        const parentSnapshot =
          key === "type" ? form.getFieldValue(parentKey) : undefined;
        if (editing) {
          setEditing((prev) =>
            !prev || Object.is(prev[key], next) ? prev : { ...prev, [key]: next },
          );
        } else if (key === "type") {
          setCreateOverrides((prev) => {
            const nextOverrides: Record<string, unknown> = { ...prev, [key]: next };
            if (parentSnapshot != null && parentSnapshot !== "") {
              nextOverrides[parentKey] = parentSnapshot;
            }
            return Object.is(prev[key], next) &&
              Object.is(prev[parentKey], parentSnapshot)
              ? prev
              : nextOverrides;
          });
        } else {
          // Other fields only need their value corrected. Changing
          // createOverrides would change the keyed Form and remount it, which
          // drops whatever the operator picked in a sibling (e.g. 通知 →
          // 公告 bounce when the target type adopts its first option).
          setBaselineOverrides((prev) =>
            Object.is(prev[key], next) ? prev : { ...prev, [key]: next },
          );
        }
      });
    });
  }, [
    editing,
    fields,
    form,
    open,
    optionDependencyKey,
    optionSearch,
    optionSearchKey,
    parentKey,
  ]);
  const normalizeFormValues = useCallback(
    (record: ResourceRecord) => {
      const values: Record<string, unknown> = { ...defaults, ...record };
      fields.forEach((field) => {
        // Always coerce switches to boolean so 0/1 from the API cannot look
        // like an edit against Switch's true/false store values.
        if (field.type === "switch")
          values[field.key] = field.numeric
            ? Number(values[field.key] ?? 0) === 1
            : Boolean(values[field.key]);
        if (field.type === "password") {
          const secret = values[field.key];
          if (secret === "********" || secret == null) values[field.key] = "";
        }
        if (field.type === "datetime") {
          values[field.key] = asDayjs(values[field.key])?.second(0).millisecond(0);
        }
        if (field.type === "rich-text") {
          values[field.key] = hasRichTextContent(values[field.key])
            ? sanitizeRichText(values[field.key])
            : "";
        }
        if (
          (field.type === "select" || field.type === "tree-select") &&
          field.mode === "multiple"
        ) {
          const raw = values[field.key];
          values[field.key] = Array.isArray(raw)
            ? raw.map((item) => Number(item))
            : [];
        }
        if (field.key === parentKey) {
          const parent = Number(values[field.key]);
          if (!Number.isFinite(parent) || parent <= 0)
            values[field.key] = undefined;
        }
      });
      const mapped = mapRecordValues ? mapRecordValues(values, record) : values;
      // Only form fields belong in the drawer baseline — record meta (id,
      // status, publisherName, …) would otherwise always look like an edit.
      const keys = new Set([
        ...fields.map((field) => field.key),
        ...Object.keys(defaults),
      ]);
      return Object.fromEntries(
        [...keys].map((key) => [key, mapped[key]]),
      );
    },
    [defaults, fields, mapRecordValues, parentKey],
  );
  const editValues = useMemo(() => {
    if (!editing) return undefined;
    return normalizeFormValues(editing);
  }, [editing, normalizeFormValues]);
  const fillMinFromNowDefaults = useCallback(
    (values: Record<string, unknown>) => {
      const next = { ...values };
      fields.forEach((field) => {
        if (
          field.type !== "datetime" ||
          field.minFromNowMinutes == null ||
          field.autoFillMinFromNow === false ||
          (next[field.key] != null && next[field.key] !== "")
        ) {
          return;
        }
        next[field.key] = minDateTimeFromNow(field.minFromNowMinutes);
      });
      return next;
    },
    [fields],
  );
  const createValues = useMemo(
    () => {
      const merged = fillMinFromNowDefaults({ ...defaults, ...createOverrides });
      const keys = new Set([
        ...fields.map((field) => field.key),
        ...Object.keys(defaults),
      ]);
      return applyCreateEmptyDefaults(
        Object.fromEntries([...keys].map((key) => [key, merged[key]])),
        fields,
      );
    },
    [createOverrides, defaults, fields, fillMinFromNowDefaults],
  );
  const formInitialValues = useMemo(
    () =>
      editing
        ? editValues
        : { ...createValues, ...baselineOverrides },
    [baselineOverrides, createValues, editValues, editing],
  );
  const formValuesOf = useCallback(
    (record: ResourceRecord) => normalizeFormValues(record),
    [normalizeFormValues],
  );
  // Most pages are addressed by a numeric id; key-addressed ones pass rowKey
  // so edit/save/delete use the same field the table uses for its row key.
  const identityOf = useCallback(
    (record: ResourceRecord): string | number => {
      const value = record[rowKey];
      return typeof value === "number" || typeof value === "string" ? value : "";
    },
    [rowKey],
  );
  const openCreateWith = (overrides: Record<string, unknown>) => {
    editLoadGenRef.current += 1;
    const values = applyCreateEmptyDefaults(
      fillMinFromNowDefaults({ ...defaults, ...overrides }),
      fields,
    );
    setCreateOverrides(overrides);
    setBaselineOverrides({});
    setEditing(null);
    setOptionSearch({});
    form.resetFields();
    form.setFieldsValue(values);
    setOpen(true);
  };
  const openCreate = () => {
    void Promise.resolve(createDefaultsFromFilters?.(filterValues) || {}).then(
      (overrides) => openCreateWith(overrides),
    );
  };
  const openEdit = async (record: ResourceRecord) => {
    const loadGen = (editLoadGenRef.current += 1);
    const recordId = identityOf(record);
    setEditing(record);
    setOptionSearch({});
    form.resetFields();
    form.setFieldsValue(formValuesOf(record));
    setOpen(true);
    if (!loadDetailOnEdit && !enrichRecordOnEdit) return;
    try {
      let detail: ResourceRecord = record;
      if (enrichRecordOnEdit) {
        detail = await enrichRecordOnEdit(detail);
      }
      if (loadDetailOnEdit) {
        detail = await getResourceApi<ResourceRecord>(
          `${endpoint}/${recordId}`,
        );
      }
      if (loadGen !== editLoadGenRef.current) return;
      setEditing(detail);
      form.setFieldsValue(formValuesOf(detail));
    } catch {
      if (loadGen !== editLoadGenRef.current) return;
      void message.error(t("crud.detailLoadFailed"));
    }
  };
  const reloadEditingDetail = useCallback(async () => {
    if (!editing) return;
    const recordId = identityOf(editing);
    try {
      const detail = await getResourceApi<ResourceRecord>(
        `${endpoint}/${recordId}`,
      );
      setEditing(detail);
    } catch {
      void message.error(t("crud.detailLoadFailed"));
    }
  }, [editing, endpoint, identityOf, t]);
  const save = async () => {
    let values: Record<string, unknown>;
    try {
      values = await form.validateFields();
    } catch {
      return;
    }
    listOperableSwitchFields.forEach((field) => {
      if (values[field.key] !== undefined) return;
      if (editing) values[field.key] = editing[field.key];
      else {
        const fallback = createValues[field.key];
        values[field.key] =
          fallback ??
          defaults[field.key] ??
          (field.numeric ? 1 : true);
      }
    });
    fields.forEach((field) => {
      if (field.type === "switch" && field.numeric)
        values[field.key] = values[field.key] ? 1 : 0;
      if (field.type === "datetime") {
        const raw = asDayjs(values[field.key]);
        values[field.key] = raw ? raw.second(0).millisecond(0).toISOString() : null;
      }
      if (field.type === "rich-text") {
        values[field.key] = sanitizeRichText(values[field.key]);
      }
    });
    const payload = mapSubmitValues ? mapSubmitValues(values, editing) : values;
    setSaving(true);
    try {
      let savedValues: Record<string, unknown> | null = null;
      if (editing) {
        const id = identityOf(editing);
        await updateResourceApi(endpoint, id, payload);
        savedValues = payload;
        setEditing((current) =>
          current && identityOf(current) === id
            ? { ...current, ...payload }
            : current,
        );
        setItems((previous) => mapRecordInPlace(previous, id, payload, rowKey));
      } else await createResourceApi(endpoint, payload);
      void message.success(t("common.saveSuccess"));
      setOpen(false);
      await load();
      onChanged?.();
      if (editing && savedValues)
        setItems((previous) =>
          mapRecordInPlace(previous, identityOf(editing), savedValues, rowKey),
        );
    } finally {
      setSaving(false);
    }
  };
  // A destructive confirmation has to name its object. Pages that know their
  // rows supply rowLabel; the rest fall back to the first identifying column.
  const labelOf = useCallback(
    (record: ResourceRecord) => {
      if (rowLabel) {
        const labeled = rowLabel(record).trim();
        if (labeled) return labeled;
      }
      for (const key of ["name", "title", "username", "code", "key"]) {
        const value = record[key];
        if (value != null && String(value).trim() !== "") return String(value);
      }
      return `#${identityOf(record)}`;
    },
    [identityOf, rowLabel],
  );
  const isFieldLocked = (field: FieldConfig) =>    typeof field.disabledOnEdit === "function"
      ? field.disabledOnEdit(editing)
      : !!editing && !!field.disabledOnEdit;
  const remove = useCallback(
    async (record: ResourceRecord) => {
      try {
        if (onDelete) await onDelete(record);
        else await deleteResourceApi(endpoint, identityOf(record));
      } catch {
        // The request layer already reported the failure; keep the row.
        return;
      }
      void message.success(deleteSuccessMessage ?? t("common.deleteSuccess"));
      await load();
      onChanged?.();
    },
    [deleteSuccessMessage, endpoint, identityOf, load, onDelete, onChanged, t],
  );
  const listOperableSwitchFields = useMemo(
    () => fields.filter(isListOperableSwitchField),
    [fields],
  );
  const listOperableSwitchByKey = useMemo(
    () => new Map(listOperableSwitchFields.map((field) => [field.key, field])),
    [listOperableSwitchFields],
  );
  const listSwitchKey = useCallback(
    (field: FieldConfig, id: string | number) => `${field.key}:${id}`,
    [],
  );
  const applyListSwitch = useCallback(
    async (record: ResourceRecord, field: FieldConfig, checked: boolean) => {
      const id = identityOf(record);
      const updatingKey = listSwitchKey(field, id);
      const nextValue = field.numeric ? (checked ? 1 : 0) : checked;
      setSwitchUpdatingKey(updatingKey);
      let changed = false;
      try {
        if (field.key === "enabled") {
          await updateResourceEnabledApi(endpoint, id, checked);
          void message.success(
            t(checked ? "crud.enabledStatus" : "crud.disabledStatus"),
          );
          setItems((previous) =>
            mapEnabledInPlace(
              previous,
              id,
              checked,
              cascadeEnabled,
              rowKey,
            ),
          );
          changed = true;
          return;
        }
        if (field.key === "visible") {
          await updateResourceVisibleApi(endpoint, id, checked);
          void message.success(t("common.saveSuccess"));
          setItems((previous) =>
            mapRecordInPlace(previous, id, { visible: checked }, rowKey),
          );
          changed = true;
          return;
        }
        await updateResourceApi(endpoint, id, { [field.key]: nextValue });
        void message.success(t("common.saveSuccess"));
        setItems((previous) =>
          mapRecordInPlace(previous, id, { [field.key]: nextValue }, rowKey),
        );
        changed = true;
      } catch {
        void message.error(t("crud.statusUpdateFailed"));
      } finally {
        setSwitchUpdatingKey(null);
        if (changed) onChanged?.();
      }
    },
    [cascadeEnabled, endpoint, identityOf, listSwitchKey, onChanged, rowKey, t],
  );
  const changeListSwitch = useCallback(
    async (record: ResourceRecord, field: FieldConfig, checked: boolean) => {
      if (field.key === "enabled" && statusSwitchConfirm) {
        const content = await statusSwitchConfirm(record, checked);
        if (content) {
          Modal.confirm({
            title: t("crud.statusConfirmTitle"),
            content,
            okText: t("common.confirm"),
            cancelText: t("common.cancel"),
            onOk: () => applyListSwitch(record, field, checked),
          });
          return;
        }
      }
      await applyListSwitch(record, field, checked);
    },
    [applyListSwitch, statusSwitchConfirm, t],
  );
  const tableColumns = useMemo<TableColumnsType<ResourceRecord>>(
    () =>
      normalizeListColumns<ResourceRecord>([
        ...columns.map((column) => {
          // Wrap wins over the ellipsis path, including columns with their own
          // render output: the point is that nothing in the cell stays hidden.
          if (column.wrap) {
            const { wrap: _wrap, render, ...rest } = column;
            return {
              ...rest,
              // Turning antd's ellipsis off drops the nowrap class, so the cell
              // grows to a second line instead of cutting the text with “…”.
              ellipsis: false,
              render: (value: unknown, record: ResourceRecord) => (
                <span className="table-panel-wrap-cell">
                  {render ? render(value, record) : displayText(value)}
                </span>
              ),
            };
          }
          if (column.render) return { ...column };
          if (column.labelMap) {
            const { labelMap, ...rest } = column;
            return {
              ...rest,
              render: (value: unknown) => (
                <span>
                  {labelMap[String(value)] ??
                    (value == null || value === "" ? EMPTY_CELL : String(value))}
                </span>
              ),
            };
          }
          const _listSwitchColumn = (() => {
            const dataIndex = String(column.dataIndex ?? "");
            const listSwitchField = listOperableSwitchByKey.get(dataIndex);
            if (!listSwitchField || column.render) return null;
            const isEnabledField = listSwitchField.key === "enabled";
            return {
              ...column,
              align: "center" as const,
              // English "Enabled"/"Disabled" labels are wider than the
              // Chinese ones; keep every list switch column wide enough for
              // the track plus cell padding.
              width:
                typeof column.width === "number"
                  ? Math.max(column.width, 120)
                  : 120,
              ellipsis: false,
              render: (value: unknown, record: ResourceRecord) => {
                if (isEnabledField && (value == null || value === "")) {
                  return EMPTY_CELL;
                }
                const isChecked = isEnabled(value);
                const recordId = identityOf(record);
                const updatingKey = listSwitchKey(listSwitchField, recordId);
                const switchDisabled =
                  (switchUpdatingKey !== null &&
                    switchUpdatingKey !== updatingKey) ||
                  (isEnabledField &&
                    (!!record[protectedField] ||
                      !!statusSwitchDisabled?.(record)));
                const switchHint = isChecked
                  ? listSwitchField.switchDescriptionOn
                  : listSwitchField.switchDescriptionOff;
                return (
                  <Tooltip title={switchHint || undefined}>
                    <Switch
                      checked={isChecked}
                      checkedChildren={t("common.enabled")}
                      disabled={switchDisabled}
                      loading={switchUpdatingKey === updatingKey}
                      unCheckedChildren={t("common.disabled")}
                      onChange={(checked) =>
                        void changeListSwitch(record, listSwitchField, checked)
                      }
                    />
                  </Tooltip>
                );
              },
            };
          })();
          if (_listSwitchColumn) return _listSwitchColumn;
          if (column.dataIndex === "enabled" && !listOperableSwitchByKey.has("enabled")) {
            return {
              ...column,
              ellipsis: false,
              render: (value: unknown) => {
                if (value == null || value === "") return EMPTY_CELL;
                const checked = isEnabled(value);
                return (
                  <Tag color={checked ? "success" : "default"}>
                    {checked ? t("common.enabled") : t("common.disabled")}
                  </Tag>
                );
              },
            };
          }
          // Official Column ellipsis for layout; tip only when truncated
          // (same pattern as 部门管理 → 部门名称).
          if (column.iconDataIndex) {
            const { iconDataIndex, displayLabel, ...rest } = column;
            return {
              ...rest,
              ellipsis: { showTitle: false },
              render: (_: unknown, record: ResourceRecord) => {
                const name = displayLabel
                  ? displayLabel(record)
                  : displayText(record[rest.dataIndex]);
                const icon = String(record[iconDataIndex] || "");
                // Flex BFC (no width:100%) stays on one line with floated expand
                // icons and shrinks so .table-panel-ellipsis-tip can show “…”.
                return (
                  <span className="menu-name-cell">
                    {icon ? iconNode(icon) : null}
                    <TableEllipsisTip title={name}>{name}</TableEllipsisTip>
                  </span>
                );
              },
            };
          }
          const { displayLabel, ...rest } = column;
          return {
            ...rest,
            ellipsis: { showTitle: false },
            render: (value: unknown, record: ResourceRecord) => {
              const text = displayLabel ? displayLabel(record) : displayText(value);
              return <TableEllipsisTip title={text}>{text}</TableEllipsisTip>;
            },
          };
        }),
        {
          title: t("common.actions"),
          key: "actions",
          width: actionColumnWidth([
            ...rowActions.map((action) => ({ inMore: action.inMore })),
            ...(hasAccessByCodes([updateCode]) ? [{}] : []),
            ...(!hideDelete && hasAccessByCodes([deleteCode]) ? [{}] : []),
          ], actionsShowAll),
          render: (_, record) => {
            const deleteGuard = !!deleteDisabled?.(record);
            const actions: TableAction[] = [
              ...rowActions
                .filter((action) => !action.hidden?.(record))
                .map((action) => ({
                  ...action,
                  disabled: action.disabled?.(record),
                  onClick: () => {
                    if (action.createValues) {
                      openCreateWith(action.createValues(record));
                      return;
                    }
                    void Promise.resolve(action.onClick?.(record)).then(() => {
                      if (action.reload === false) return;
                      onChanged?.();
                      return load();
                    });
                  },
                })),
              ...(hasAccessByCodes([updateCode])
                ? [
                    {
                      icon: <Pencil size={16} />,
                      label: t("crud.modify"),
                      disabled: !!record[protectedField] || !!updateDisabled?.(record),
                      onClick: () => void openEdit(record),
                    },
                  ]
                : []),
              ...(!hideDelete && hasAccessByCodes([deleteCode])
                ? [
                    {
                      danger: true,
                      confirmName: labelOf(record),
                      confirmTitle: deleteConfirmation?.title(labelOf(record)),
                      confirmDescription: deleteConfirmation?.description,
                      confirmOkText: deleteConfirmation?.okText,
                      icon: deleteIcon ?? <Trash2 size={16} />,
                      label: deleteLabel ?? t("common.delete"),
                      disabled: !!record[protectedField] || deleteGuard,
                      disabledReason: deleteGuard
                        ? deleteDisabledReason?.(record)
                        : undefined,
                      onClick: () => remove(record),
                    },
                  ]
                : []),
            ];
            return <TableActionGroup actions={actions} showAll={actionsShowAll} />;
          },
        },
      ]),
    [
      changeListSwitch,
      columns,
      identityOf,
      onChanged,
      listOperableSwitchByKey,
      listSwitchKey,
      deleteCode,
      deleteDisabled,
      deleteDisabledReason,
      hideDelete,
      labelOf,
      load,
      protectedField,
      remove,
      rowActions,
      statusSwitchDisabled,
      statusSwitchConfirm,
      switchUpdatingKey,
      t,
      updateCode,
      updateDisabled,
      hideStatusFilter,
      actionsShowAll,
    ],
  );
  const applyStagedSearch = useCallback(() => {
    setKeyword(searchKeyword);
    setEnabledFilter(searchEnabledFilter);
    setFilterValues((previous) => {
      const next = { ...previous };
      extraSearchFilters.forEach((filter) => {
        const value = searchFilterValues[filter.key];
        if (filter.type === "dateRange") {
          const [fromKey, toKey] = filter.rangeKeys || [
            `${filter.key}From`,
            `${filter.key}To`,
          ];
          const range = value as [Dayjs | null, Dayjs | null] | null;
          if (range && range[0] && range[1]) {
            next[fromKey] = range[0].startOf("day").toISOString();
            next[toKey] = range[1].endOf("day").toISOString();
          } else {
            delete next[fromKey];
            delete next[toKey];
          }
          delete next[filter.key];
          return;
        }
        if (value === undefined || value === null || value === "")
          delete next[filter.key];
        else next[filter.key] = value;
      });
      return next;
    });
    setPage(1);
  }, [extraSearchFilters, searchFilterValues, searchKeyword, searchEnabledFilter]);
  const statusFilterNode = (
    <Select
      allowClear
      options={ENABLED_OPTIONS()}
      placeholder={allFieldPlaceholder(t("common.status"))}
      style={{ width: 120 }}
      value={isStagedSearch ? searchEnabledFilter : enabledFilter}
      onChange={(value) => {
        if (isStagedSearch) setSearchEnabledFilter(value);
        else setEnabledFilter(value);
      }}
    />
  );
  const extraFilterNodes = extraSearchFilters.map((filter) => {
    if (filter.type === "text") {
      const setter = isStagedSearch ? setSearchFilterValues : setFilterValues;
      return (
        <Input
          allowClear
          key={filter.key}
          placeholder={filter.placeholder || filter.label}
          style={{ width: filter.width || 180 }}
          value={
            (isStagedSearch ? searchFilterValues : filterValues)[
              filter.key
            ] as string | undefined
          }
          onChange={(event) =>
            setter((previous) => ({
              ...previous,
              [filter.key]: event.target.value,
            }))
          }
        />
      );
    }
    if (filter.type === "dateRange") {
      const [fromKey, toKey] = filter.rangeKeys || [
        `${filter.key}From`,
        `${filter.key}To`,
      ];
      const setter = isStagedSearch ? setSearchFilterValues : setFilterValues;
      // Staged search keeps Dayjs on filter.key for the picker. Auto/submit
      // immediate mode only stores ISO from/to keys for the API — derive the
      // controlled picker value from those so reset (clearing filters) actually
      // empties the control instead of leaving an uncontrolled leftover display.
      const rangeValue = resolveSearchDateRangeValue({
        isStagedSearch,
        filterKey: filter.key,
        fromKey,
        toKey,
        filterValues,
        searchFilterValues,
      });
      return (
        <DatePicker.RangePicker
          allowClear
          inputReadOnly={filter.inputReadOnly !== false}
          key={`${filter.key}-${searchFilterEpoch}`}
          placeholder={
            filter.placeholder
              ? [filter.placeholder, filter.placeholder]
              : [filter.label, filter.label]
          }
          separator={t("common.rangeSeparator")}
          style={{ width: filter.width || 260 }}
          value={rangeValue}
          onChange={(dates) => {
            setter((previous) => {
              const next = { ...previous, [filter.key]: dates };
              if (!isStagedSearch) {
                delete next[filter.key];
                const from = dates?.[0] as Dayjs | null | undefined;
                const to = dates?.[1] as Dayjs | null | undefined;
                if (from && to) {
                  next[fromKey] = from.startOf("day").toISOString();
                  next[toKey] = to.endOf("day").toISOString();
                } else {
                  delete next[fromKey];
                  delete next[toKey];
                }
              }
              return next;
            });
          }}
        />
      );
    }
    return (
      <Select
        allowClear
        key={filter.key}
        options={filter.options}
        placeholder={allFieldPlaceholder(filter.label)}
        style={{ width: filter.width || 140 }}
        value={
          (isStagedSearch ? searchFilterValues : filterValues)[filter.key]
        }
        onChange={(value) => {
          const setter =
            isStagedSearch ? setSearchFilterValues : setFilterValues;
          setter((previous) => ({ ...previous, [filter.key]: value }));
        }}
      />
    );
  });
  const search =
    searchMode === "none" ? undefined : (
      <Space wrap>
        {hideKeyword ? null : (
          <Input
            allowClear
            placeholder={resolvedSearchPlaceholder}
            value={isStagedSearch ? searchKeyword : keyword}
            onChange={(event) => {
              if (isStagedSearch) setSearchKeyword(event.target.value);
              else setKeyword(event.target.value);
            }}
            onPressEnter={() => {
              if (isStagedSearch) applyStagedSearch();
              else void load();
            }}
          />
        )}
        {statusFilterAfterExtra ? extraFilterNodes : hideStatusFilter ? null : statusFilterNode}
        {statusFilterAfterExtra ? (hideStatusFilter ? null : statusFilterNode) : extraFilterNodes}
        {searchMode === "local" ? null : (
          <Tooltip title={t("crud.query")}>
            <Button
              aria-label={t("crud.query")}
              type="primary"
              icon={<Search size={16} />}
              onClick={() => {
                if (isStagedSearch) applyStagedSearch();
                else void load();
              }}
            />
          </Tooltip>
        )}
        {searchMode === "local" ? null : (
          <Tooltip title={t("common.reset")}>
            <Button
              aria-label={t("common.reset")}
              icon={<RotateCcw size={16} />}
              onClick={() => {
                setKeyword("");
                setSearchKeyword("");
                setEnabledFilter(undefined);
                setSearchEnabledFilter(undefined);
                setFilterValues({});
                setSearchFilterValues({});
                setSearchFilterEpoch((epoch) => epoch + 1);
                setPage(1);
              }}
            />
          </Tooltip>
        )}
      </Space>
    );
  const listToolbar = {
    search,
    actions:
      !hideCreate && hasAccessByCodes([createCode]) ? (
        <Space size={8} wrap>
          <Tooltip title={createButtonLabel ?? t("common.add")}>
            <Button
              aria-label={
                typeof createButtonLabel === "string"
                  ? createButtonLabel
                  : t("common.add")
              }
              type="primary"
              icon={<Plus size={16} />}
              onClick={openCreate}
            />
          </Tooltip>
          {toolbarExtra ?? null}
        </Space>
      ) : (
        toolbarExtra
      ),
  };
  const listPagination = paged
    ? {
        current: page,
        pageSize,
        total,
        showSizeChanger: true,
        onChange: (nextPage: number, nextSize: number) => {
          setPage(nextPage);
          setPageSize(nextSize);
        },
      }
    : false;
  // Tree data uses nested `children`; Ant Design Table handles expand/collapse natively (no custom expandIcon).
  const tableCard = (
    <Card
      className={`table-card resource-grid-card fit-list${tree ? " department-resource-table" : ""}${listClassName ? ` ${listClassName}` : ""}`}
    >
    <ListPagePanel
      title={t("common.listTitle", { title })}
      headerTabs={headerTabs}
      toolbar={listToolbar}
    >
      <TablePanel<ResourceRecord>
        className="list-page-table"
        bordered
        // `fit-list` tables scroll inside their own fixed-height body, so the
        // page never scrolls the header. `sticky` would add a position:sticky
        // header copy that floats to the viewport top with its own horizontal
        // scrollbar — the "bar above the table" users see. Not needed here.
        scroll={{ x: "max-content" }}
        columns={tableColumns}
        dataSource={items}
        loading={loading}
        rowKey={rowKey}
        // A disabled row is de-emphasised, never hidden: the list is the only
        // place a historical row can be inspected and re-enabled.
        rowClassName={(record) => listRowClassName(record) ?? ''}
        pagination={listPagination}
      />
    </ListPagePanel>
    </Card>
  );
  const startSidePanelResize = (event: ReactPointerEvent<HTMLDivElement>) => {
    if (sidePanelCollapsed || event.button !== 0 || window.matchMedia("(max-width: 900px)").matches)
      return;
    event.preventDefault();
    sidePanelDragRef.current = {
      pointerId: event.pointerId,
      startX: event.clientX,
      startWidth: sidePanelWidth,
      bodyCursor: document.body.style.cursor,
      bodyUserSelect: document.body.style.userSelect,
    };
    event.currentTarget.setPointerCapture?.(event.pointerId);
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";
  };
  const resizeSidePanel = (event: ReactPointerEvent<HTMLDivElement>) => {
    const drag = sidePanelDragRef.current;
    if (!drag || drag.pointerId !== event.pointerId) return;
    const availableWidth = sidePanelLayoutRef.current?.clientWidth || 1000;
    const maxWidth = Math.max(
      MIN_SIDE_PANEL_WIDTH,
      Math.min(MAX_SIDE_PANEL_WIDTH, availableWidth - 360),
    );
    setSidePanelWidth(
      Math.min(
        maxWidth,
        Math.max(MIN_SIDE_PANEL_WIDTH, drag.startWidth + event.clientX - drag.startX),
      ),
    );
  };
  const stopSidePanelResize = (event: ReactPointerEvent<HTMLDivElement>) => {
    const drag = sidePanelDragRef.current;
    if (!drag) return;
    sidePanelDragRef.current = null;
    if (event.currentTarget.hasPointerCapture?.(drag.pointerId))
      event.currentTarget.releasePointerCapture(drag.pointerId);
    document.body.style.cursor = drag.bodyCursor;
    document.body.style.userSelect = drag.bodyUserSelect;
  };
  return (
    <Page description={description} title={t("crud.pageTitle", { title })}>
      {sidePanel ? (
        <div
          className={`user-list-layout${sidePanelCollapsed ? " is-side-panel-collapsed" : ""}`}
          ref={sidePanelLayoutRef}
          style={{
            "--side-panel-width": `${sidePanelWidth}px`,
          } as CSSProperties}
        >
          <Card
            aria-hidden={sidePanelCollapsed || undefined}
            className="department-tree-card side-panel-card"
            inert={sidePanelCollapsed}
          >
            {sidePanel({
              filters: filterValues,
              items: sourceItems,
              searchedItems,
              setFilter,
            })}
          </Card>
          <div
            className={`department-side-panel-resizer${sidePanelCollapsed ? " is-side-panel-collapsed" : ""}`}
            onLostPointerCapture={stopSidePanelResize}
            onPointerCancel={stopSidePanelResize}
            onPointerDown={startSidePanelResize}
            onPointerMove={resizeSidePanel}
            onPointerUp={stopSidePanelResize}
          >
            {!sidePanelCollapsed && (
              <div
                aria-label={t("system.users.resizeDepartmentTree")}
                aria-orientation="vertical"
                className="department-side-panel-resize-track"
                role="separator"
              />
            )}
            <Tooltip
              title={t(
                sidePanelCollapsed
                  ? "system.users.expandDepartmentTree"
                  : "system.users.collapseDepartmentTree",
              )}
            >
              <button
                aria-label={t(
                  sidePanelCollapsed
                    ? "system.users.expandDepartmentTree"
                    : "system.users.collapseDepartmentTree",
                )}
                className="side-panel-collapse-toggle"
                type="button"
                onPointerDown={(event) => event.stopPropagation()}
                onClick={() => setSidePanelCollapsed((prev) => !prev)}
              >
                {sidePanelCollapsed ? (
                  <PanelLeftOpen aria-hidden size={15} />
                ) : (
                  <PanelLeftClose aria-hidden size={15} />
                )}
              </button>
            </Tooltip>
          </div>
          <div className="user-list-main">
            {tableCard}
          </div>
        </div>
      ) : (
        tableCard
      )}
      <FormDrawer
        afterClose={() => form.resetFields()}
        confirmLoading={saving}
        destroyOnHidden={false}
        form={form}
        initialValues={formInitialValues}
        onClose={() => setOpen(false)}
        onOk={save}
        open={open}
        title={
          editing
            ? (editTitle ?? t("crud.editTitle", { title }))
            : (createTitle ?? t("crud.createTitle", { title }))
        }
      >
        <Form
          key={
            editing
              ? `edit-${identityOf(editing)}`
              : `create-${JSON.stringify(createOverrides)}`
          }
          form={form}
          layout="vertical"
          preserve={false}
          scrollToFirstError={SCROLL_TO_FIRST_ERROR}
          initialValues={formInitialValues}
        >
          {fields
            .filter(
              (field) =>
                !isListOperableSwitchField(field) &&
                !(field.hiddenOnCreate && !editing) &&
                !(field.hiddenOnEdit && editing),
            )
            .map((field) => {
              // A field may use a different control while creating: a key
              // picked from a list on create is locked to its value on edit.
              // `typeWhen` wins over both when the control depends on a sibling
              // value (e.g. the notice audience switches between select/tree).
              const type =
                field.typeWhen?.((name) => form.getFieldValue(name)) ??
                (editing ? field.type : (field.typeOnCreate ?? field.type));
              const fieldHelp = resolveFieldHelpText(field, editing != null);
              const placeholder = resolveControlPlaceholder(
                field,
                fieldPlaceholders[field.key],
              );
              const control =
                type === "number" ? (
                  <NumberStepper
                    disabled={isFieldLocked(field)}
                    label={field.label}
                    suffix={field.unit}
                  />
                ) : type === "icon" ? (
                  <IconPicker disabled={isFieldLocked(field)} />
                ) : type === "image" ? (
                  <StorageImageUpload />
                ) : type === "switch" ? (
                  isSwitchSettingField(field, type) ? (
                    <SwitchSettingRow
                      descriptionOff={
                        field.switchDescriptionOff ??
                        field.switchDescriptionOn ??
                        ""
                      }
                      descriptionOn={
                        field.switchDescriptionOn ??
                        field.switchDescriptionOff ??
                        ""
                      }
                      disabled={isFieldLocked(field)}
                      title={field.label}
                      tooltip={field.tooltip}
                    />
                  ) : (
                    <Switch
                      checkedChildren={t("common.enabled")}
                      disabled={isFieldLocked(field)}
                      unCheckedChildren={t("common.disabled")}
                    />
                  )
                ) : type == "segmented" ? (
                  <Segmented
                    disabled={isFieldLocked(field)}
                    options={
                      field.options?.map((item) => ({
                        label: item.label,
                        value: item.value,
                      })) || []
                    }
                  />
                ) : type === "tree-select" ? (
                  (() => {
                    const treeCheckable =
                      field.treeCheckable ?? field.mode === "multiple";
                    return (
                  <TreeSelect
                    allowClear={field.allowClear !== false}
                    className="full-width"
                    classNames={{
                      popup: { root: "department-tree-select-dropdown" },
                    }}
                    disabled={isFieldLocked(field)}
                    maxTagCount={field.maxTagCount}
                    maxTagPlaceholder={field.maxTagPlaceholder}
                    multiple={field.mode === "multiple"}
                    treeCheckable={treeCheckable}
                    treeCheckStrictly={
                      treeCheckable && field.treeCheckStrictly
                        ? true
                        : undefined
                    }
                    showCheckedStrategy={
                      treeCheckable && field.mode === "multiple"
                        ? (field.treeCheckedStrategy ?? TreeSelect.SHOW_CHILD)
                        : undefined
                    }
                    showSearch={field.showSearch !== false}
                    treeData={buildSelectTree(
                      (options[field.key] || []).filter(
                        (item) =>
                          field.key !== parentKey || item.value !== editing?.id,
                      ),
                      0,
                      (node) =>
                        field.treeTitleRender ? (
                          field.treeTitleRender(node)
                        ) : (
                          <span className="department-tree-title">
                            <span>{node.label}</span>
                          </span>
                        ),
                    )}
                    treeDefaultExpandAll={field.treeDefaultExpandAll !== false}
                    treeNodeFilterProp="label"
                    treeNodeLabelProp="label"
                    // Multiple tree pickers preserve disabled refs; antd hides
                    // the × on those tags, so force it to keep them removable.
                    tagRender={
                      treeCheckable || field.mode === "multiple"
                        ? selectableTagRender
                        : undefined
                    }
                    placeholder={placeholder}
                  />
                    );
                  })()
                ) : type === "select" ? (
                  (() => {
                    const fieldOptions = (options[field.key] || []).filter(
                      (item) =>
                        field.key !== parentKey || item.value !== editing?.id,
                    );
                    if (
                      field.required &&
                      !field.selectAsDropdown &&
                      !field.remoteSearch &&
                      !field.mode &&
                      fieldOptions.length > 0
                    )
                      return (
                        <Segmented
                          disabled={isFieldLocked(field)}
                          options={fieldOptions.map((item) => ({
                            label: item.label,
                            value: item.value,
                          }))}
                        />
                      );
                    return (
                      <Select
                        allowClear={field.allowClear !== false}
                        disabled={isFieldLocked(field)}
                        filterOption={field.remoteSearch ? false : undefined}
                        maxTagCount={field.maxTagCount}
                        maxTagPlaceholder={field.maxTagPlaceholder}
                        mode={field.mode}
                        onSearch={
                          field.remoteSearch
                            ? (value) =>
                                setOptionSearch((previous) => ({
                                  ...previous,
                                  [field.key]: value,
                                }))
                            : undefined
                        }
                        options={fieldOptions}
                        optionFilterProp="label"
                        placeholder={placeholder}
                        showSearch={field.showSearch !== false}
                      />
                    );
                  })()
                ) : type === "rich-text" ? (
                  <RichTextEditor
                    key={
                      editing
                        ? `edit-${identityOf(editing)}`
                        : "create"
                    }
                    disabled={isFieldLocked(field)}
                    label={field.label}
                    placeholder={placeholder}
                  />
                ) : type === "textarea" ? (
                  <Input.TextArea
                    rows={4}
                    disabled={isFieldLocked(field)}
                    placeholder={placeholder}
                  />
                ) : type === "datetime" ? (
                  (() => {
                    const minMinutes = field.minFromNowMinutes;
                    const minAt =
                      minMinutes != null
                        ? minDateTimeFromNow(minMinutes)
                        : null;
                    return (
                      <DatePicker
                        allowClear={field.allowClear !== false}
                        className="full-width"
                        defaultPickerValue={minAt ?? undefined}
                        disabled={isFieldLocked(field)}
                        disabledDate={
                          minMinutes != null
                            ? (current) =>
                                disabledDateBefore(
                                  minDateTimeFromNow(minMinutes),
                                )(current)
                            : undefined
                        }
                        disabledTime={
                          minMinutes != null
                            ? (current) =>
                                disabledTimeBefore(
                                  minDateTimeFromNow(minMinutes),
                                )(current)
                            : undefined
                        }
                        format={getDateTimeFormat().replace(/:?ss/g, "")}
                        placeholder={placeholder}
                        showToday={field.showToday !== false}
                        showTime={{
                          format: "HH:mm",
                          defaultValue: minAt
                            ? minAt
                            : dayjs()
                                .hour(0)
                                .minute(0)
                                .second(0)
                                .millisecond(0),
                          hideDisabledOptions: minMinutes != null,
                        }}
                      />
                    );
                  })()
                ) : type === "password" ? (
                  <Input.Password
                    disabled={isFieldLocked(field)}
                    placeholder={placeholder}
                  />
                ) : (
                  <Input
                    disabled={isFieldLocked(field)}
                    placeholder={placeholder}
                    suffix={field.suffix?.({
                      editing,
                      getFieldValue: (name) => form.getFieldValue(name),
                      setFieldValue: (name, next) =>
                        form.setFieldValue(name, next),
                    })}
                  />
                );

              // A field that drives a sibling (picking an entity fills in its
              // source text) needs its onChange wrapped. antd's Form.Item keeps
              // the handler it finds on the child and calls it *after* updating
              // the store, so the helpers already see the new value.
              const linkedControl =
                field.onChange && isValidElement(control)
                  ? cloneElement(
                      control as ReactElement<{
                        onChange?: (...args: unknown[]) => void;
                      }>,
                      {
                        onChange: (value: unknown, ...rest: unknown[]) => {
                          (
                            control as ReactElement<{
                              onChange?: (...args: unknown[]) => void;
                            }>
                          ).props.onChange?.(value, ...rest);
                          field.onChange?.(value, {
                            getFieldValue: (name) => form.getFieldValue(name),
                            setFieldValue: (name, next) =>
                              form.setFieldValue(name, next),
                          });
                        },
                      },
                    )
                  : control;

              const fieldRules = [
                ...(field.required
                  ? [
                      {
                        required: true,
                        message: t("crud.requiredField", {
                          label: field.label,
                        }),
                        ...(type === "input" || !type
                          ? { whitespace: true }
                          : type === "rich-text"
                            ? {
                                validator: (_rule, value: unknown) =>
                                  hasRichTextContent(value)
                                    ? Promise.resolve()
                                    : Promise.reject(
                                        new Error(
                                          t("crud.requiredField", {
                                            label: field.label,
                                          }),
                                        ),
                                      ),
                              }
                            : {}),
                      } as FormRule,
                    ]
                  : []),
                ...(typeof field.rules === "function"
                  ? field.rules({
                      editing,
                      getFieldValue: (name) => form.getFieldValue(name),
                    })
                  : field.rules || []),
                ...(type === "datetime" && field.minFromNowMinutes != null
                  ? [
                      {
                        validator: (_rule, value: Dayjs | null) => {
                          if (
                            isBeforeMinFromNow(
                              value,
                              field.minFromNowMinutes!,
                            )
                          ) {
                            return Promise.reject(
                              new Error(
                                field.minFromNowMinutes === 0
                                  ? t("validation.afterNow")
                                  : t("validation.minFromNowMinutes", {
                                      minutes: field.minFromNowMinutes,
                                    }),
                              ),
                            );
                          }
                          return Promise.resolve();
                        },
                      } as FormRule,
                    ]
                  : []),
              ];
              const conditionalRequired = field.requiredWhen?.({
                editing,
                getFieldValue: (name) => form.getFieldValue(name),
              });
              const itemRequired = Boolean(field.required || conditionalRequired)
                ? true
                : undefined;
              const switchSettingRow = isSwitchSettingField(field, type);
              const sharedItemProps = {
                className: switchSettingRow
                  ? "form-switch-setting-item"
                  : undefined,
                dependencies: field.dependencies,
                extra: switchSettingRow ? undefined : fieldHelp,
                label: switchSettingRow ? undefined : field.label,
                name: field.key,
                required: itemRequired,
                rules: fieldRules,
                validateTrigger:
                  type === "rich-text" ? ["onBlur", "onSubmit"] : undefined,
                valuePropName: type === "switch" ? "checked" : "value",
                ...(field.treeCheckStrictly
                  ? {
                      getValueFromEvent: normalizeTreeSelectIds,
                      ...(type === "tree-select"
                        ? {
                            getValueProps: (value: unknown) => ({
                              value: toStrictTreeValue(value),
                            }),
                          }
                        : {}),
                    }
                  : {}),
              };
              // No `as const` here: it froze validateTrigger into a readonly
              // tuple, which antd's mutable `string[]` prop type rejects.
              const placeholderInField =
                type === undefined ||
                type === "input" ||
                type === "password" ||
                type === "textarea" ||
                type === "rich-text" ||
                type === "datetime" ||
                type === "select" ||
                type === "tree-select" ||
                type === "number";

              const formItem = placeholderInField ? (
                <ValidatedFormItem
                  {...sharedItemProps}
                  defaultPlaceholder={placeholder}
                  isEmptyValue={(value) =>
                    formFieldValueEmpty(value, {
                      richText: type === "rich-text",
                    })
                  }
                >
                  {linkedControl}
                </ValidatedFormItem>
              ) : (
                // antd 6 removed `validateFirst` from Form/Form.Item: it used to
                // stop at the first failing rule. The prop now only reaches the
                // DOM (React logs an unknown-prop warning), so it is dropped and
                // every failing rule reports at once.
                <Form.Item {...sharedItemProps}>
                  {linkedControl}
                </Form.Item>
              );

              if (!field.visibleWhen) {
                return <Fragment key={field.key}>{formItem}</Fragment>;
              }

              return (
                <Form.Item
                  key={field.key}
                  noStyle
                  shouldUpdate={(previous, current) => {
                    const keys = field.dependencies?.length
                      ? field.dependencies
                      : Object.keys({ ...previous, ...current });
                    return keys.some(
                      (key) => previous?.[key] !== current?.[key],
                    );
                  }}
                >
                  {() =>
                    field.visibleWhen?.((name) => form.getFieldValue(name))
                      ? formItem
                      : null
                  }
                </Form.Item>
              );
            })}
        </Form>
        {drawerExtra
          ? drawerExtra({
              editing,
              reloadDetail: reloadEditingDetail,
              reloadList: load,
            })
          : null}
      </FormDrawer>
    </Page>
  );
}
