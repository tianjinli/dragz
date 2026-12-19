import { useCallback, useMemo, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { Tag } from "antd";
import { Eye } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  getMyNoticeApi,
  listMyNoticesApi,
  listMyNotificationsApi,
  markNoticeReadApi,
  markNotificationReadApi,
  type ResourceRecord,
} from "@/api/system";
import {
  DataTablePage,
  type DataTableQuery,
} from "@/components/DataTablePage";
import { NoticeDetailDrawer } from "@/components/NoticeDetailDrawer";
import { NoticePriorityTag } from "@/components/NoticePriorityTag";
import { useMessagesStore } from "@/stores/messages";
import { formatDateTime } from "@/utils/format-time";
import { normalizeNoticeType } from "@/utils/notice";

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
