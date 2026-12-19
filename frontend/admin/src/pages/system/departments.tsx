import { Plus } from "lucide-react";
import {
  selectableTreeRows,
  type SelectOption,
} from "@/components/ResourceCrudPage";
import { listDepartmentsApi } from "@/api/system";
import { listMemberOptions } from "@/api/lifecycle";
import i18n from "@/i18n";
import type { ResourceRecord } from "@/api/system";
import {
  createdAtColumn,
  enabledField,
  resource,
  sortField,
} from "./resource-page";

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
        // /api/system/users is the platform console's global account list and
        // is Platform-gated. Tenant people live in /api/tenant/members, which
        // is tenant-scoped and obeys the caller's data scope; the picker uses
        // its /options alias because the department page holds department
        // buttons, not system:member:query. Filtering is local.
        const members = await listMemberOptions();
        const needle = String(keyword || "").trim().toLowerCase();
        const options: SelectOption[] = members
          .filter((member) => member.enabled)
          .filter((member) =>
            departmentIds.includes(Number(member.departmentId || 0)),
          )
          .filter((member) =>
            !needle ||
            `${member.nickname || ""} ${member.username || ""} ${member.email || ""}`
              .toLowerCase()
              .includes(needle),
          )
          .map((member) => {
            const label = String(
              member.nickname || member.username || member.userId,
            );
            const outsideCurrentDepartment =
              Number(member.departmentId || 0) !== currentDepartmentId;
            return {
              className: outsideCurrentDepartment
                ? "department-leader-option-outside-current"
                : undefined,
              label,
              value: member.userId,
            };
          });
        // Current leader missing from the enabled members (disabled or moved):
        // keep the reference visible and greyed so save does not drop it.
        if (currentLeaderId && !options.some((o) => o.value === currentLeaderId))
          options.unshift({
            className: undefined,
            disabled: true,
            label: `${String(editing?.leaderName || currentLeaderId)} · ${i18n.t("common.disabledOption")}`,
            value: currentLeaderId,
          });
        return options;
      },
    },
    sortField(),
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
