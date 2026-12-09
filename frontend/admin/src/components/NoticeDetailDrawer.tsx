import { Fragment, useEffect, useState, type ReactNode } from "react";
import { Drawer, Tag, theme } from "antd";
import { useTranslation } from "react-i18next";
import {
  listDepartmentsApi,
  listRolesApi,
  listUsersApi,
  type ResourceRecord,
} from "@/api/system";
import { NoticePriorityTag } from "@/components/NoticePriorityTag";
import { TableEllipsisTip } from "@/components/TableEllipsisTip";
import { RichTextContent } from "@/components/RichTextEditor";
import { formatDateTime } from "@/utils/format-time";
import { normalizeNoticeType } from "@/utils/notice";

const NOTICE_DETAIL_LABEL_WIDTH = 108;

interface NoticeDetailCell {
  label: string;
  value: ReactNode;
}

export function NoticeDetailTable({
  detail,
  targetNames,
  statusLabel,
  statusColor,
}: {
  detail: ResourceRecord;
  targetNames: string[];
  statusLabel: string;
  statusColor: string;
}) {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  const announcement =
    normalizeNoticeType(detail.noticeType) === "announcement";

  const cellStyle = {
    padding: `${token.paddingSM}px ${token.padding}px`,
    display: "flex",
    alignItems: "center",
    flexWrap: "wrap" as const,
    columnGap: 8,
    minWidth: 0,
    wordBreak: "break-word" as const,
  };
  const labelStyle = {
    ...cellStyle,
    flexWrap: "nowrap" as const,
    whiteSpace: "nowrap" as const,
    wordBreak: "keep-all" as const,
    background: token.colorFillAlter,
    color: token.colorTextSecondary,
  };
  const vertical = `1px solid ${token.colorSplit}`;
  const time = (value: unknown) =>
    value ? formatDateTime(value as string | number | Date) : "—";
  const targetTypeLabel = String(
    {
      all: t("system.content.targetAll"),
      user: t("system.content.targetUser"),
      department: t("system.content.targetDepartment"),
      role: t("system.content.targetRole"),
    }[String(detail.targetType ?? "all")] ??
      detail.targetType ??
      "—",
  );
  const targetNamesText =
    targetNames.length > 0 ? targetNames.join("、") : "";

  const rows: NoticeDetailCell[][] = [
    [{ label: t("system.content.title"), value: String(detail.title ?? "") || "—" }],
    [
      {
        label: t("common.type"),
        value: (
          <Tag bordered={false} color={announcement ? "orange" : "blue"}>
            {announcement
              ? t("system.content.announcement")
              : t("system.content.notification")}
          </Tag>
        ),
      },
      {
        label: t("common.status"),
        value: (
          <Tag bordered={false} color={statusColor}>
            {statusLabel}
          </Tag>
        ),
      },
    ],
    [
      {
        label: t("system.content.priority"),
        value: (
          <>
            <NoticePriorityTag priority={detail.priority} />
            {detail.isPinned ? (
              <Tag bordered={false} color="gold">
                {t("system.content.isPinned")}
              </Tag>
            ) : null}
          </>
        ),
      },
      {
        label: t("system.content.targetType"),
        value: targetNamesText ? (
          <span style={{ flex: "1 1 auto", minWidth: 0 }}>
            <TableEllipsisTip title={`${targetTypeLabel}：${targetNamesText}`}>
              {`${targetTypeLabel}：${targetNamesText}`}
            </TableEllipsisTip>
          </span>
        ) : (
          targetTypeLabel
        ),
      },
    ],
  ];
  if (detail.publishAt) {
    rows.push([
      { label: t("system.content.publishedAt"), value: time(detail.publishAt) },
      {
        label: t("system.content.publishedBy"),
        value: String(detail.publisherName ?? "") || "—",
      },
    ]);
  }
  if (detail.revokedAt) {
    rows.push([
      { label: t("system.content.revokedAt"), value: time(detail.revokedAt) },
      {
        label: t("system.content.revokedBy"),
        value: String(detail.revokerName ?? "") || "—",
      },
    ]);
  }
  rows.push([
    { label: t("common.createdAt"), value: time(detail.createdAt) },
    {
      label: t("common.creator"),
      value: String(detail.creatorName ?? "") || "—",
    },
  ]);
  rows.push([
    { label: t("common.updatedAt"), value: time(detail.updatedAt) },
    {
      label: t("system.content.updater"),
      value:
        String(detail.updaterName || detail.creatorName || "") || "—",
    },
  ]);

  return (
    <div
      style={{
        flex: 1,
        minHeight: 0,
        display: "flex",
        flexDirection: "column",
        border: `1px solid ${token.colorSplit}`,
        borderRadius: token.borderRadiusLG,
        overflow: "hidden",
        background: token.colorBgContainer,
      }}
    >
      {rows.map((cells, rowIndex) => (
        <div
          key={rowIndex}
          style={{
            display: "grid",
            gridTemplateColumns:
              cells.length === 1
                ? `${NOTICE_DETAIL_LABEL_WIDTH}px 1fr`
                : `${NOTICE_DETAIL_LABEL_WIDTH}px 1fr ${NOTICE_DETAIL_LABEL_WIDTH}px 1fr`,
            borderTop: rowIndex === 0 ? undefined : vertical,
          }}
        >
          {cells.map((cell, cellIndex) => (
            <Fragment key={`${rowIndex}-${cellIndex}`}>
              <div
                style={{
                  ...labelStyle,
                  borderLeft: cellIndex === 0 ? undefined : vertical,
                }}
              >
                {cell.label}
              </div>
              <div style={{ ...cellStyle, borderLeft: vertical }}>
                {cell.value}
              </div>
            </Fragment>
          ))}
        </div>
      ))}
      <div
        style={{
          flex: 1,
          minHeight: 0,
          display: "flex",
          borderTop: vertical,
        }}
      >
        <div
          style={{
            ...labelStyle,
            width: NOTICE_DETAIL_LABEL_WIDTH,
            flexShrink: 0,
            alignItems: "flex-start",
          }}
        >
          {t("system.content.content")}
        </div>
        <div
          className="notice-detail-content"
          style={{
            flex: 1,
            minWidth: 0,
            overflowY: "auto",
            borderLeft: vertical,
            padding: `${token.paddingSM}px ${token.padding}px`,
          }}
        >
          <RichTextContent html={detail.content} />
        </div>
      </div>
    </div>
  );
}

async function resolveTargetNames(detail: ResourceRecord) {
  const type = String(detail.targetType || "");
  const ids = Array.isArray(detail.targetIds) ? detail.targetIds : [];
  if (type === "all" || ids.length === 0) return [];
  const want = new Set(ids.map((value) => Number(value)));
  if (type === "user") {
    const page = await listUsersApi({ page: 1, pageSize: 200 });
    return (page.items || [])
      .filter((row) => want.has(Number(row.id)))
      .map((row) => String(row.nickname || row.username || row.id));
  }
  if (type === "department") {
    const rows = await listDepartmentsApi();
    return rows
      .filter((row) => want.has(Number(row.id)))
      .map((row) => String(row.name || row.id));
  }
  if (type === "role") {
    const rows = await listRolesApi();
    return rows
      .filter((row) => want.has(Number(row.id)))
      .map((row) => String(row.name || row.code || row.id));
  }
  return ids.map((value) => String(value));
}

export function NoticeDetailDrawer({
  open,
  onClose,
  detail,
}: {
  open: boolean;
  onClose: () => void;
  detail: ResourceRecord | null;
}) {
  const { t } = useTranslation();
  const [targetNames, setTargetNames] = useState<string[]>([]);
  const targetType = String(detail?.targetType || "");
  const targetIdsKey = JSON.stringify(detail?.targetIds || []);
  const detailId = detail?.id;

  useEffect(() => {
    let cancelled = false;
    setTargetNames([]);
    if (!open || !detail || targetType === "all" || targetIdsKey === "[]") {
      return;
    }
    void resolveTargetNames(detail)
      .then((names) => {
        if (!cancelled) setTargetNames(names);
      })
      .catch(() => {
        if (!cancelled) setTargetNames([]);
      });
    return () => {
      cancelled = true;
    };
  }, [detail, detailId, open, targetIdsKey, targetType]);

  const isNotification =
    normalizeNoticeType(detail?.noticeType) === "notification";
  const status = String(detail?.status ?? "published");
  const statusLabels: Record<string, string> = {
    draft: t("system.content.draft"),
    published: t("system.content.publishedStatus"),
    revoked: t("system.content.revokedStatus"),
  };
  const statusColors: Record<string, string> = {
    draft: "default",
    published: "green",
    revoked: "red",
  };

  return (
    <Drawer
      destroyOnHidden
      onClose={onClose}
      open={open}
      size={720}
      styles={{
        body: {
          display: "flex",
          flexDirection: "column",
          overflow: "hidden",
        },
      }}
      title={
        detail
          ? `${
              isNotification
                ? t("system.content.notification")
                : t("system.content.announcement")
            }${t("system.content.detailSuffix")}`
          : ""
      }
    >
      {detail ? (
        <NoticeDetailTable
          detail={detail}
          statusColor={statusColors[status] ?? "default"}
          statusLabel={statusLabels[status] ?? t("system.content.publishedStatus")}
          targetNames={targetNames}
        />
      ) : null}
    </Drawer>
  );
}
