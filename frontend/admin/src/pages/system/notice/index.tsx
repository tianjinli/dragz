import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Drawer,
  Tag,
  message,
} from "antd";
import {
  Eye,
  Send,
  Undo2,
} from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  getNoticeApi,
  listNoticeTargetsApi,
  publishNoticeApi,
  revokeNoticeApi,
  type ResourceRecord,
} from "./api";
import {
  ResourceCrudPage,
  type FieldConfig,
  type RowAction,
} from "@/components/ResourceCrudPage";
import { NoticeDetailTable } from "./notice-detail-drawer";
import { NoticePriorityTag } from "./notice-priority-tag";
import { useSystemConfigStore } from "@/stores/system-config";
import { formatDateTime } from "@/utils/format-time";
import {
  isAnnouncementNoticeType,
  normalizeNoticeType,
} from "./notice-utils";

/** Keep time-based row actions (notably the revoke window) fresh without a manual refresh. */
const ACTION_TICK_MS = 15_000;
function useActionClock(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), ACTION_TICK_MS);
    return () => window.clearInterval(timer);
  }, []);
  return now;
}

export function NoticePage() {
  const { t } = useTranslation();
  const now = useActionClock();
  const revokeWindowMinutes = useSystemConfigStore((s) =>
    Number(s.get("notice.revokeWindowMinutes", "5")),
  );
  const [detail, setDetail] = useState<ResourceRecord | null>(null);
  const [targetNames, setTargetNames] = useState<string[]>([]);
  const resolveTargetNames = async (row: ResourceRecord) => {
    const type = String(row.targetType || "");
    const ids = Array.isArray(row.targetIds) ? (row.targetIds as unknown[]) : [];
    if (type === "all" || ids.length === 0) return [];
    if (type !== "user" && type !== "department" && type !== "role") {
      return ids.map((v) => String(v));
    }
    const want = new Set(ids.map((v) => Number(v)));
    try {
      const { items } = await listNoticeTargetsApi(type);
      return items.filter((r) => want.has(Number(r.id))).map((r) => r.label);
    } catch {
      return ids.map((v) => String(v));
    }
  };
  const statusLabels: Record<string, string> = {
    draft: t("pages.notice.draft"),
    published: t("pages.notice.publishedStatus"),
    scheduled: t("pages.notice.scheduledStatus"),
    revoked: t("pages.notice.revokedStatus"),
  };
  const statusColors: Record<string, string> = {
    draft: "default",
    published: "green",
    scheduled: "blue",
    revoked: "red",
  };
  const effectiveStatus = (row: ResourceRecord) => String(row.status ?? "");
  // Stored state stays "published" for a future publish_at (migration 034
  // merged the old scheduled state into it). Show the operator intent: the
  // notice is published but has not reached users yet.
  const displayStatus = (row: ResourceRecord) => {
    const status = effectiveStatus(row);
    if (status !== "published" || !row.publishAt) return status;
    const publishAt = Date.parse(String(row.publishAt));
    return !Number.isNaN(publishAt) && publishAt > Date.now()
      ? "scheduled"
      : status;
  };
  const displayStatusLabels: Record<string, string> = statusLabels;
  const displayStatusColors: Record<string, string> = statusColors;
  const readonlyStatus = (row: ResourceRecord) =>
    ["published", "revoked"].includes(effectiveStatus(row));
  const actions: RowAction[] = [
    {
      icon: <Eye size={16} />,
      label: t("pages.notice.view"),
      reload: false,
      onClick: async (row) => {
        const d = await getNoticeApi(Number(row.id));
        setDetail(d);
        setTargetNames(await resolveTargetNames(d));
      },
    },
    {
      icon: <Send size={16} />,
      label: t("pages.notice.publish"),
      disabled: (row) => effectiveStatus(row) !== "draft",
      onClick: async (row) => {
        await publishNoticeApi(row.id);
        void message.success(t("pages.notice.published"));
      },
    },
    {
      icon: <Undo2 size={16} />,
      label: t("pages.notice.revoke"),
      disabled: (row) => {
        if (effectiveStatus(row) !== "published") return true;
        if (!(revokeWindowMinutes > 0) || !row.publishAt) return false;
        const publishedAt = Date.parse(String(row.publishAt));
        return (
          !Number.isNaN(publishedAt) &&
          now - publishedAt > revokeWindowMinutes * 60_000
        );
      },
      onClick: async (row) => {
        await revokeNoticeApi(row.id);
        void message.success(t("pages.notice.revoked"));
      },
    },
  ];
  const fields: FieldConfig[] = [
    {
      key: "noticeType",
      label: t("common.type"),
      type: "select",
      required: true,
      options: [
        { label: t("pages.notice.announcement"), value: "announcement" },
        { label: t("pages.notice.notification"), value: "notification" },
      ],
      onChange: (value, { setFieldValue }) => {
        if (isAnnouncementNoticeType(value)) {
          setFieldValue("targetType", "all");
          setFieldValue("targetIds", []);
        } else if (!String(value || "")) {
          setFieldValue("targetType", "user");
        } else {
          setFieldValue("targetType", "user");
          setFieldValue("targetIds", []);
        }
      },
    },
    {
      key: "priority",
      label: t("pages.notice.priority"),
      type: "select",
      required: true,
      options: [
        { label: t("pages.notice.priorityNormal"), value: "normal" },
        { label: t("pages.notice.priorityImportant"), value: "important" },
        { label: t("pages.notice.priorityUrgent"), value: "urgent" },
      ],
    },
    {
      key: "isPinned",
      label: t("pages.notice.isPinned"),
      type: "switch",
      switchDescriptionOn: t("pages.notice.isPinnedOn"),
      switchDescriptionOff: t("pages.notice.isPinnedOff"),
    },
    {
      key: "publishAt",
      label: t("pages.notice.publishAt"),
      type: "datetime",
      // Same rule as the backend: strictly later than now. With minute-precision
      // picking this means the next minute at the earliest; 0 is not "unbounded".
      minFromNowMinutes: 0,
      showToday: false,
      // Start empty: an empty publish time means "no publish time set"; only
      // the picked value is validated against "later than now".
      autoFillMinFromNow: false,
      // publishAt is nullable: clearing the picker must leave the field empty
      // instead of restoring the default, otherwise the clear icon is a no-op.
    },
    { key: "title", label: t("pages.notice.title"), required: true },
    {
      key: "content",
      label: t("pages.notice.content"),
      type: "rich-text",
      required: true,
    },
    {
      key: "targetType",
      label: t("pages.notice.targetType"),
      type: "select",
      required: true,
      dependencies: ["noticeType"],
      visibleWhen: (get) => normalizeNoticeType(get("noticeType")) === "notification",
      options: [
        { label: t("pages.notice.targetUser"), value: "user" },
        { label: t("pages.notice.targetDepartment"), value: "department" },
        { label: t("pages.notice.targetRole"), value: "role" },
      ],
      onChange: (_value, { setFieldValue }) => setFieldValue("targetIds", []),
    },
    {
      key: "targetIds",
      label: t("pages.notice.targetIds"),
      type: "select",
      // 部门沿用部门管理「上级部门」那棵树：同一份层级、同一套展开/搜索，
      // 只是这里可多选；人员与角色仍是扁平多选下拉。
      typeWhen: (get) =>
        String(get("targetType") || "") === "department"
          ? "tree-select"
          : "select",
      mode: "multiple",
      numeric: true,
      required: true,
      // 多选标签按控件宽度截断，被折叠的项显示为 +N。
      maxTagCount: "responsive",
      maxTagPlaceholder: (omitted) => `+${omitted.length}`,
      // 公告受众按部门 id 精确匹配（不展开子树）：勾选父部门只存父部门 id，
      // 勾选子部门也不会自动选上父部门；复选框只有选中/未选两态。
      treeCheckStrictly: true,
      dependencies: ["noticeType", "targetType"],
      visibleWhen: (get) => normalizeNoticeType(get("noticeType")) === "notification",
      optionDependencies: ["targetType"],
      optionLoader: async ({ values }) => {
        const type = String(values.targetType || "");
        if (type !== "user" && type !== "department" && type !== "role") {
          return [];
        }
        const { items } = await listNoticeTargetsApi(type);
        return items.map((row) => ({
          label: row.label,
          parentId: Number(row.parentId || 0),
          value: Number(row.id),
        }));
      },
    },
  ];
  const noticeDefaults = useMemo(
    () => ({
      noticeType: "announcement",
      priority: "normal",
      // Announcements force targetType=all on submit; starting at `user`
      // means switching to 通知 never has to fall back from an invalid `all`.
      targetType: "user",
      targetIds: [] as number[],
      isPinned: false,
    }),
    [],
  );
  const mapNoticeRecordValues = useCallback(
    (values: Record<string, unknown>) => {
      const noticeType = normalizeNoticeType(values.noticeType);
      return {
        ...values,
        noticeType,
        targetType: isAnnouncementNoticeType(noticeType)
          ? "all"
          : values.targetType === "all" || !values.targetType
            ? "user"
            : values.targetType,
      };
    },
    [],
  );
  const mapNoticeSubmitValues = useCallback(
    (values: Record<string, unknown>) => {
      const noticeType = normalizeNoticeType(values.noticeType);
      if (noticeType === "announcement") {
        return {
          ...values,
          noticeType,
          targetType: "all",
          targetIds: [],
        };
      }
      return {
        ...values,
        noticeType,
        targetType: values.targetType || "user",
        targetIds: Array.isArray(values.targetIds) ? values.targetIds : [],
      };
    },
    [],
  );
  return (
    <>
      <ResourceCrudPage
        title={t("pages.notice.noticeTitle")}
        endpoint="/system/notices"
        paged
        loadDetailOnEdit
        createCode="system:notice:manage"
        updateCode="system:notice:update"
        deleteCode="system:notice:delete"
        updateDisabled={readonlyStatus}
        deleteDisabled={readonlyStatus}
        hideStatusFilter
        searchPlaceholder={t("pages.notice.searchPlaceholder")}
        extraSearchFilters={[
          {
            key: "status",
            label: t("common.status"),
            options: [
              { label: statusLabels.draft, value: "draft" },
              { label: statusLabels.published, value: "published" },
              { label: statusLabels.scheduled, value: "scheduled" },
              { label: statusLabels.revoked, value: "revoked" },
            ],
          },
          {
            key: "noticeType",
            label: t("common.type"),
            options: [
              { label: t("pages.notice.announcement"), value: "announcement" },
              { label: t("pages.notice.notification"), value: "notification" },
            ],
          },
          {
            key: "priority",
            label: t("pages.notice.priority"),
            options: [
              { label: t("pages.notice.priorityNormal"), value: "normal" },
              { label: t("pages.notice.priorityImportant"), value: "important" },
              { label: t("pages.notice.priorityUrgent"), value: "urgent" },
            ],
          },
          {
            key: "createdAt",
            label: t("common.createdAt"),
            type: "dateRange",
            rangeKeys: ["createdFrom", "createdTo"],
            options: [],
          },
        ]}
      defaultValues={noticeDefaults}
      mapRecordValues={mapNoticeRecordValues}
      mapSubmitValues={mapNoticeSubmitValues}
      rowActions={actions}
      columns={[
        { title: t("pages.notice.title"), dataIndex: "title" },
        {
          title: t("common.type"),
          dataIndex: "noticeType",
          width: 100,
          labelMap: {
            announcement: t("pages.notice.announcement"),
            notice: t("pages.notice.announcement"),
            notification: t("pages.notice.notification"),
          },
        },
        {
          title: t("pages.notice.priority"),
          dataIndex: "priority",
          width: 120,
          render: (value) => <NoticePriorityTag priority={value} />,
        },
        {
          title: t("pages.notice.targetType"),
          dataIndex: "targetType",
          width: 110,
          labelMap: {
            all: t("pages.notice.targetAll"),
            user: t("pages.notice.targetUser"),
            department: t("pages.notice.targetDepartment"),
            role: t("pages.notice.targetRole"),
          },
        },
        {
          title: t("common.status"),
          dataIndex: "status",
          width: 110,
          render: (_value, record) => {
            const s = displayStatus(record);
            return (
              <Tag color={displayStatusColors[s] ?? "default"}>
                {displayStatusLabels[s] ?? s}
              </Tag>
            );
          },
        },
        {
          title: t("pages.notice.publishedAt"),
          dataIndex: "publishAt",
          width: 180,
          render: (value) =>
            value ? formatDateTime(value as string | number | Date) : "—",
        },
        {
          title: t("pages.notice.publishedBy"),
          dataIndex: "publisherName",
          width: 140,
        },
        {
          title: t("common.createdAt"),
          dataIndex: "createdAt",
          width: 180,
          render: (value) =>
            value ? formatDateTime(value as string | number | Date) : "—",
        },
      ]}
        fields={fields}
      />
      <Drawer
        open={!!detail}
        onClose={() => setDetail(null)}
        width={720}
        destroyOnHidden
        title={
          detail
            ? `${
                normalizeNoticeType(detail.noticeType) === "notification"
                  ? t("pages.notice.notification")
                  : t("pages.notice.announcement")
              }${t("pages.notice.detailSuffix")}`
            : ""
        }
        styles={{
          body: {
            display: "flex",
            flexDirection: "column",
            overflow: "hidden",
          },
        }}
      >
        {detail ? (
          <NoticeDetailTable
            detail={detail}
            targetNames={targetNames}
            statusLabel={
              displayStatusLabels[displayStatus(detail)] ??
              String(detail.status ?? "")
            }
            statusColor={displayStatusColors[displayStatus(detail)] ?? "default"}
          />
        ) : null}
      </Drawer>
    </>
  );
}
