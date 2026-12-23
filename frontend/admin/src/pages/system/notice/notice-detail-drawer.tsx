import { Fragment, useEffect, useState, type ReactNode } from "react";
import { Drawer, Tag, theme } from "antd";
import { useTranslation } from "react-i18next";
import {
  listNoticeTargetsApi,
  type ResourceRecord,
} from "./api";
import { EntityTags } from "@/components/EntityTags";
import { NoticePriorityTag } from "./notice-priority-tag";
import { RichTextContent } from "@/components/RichTextEditor";
import { formatDateTime } from "@/utils/format-time";
import { normalizeNoticeType } from "./notice-utils";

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
  const targetType = String(detail.targetType ?? "all");
  const targetTypeLabel = String(
    {
      all: t("pages.notice.targetAll"),
      user: t("pages.notice.targetUser"),
      department: t("pages.notice.targetDepartment"),
      role: t("pages.notice.targetRole"),
    }[targetType] ??
      detail.targetType ??
      "—",
  );
  // 仅「指定用户/部门/角色」才在下方单独占一行展示投放对象；「全部用户」不展示。
  const hasSpecificTargets =
    targetType === "user" ||
    targetType === "department" ||
    targetType === "role";
  const targetTags = targetNames.map((name) => ({ name }));

  const rows: NoticeDetailCell[][] = [
    [{ label: t("pages.notice.title"), value: String(detail.title ?? "") || "—" }],
    [
      {
        label: t("common.type"),
        value: (
          <Tag bordered={false} color={announcement ? "orange" : "blue"}>
            {announcement
              ? t("pages.notice.announcement")
              : t("pages.notice.notification")}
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
        label: t("pages.notice.priority"),
        value: (
          <>
            <NoticePriorityTag priority={detail.priority} />
            {detail.isPinned ? (
              <Tag bordered={false} color="gold">
                {t("pages.notice.isPinned")}
              </Tag>
            ) : null}
          </>
        ),
      },
      {
        label: t("pages.notice.targetType"),
        value: targetTypeLabel,
      },
    ],
  ];
  if (hasSpecificTargets) {
    rows.push([
      {
        label: t("pages.notice.targetIds"),
        value: <EntityTags items={targetTags} expand />,
      },
    ]);
  }
  if (detail.publishAt) {
    rows.push([
      { label: t("pages.notice.publishedAt"), value: time(detail.publishAt) },
      {
        label: t("pages.notice.publishedBy"),
        value: String(detail.publisherName ?? "") || "—",
      },
    ]);
  }
  if (detail.revokedAt) {
    rows.push([
      { label: t("pages.notice.revokedAt"), value: time(detail.revokedAt) },
      {
        label: t("pages.notice.revokedBy"),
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
      label: t("pages.notice.updater"),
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
          {t("pages.notice.content")}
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
  if (type !== "user" && type !== "department" && type !== "role") {
    return ids.map((value) => String(value));
  }
  // 与公告管理页共用同一个租户作用域的候选接口。旧的 listUsersApi 等是
  // 平台控制台接口，租户用户调用会被守卫拒绝，导致这里拿不到名字。
  try {
    const { items } = await listNoticeTargetsApi(type);
    return items
      .filter((row) => want.has(Number(row.id)))
      .map((row) => String(row.label));
  } catch {
    return ids.map((value) => String(value));
  }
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
    draft: t("pages.notice.draft"),
    published: t("pages.notice.publishedStatus"),
    revoked: t("pages.notice.revokedStatus"),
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
                ? t("pages.notice.notification")
                : t("pages.notice.announcement")
            }${t("pages.notice.detailSuffix")}`
          : ""
      }
    >
      {detail ? (
        <NoticeDetailTable
          detail={detail}
          statusColor={statusColors[status] ?? "default"}
          statusLabel={statusLabels[status] ?? t("pages.notice.publishedStatus")}
          targetNames={targetNames}
        />
      ) : null}
    </Drawer>
  );
}
