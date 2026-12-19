import { type ComponentProps, useMemo } from "react";
import {
  ResourceCrudPage,
  type ColumnConfig,
  type FieldConfig,
  type RowAction,
  type SearchFilterConfig,
} from "@/components/ResourceCrudPage";
import i18n from "@/i18n";
import { formatDateTime } from "@/utils/format-time";
import type { ResourceRecord } from "@/api/system";

export const enabledField = (): FieldConfig => ({
  key: "enabled",
  label: i18n.t("common.status"),
  type: "switch",
});
export const sortField = (): FieldConfig => ({
  key: "sort",
  label: i18n.t("common.sort"),
  numeric: true,
  type: "number",
});
/** Created-at columns use the configured `system.dateTimeFormat`. */
export const createdAtColumn = (): ColumnConfig => ({
  title: i18n.t("common.createdAt"),
  dataIndex: "createdAt",
  width: 180,
  render: (value) =>
    value == null || value === ""
      ? "—"
      : formatDateTime(value as string | number | Date),
});
export interface ResourceOptions {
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
  /** Explicit permission codes; override the derived `${code}:create/update/delete`. */
  createCode?: string;
  updateCode?: string;
  deleteCode?: string;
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

export interface ResourceConfig {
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
export function resource(config: () => ResourceConfig) {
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
    const createCode =
      options?.createCode ?? (options?.manage ? `${code}:manage` : `${code}:create`);
    const updateCode =
      options?.updateCode ?? (options?.manage ? `${code}:manage` : `${code}:update`);
    const deleteCode =
      options?.deleteCode ?? (options?.manage ? `${code}:manage` : `${code}:delete`);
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
