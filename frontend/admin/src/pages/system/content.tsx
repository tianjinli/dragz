import { useCallback, useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router-dom";
import {
  Button,
  Drawer,
  Modal,
  Tag,
  Tooltip,
  message,
} from "antd";
import {
  Copy,
  Download,
  Eye,
  ListTree,
  Send,
  Trash2,
  Undo2,
  Upload as UploadIcon,
} from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  deleteFileApi,
  downloadFileApi,
  getFileDetailApi,
  getMyNoticeApi,
  getNoticeApi,
  listFilesApi,
  listMyNoticesApi,
  listMyNotificationsApi,
  listNoticeTargetsApi,
  markNoticeReadApi,
  markNotificationReadApi,
  publishNoticeApi,
  revokeNoticeApi,
  storageFileContentUrl,
  toAbsoluteHttpUrl,
  type ResourceRecord,
} from "@/api/system";
import {
  DataTablePage,
  type DataTableQuery,
} from "@/components/DataTablePage";
import { FilePreviewOverlay } from "@/components/FilePreviewOverlay";
import { FileUploadModal } from "@/components/FileUploadModal";
import {
  NoticeDetailDrawer,
  NoticeDetailTable,
} from "@/components/NoticeDetailDrawer";
import { NoticePriorityTag } from "@/components/NoticePriorityTag";
import {
  ResourceCrudPage,
  type FieldConfig,
  type RowAction,
} from "@/components/ResourceCrudPage";
import { useMessagesStore } from "@/stores/messages";
import { useSystemConfigStore } from "@/stores/system-config";
import { formatDateTime } from "@/utils/format-time";
import { displayText } from "@/utils/display";
import { formatFileSize } from "@/utils/format-file-size";
import {
  isAnnouncementNoticeType,
  normalizeNoticeType,
} from "@/utils/notice";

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
    draft: t("system.content.draft"),
    published: t("system.content.publishedStatus"),
    scheduled: t("system.content.scheduledStatus"),
    revoked: t("system.content.revokedStatus"),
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
      label: t("system.content.view"),
      reload: false,
      onClick: async (row) => {
        const d = await getNoticeApi(Number(row.id));
        setDetail(d);
        setTargetNames(await resolveTargetNames(d));
      },
    },
    {
      icon: <Send size={16} />,
      label: t("system.content.publish"),
      disabled: (row) => effectiveStatus(row) !== "draft",
      onClick: async (row) => {
        await publishNoticeApi(row.id);
        void message.success(t("system.content.published"));
      },
    },
    {
      icon: <Undo2 size={16} />,
      label: t("system.content.revoke"),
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
        void message.success(t("system.content.revoked"));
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
        { label: t("system.content.announcement"), value: "announcement" },
        { label: t("system.content.notification"), value: "notification" },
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
      label: t("system.content.priority"),
      type: "select",
      required: true,
      options: [
        { label: t("system.content.priorityNormal"), value: "normal" },
        { label: t("system.content.priorityImportant"), value: "important" },
        { label: t("system.content.priorityUrgent"), value: "urgent" },
      ],
    },
    {
      key: "isPinned",
      label: t("system.content.isPinned"),
      type: "switch",
    },
    {
      key: "publishAt",
      label: t("system.content.publishAt"),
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
    { key: "title", label: t("system.content.title"), required: true },
    {
      key: "content",
      label: t("system.content.content"),
      type: "rich-text",
      required: true,
    },
    {
      key: "targetType",
      label: t("system.content.targetType"),
      type: "select",
      required: true,
      dependencies: ["noticeType"],
      visibleWhen: (get) => normalizeNoticeType(get("noticeType")) === "notification",
      options: [
        { label: t("system.content.targetUser"), value: "user" },
        { label: t("system.content.targetDepartment"), value: "department" },
        { label: t("system.content.targetRole"), value: "role" },
      ],
      onChange: (_value, { setFieldValue }) => setFieldValue("targetIds", []),
    },
    {
      key: "targetIds",
      label: t("system.content.targetIds"),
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
        title={t("system.content.noticeTitle")}
        endpoint="/system/notices"
        paged
        loadDetailOnEdit
        createCode="system:notice:manage"
        updateCode="system:notice:manage"
        deleteCode="system:notice:manage"
        updateDisabled={readonlyStatus}
        deleteDisabled={readonlyStatus}
        hideStatusFilter
        searchPlaceholder={t("system.content.searchPlaceholder")}
        extraSearchFilters={[
          {
            key: "status",
            label: t("common.status"),
            placeholder: t("system.content.allStatuses"),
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
            placeholder: t("system.content.allTypes"),
            options: [
              { label: t("system.content.announcement"), value: "announcement" },
              { label: t("system.content.notification"), value: "notification" },
            ],
          },
          {
            key: "priority",
            label: t("system.content.priority"),
            placeholder: t("system.content.allPriorities"),
            options: [
              { label: t("system.content.priorityNormal"), value: "normal" },
              { label: t("system.content.priorityImportant"), value: "important" },
              { label: t("system.content.priorityUrgent"), value: "urgent" },
            ],
          },
          {
            key: "status",
            label: t("common.status"),
            placeholder: t("system.content.allStatuses"),
            options: Object.entries(statusLabels).map(([value, label]) => ({
              label,
              value,
            })),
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
        { title: t("system.content.title"), dataIndex: "title" },
        {
          title: t("common.type"),
          dataIndex: "noticeType",
          width: 100,
          labelMap: {
            announcement: t("system.content.announcement"),
            notice: t("system.content.announcement"),
            notification: t("system.content.notification"),
          },
        },
        {
          title: t("system.content.priority"),
          dataIndex: "priority",
          width: 120,
          render: (value) => <NoticePriorityTag priority={value} />,
        },
        {
          title: t("system.content.targetType"),
          dataIndex: "targetType",
          width: 110,
          labelMap: {
            all: t("system.content.targetAll"),
            user: t("system.content.targetUser"),
            department: t("system.content.targetDepartment"),
            role: t("system.content.targetRole"),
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
          title: t("system.content.publishedAt"),
          dataIndex: "publishAt",
          width: 180,
          render: (value) =>
            value ? formatDateTime(value as string | number | Date) : "—",
        },
        {
          title: t("system.content.publishedBy"),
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
                  ? t("system.content.notification")
                  : t("system.content.announcement")
              }${t("system.content.detailSuffix")}`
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

type InboxTab = "all" | "notice" | "notification";

function parseInboxTab(value: string | null): InboxTab {
  return value === "notice" || value === "notification" ? value : "all";
}

export function MyMessagesPage() {
  const { t } = useTranslation();
  const refreshBell = useMessagesStore((state) => state.refresh);
  const [searchParams] = useSearchParams();
  const [current, setCurrent] = useState<ResourceRecord | null>(null);
  // 兼容小铃铛深链 ?tab=notice / ?tab=notification，映射为类型筛选初始值
  const initialFilterValues = useMemo(() => {
    const tab = parseInboxTab(searchParams.get("tab"));
    if (tab === "notice") return { kind: "announcement" };
    if (tab === "notification") return { kind: "notification" };
    return {};
  }, [searchParams]);

  const load = useCallback(
    async (q: DataTableQuery) => {
      const keyword = String(q.filters.title ?? "");
      const kind = q.filters.kind as string | undefined;
      const mapNoticeRow = (row: ResourceRecord) => {
        const noticeType = normalizeNoticeType(row.noticeType);
        return {
          ...row,
          noticeType,
          _kind: noticeType,
          _source: "notice" as const,
          read: row.read,
          _sort: String(row.publishAt || row.createdAt || ""),
        };
      };

      if (kind === "announcement") {
        const data = await listMyNoticesApi({
          page: 1,
          pageSize: 100,
          keyword,
        } as never);
        const items = (data.items || [])
          .map(mapNoticeRow)
          .filter((row) => row._kind === "announcement");
        const start = (q.page - 1) * q.pageSize;
        return {
          items: items.slice(start, start + q.pageSize),
          total: items.length,
        };
      }
      if (kind === "notification") {
        const [notices, notifications] = await Promise.all([
          listMyNoticesApi({
            page: 1,
            pageSize: 100,
            keyword,
          } as never),
          listMyNotificationsApi({
            page: 1,
            pageSize: 50,
            keyword,
          } as never),
        ]);
        const merged = [
          ...(notices.items || [])
            .map(mapNoticeRow)
            .filter((row) => row._kind === "notification"),
          ...(notifications.items || []).map((row) => ({
            ...row,
            _kind: "notification" as const,
            _source: "inbox" as const,
            _sort: String(row.createdAt || ""),
          })),
        ].sort((a, b) => String(b._sort).localeCompare(String(a._sort)));
        const start = (q.page - 1) * q.pageSize;
        return {
          items: merged.slice(start, start + q.pageSize),
          total: merged.length,
        };
      }
      const [notices, notifications] = await Promise.all([
        listMyNoticesApi({ page: 1, pageSize: 50, keyword }),
        listMyNotificationsApi({ page: 1, pageSize: 50, keyword }),
      ]);
      const merged = [
        ...(notices.items || []).map(mapNoticeRow),
        ...(notifications.items || []).map((row) => ({
          ...row,
          _kind: "notification" as const,
          _source: "inbox" as const,
          _sort: String(row.createdAt || ""),
        })),
      ].sort((a, b) => String(b._sort).localeCompare(String(a._sort)));
      const start = (q.page - 1) * q.pageSize;
      return {
        items: merged.slice(start, start + q.pageSize),
        total: merged.length,
      };
    },
    [],
  );

  const columns = useMemo(
    () => [
      { title: t("system.content.title"), dataIndex: "title", width: 180 },
      {
        title: t("common.type"),
        dataIndex: "_kind",
        width: 100,
        render: (value: unknown) =>
          value === "notification"
            ? t("system.content.inboxNotifications")
            : t("system.content.inboxNotices"),
      },
      {
        title: t("system.content.priority"),
        dataIndex: "priority",
        width: 110,
        render: (value: unknown, row: ResourceRecord) =>
          row._source === "inbox" ? "—" : <NoticePriorityTag priority={value} />,
      },
      {
        title: t("common.status"),
        dataIndex: "read",
        width: 90,
        render: (value: unknown) => (
          <Tag color={value ? "default" : "blue"}>
            {value ? t("system.content.read") : t("system.content.unread")}
          </Tag>
        ),
      },
      {
        title: t("system.content.publishedAt"),
        dataIndex: "publishAt",
        width: 170,
        render: (_: unknown, row: ResourceRecord) => {
          const value = (row.publishAt || row.createdAt || "") as
            | string
            | number
            | Date
            | "";
          return value ? formatDateTime(value) : "—";
        },
      },
      {
        title: t("system.content.publishedBy"),
        dataIndex: "publisherName",
        width: 120,
        render: (value: unknown, row: ResourceRecord) => {
          if (value) return String(value);
          // Inbox notifications are system-generated and carry no publisher.
          return row._source === "inbox"
            ? t("system.content.channel.system")
            : "—";
        },
      },
      {
        title: t("system.content.readTime"),
        dataIndex: "readAt",
        width: 170,
        render: (value: unknown) =>
          value ? formatDateTime(value as string | number | Date) : "—",
      },
    ],
    [t],
  );


  return (
    <>
      <DataTablePage
        title={t("system.content.myMessages")}
        loadData={load}
        columns={columns}
        hideKeyword
        initialFilterValues={initialFilterValues}
        searchFilters={[
          {
            key: "title",
            label: t("system.content.title"),
            placeholder: t("system.content.title"),
          },
          {
            key: "kind",
            label: t("common.type"),
            type: "select",
            placeholder: t("system.content.allTypes"),
            options: [
              { label: t("system.content.inboxNotices"), value: "announcement" },
              {
                label: t("system.content.inboxNotifications"),
                value: "notification",
              },
            ],
          },
        ]}
        actions={[
          {
            icon: <Eye size={16} />,
            label: t("system.content.view"),
            onClick: async (row, reload) => {
              if (row._source === "inbox") {
                setCurrent({
                  ...row,
                  noticeType: "notification",
                  status: "published",
                  _kind: "notification",
                  _source: "inbox",
                });
                if (!row.read) {
                  await markNotificationReadApi(row.id);
                  await reload();
                  await refreshBell();
                }
                return;
              }
              const detail = await getMyNoticeApi(row.id);
              const noticeType = normalizeNoticeType(detail.noticeType);
              setCurrent({
                ...detail,
                noticeType,
                _kind: noticeType,
                _source: "notice",
              });
              if (!row.read) {
                await markNoticeReadApi(row.id);
                await reload();
                await refreshBell();
              }
            },
          },
        ]}
      />
      <NoticeDetailDrawer
        detail={current}
        onClose={() => setCurrent(null)}
        open={!!current}
      />
    </>
  );
}

export function FilePage() {
  const { t } = useTranslation();
  const [reloadKey, setReloadKey] = useState(0);
  const [uploadOpen, setUploadOpen] = useState(false);
  const [previewFile, setPreviewFile] = useState<ResourceRecord | null>(null);
  const reload = useCallback(() => setReloadKey((k) => k + 1), []);
  const load = useCallback(
    (q: DataTableQuery) => {
      const { createdFrom, createdTo } = q.filters as {
        createdFrom?: string;
        createdTo?: string;
      };
      return listFilesApi({
        keyword: q.keyword,
        page: q.page,
        pageSize: q.pageSize,
        createdFrom,
        createdTo,
        reloadKey,
      });
    },
    [reloadKey],
  );
  const batchDelete = (keys: number[], clear: () => void) => {
    Modal.confirm({
      title: t("system.content.batchDelete"),
      content: t("system.content.batchDeleteConfirm", { count: keys.length }),
      okButtonProps: { danger: true },
      okText: t("common.confirm"),
      cancelText: t("common.cancel"),
      onOk: async () => {
        const results = await Promise.allSettled(
          keys.map((id) => deleteFileApi(id)),
        );
        const removed = results.filter((r) => r.status === "fulfilled").length;
        void message.success(
          t("system.content.batchDeleteResult", { count: removed }),
        );
        clear();
        reload();
      },
    });
  };
  const columns = [
    {
      title: t("system.content.fileName"),
      dataIndex: "originalName",
      width: 400,
      render: (_value: unknown, row: ResourceRecord) =>
        String(row.originalName ?? row.name ?? ""),
    },
    {
      title: t("system.content.size"),
      dataIndex: "size",
      render: (value: unknown) => formatFileSize(value),
    },
    { title: t("common.type"), dataIndex: "mimeType" },
    { title: t("system.content.storageLocation"), dataIndex: "storageName" },
    { title: t("system.content.uploader"), dataIndex: "uploaderName" },
    // UploadedAt is the real ingest time; createdAt is only the metadata row's
    // insert time. Data timestamps are formatted by normalizeListColumns, and
    // the width + nowrap keep the full "yyyy-MM-dd HH:mm:ss" visible.
    {
      title: t("system.content.uploadedAt"),
      dataIndex: "uploadedAt",
      width: 180,
      ellipsis: false,
      onCell: () => ({ style: { whiteSpace: "nowrap" as const } }),
    },
  ];
  const actions = [
    {
      icon: <Eye size={16} />,
      label: t("common.preview"),
      onClick: (row: ResourceRecord) => setPreviewFile(row),
    },
    {
      icon: <Copy size={16} />,
      label: t("system.content.copyLink"),
      onClick: async (row: ResourceRecord) => {
        const link = String(row.accessType) === "public"
          ? storageFileContentUrl(row.id)
          : toAbsoluteHttpUrl(`/api/system/files/${row.id}/download`);
        try {
          await navigator.clipboard.writeText(link);
          void message.success(t("system.content.linkCopied"));
        } catch {
          void message.error(t("system.content.linkCopyFailed"));
        }
      },
    },
    {
      icon: <Download size={16} />,
      label: t("system.content.download"),
      onClick: (row: ResourceRecord) =>
        downloadFileApi(
          row.id,
          String(row.originalName || row.name || "download"),
        ),
    },
    {
      icon: <Trash2 size={16} />,
      label: t("common.delete"),
      danger: true,
      confirmName: (row: ResourceRecord) =>
        String(row.originalName ?? row.name ?? ""),
      onClick: async (
        row: ResourceRecord,
        reloadTable: () => Promise<void>,
      ) => {
        await deleteFileApi(row.id);
        void message.success(t("system.content.deleted"));
        await reloadTable();
      },
    },
  ];
  return (
    <>
      <DataTablePage
        keywordPlaceholder={t("system.content.fileName")}
        searchFilters={[
          {
            key: "uploadedAt",
            label: t("system.content.uploadedAt"),
            type: "dateRange",
            rangeKeys: ["createdFrom", "createdTo"],
            width: 260,
          },
        ]}
        title={t("system.content.fileTitle")}
        loadData={load}
        columns={columns}
        actions={actions}
        showAllActions
        selectable
        selectionActions={({ selectedKeys, clear }) => (
          <Tooltip title={t("system.content.batchDelete")}>
            <Button
              aria-label={t("system.content.batchDelete")}
              danger
              disabled={selectedKeys.length === 0}
              icon={<Trash2 size={16} />}
              onClick={() => batchDelete(selectedKeys, clear)}
            />
          </Tooltip>
        )}
        extra={
          <Button
            aria-label={t("system.content.uploadFile")}
            title={t("system.content.uploadFile")}
            type="primary"
            icon={<UploadIcon size={16} />}
            onClick={() => setUploadOpen(true)}
          />
        }
      />
      <FileUploadModal
        open={uploadOpen}
        onClose={() => setUploadOpen(false)}
        onFinished={reload}
      />
      <FilePreviewOverlay
        file={previewFile}
        onClose={() => setPreviewFile(null)}
      />
    </>
  );
}
export function FileReferencesPage() {
  const { t } = useTranslation();
  const [current, setCurrent] = useState<{
    file: ResourceRecord;
    references: ResourceRecord[];
  } | null>(null);
  const load = useCallback(
    (q: DataTableQuery) =>
      listFilesApi({
        keyword: q.keyword,
        page: q.page,
        pageSize: q.pageSize,
        status: "ready",
      }),
    [],
  );
  const columns = [
    { title: t("system.content.fileName"), dataIndex: "originalName" },
    {
      title: t("system.content.referenceCount"),
      dataIndex: "referenceCount",
    },
    { title: t("system.content.uploader"), dataIndex: "uploaderName" },
    { title: t("system.content.time"), dataIndex: "createdAt" },
  ];
  const actions = [
    {
      icon: <ListTree size={16} />,
      label: t("system.content.viewReferences"),
      onClick: async (row: ResourceRecord) => {
        setCurrent(await getFileDetailApi(row.id));
      },
    },
  ];
  return (
    <>
      <DataTablePage
        title={t("system.content.referencesTitle")}
        loadData={load}
        columns={columns}
        actions={actions}
      />
      <Drawer
        open={!!current}
        title={String(
          current?.file?.originalName || t("system.content.referenceDetail"),
        )}
        size={640}
        onClose={() => setCurrent(null)}
      >
        {(current?.references ?? []).map((ref) => (
          <div key={String(ref.id)}>
            <Tag>{displayText(ref.businessType)}</Tag>
            {displayText(ref.businessId)} · {displayText(ref.fieldName)}
          </div>
        ))}
        {(current?.references ?? []).length === 0 && (
          <div>{t("system.content.noReferences")}</div>
        )}
      </Drawer>
    </>
  );
}
