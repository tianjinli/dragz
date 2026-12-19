import i18n from "@/i18n";
import {
  createdAtColumn,
  enabledField,
  resource,
  sortField,
} from "./resource-page";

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
    sortField(),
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
