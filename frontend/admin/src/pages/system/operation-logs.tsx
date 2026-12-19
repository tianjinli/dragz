import { useCallback, useEffect, useState } from "react";
import { Collapse, Descriptions, Drawer, Space, Tag, theme, type TableColumnsType } from "antd";
import { Eye } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  listOperationLogOptionsApi,
  listOperationLogsApi,
  type OperationLogOption,
  type ResourceRecord,
} from "@/api/system";
import {
  DataTablePage,
  type DataTableQuery,
} from "@/components/DataTablePage";
import { formatDateTime } from "@/utils/format-time";
import { jsonBlockStyle } from "@/utils/code-block";
import { formatBrowser, formatDevice } from "@/utils/user-agent";
import i18n from "@/i18n";

const operationLogColumns = (): TableColumnsType<ResourceRecord> =>
  ([
    {
      title: i18n.t("system.security.operationTime"),
      dataIndex: "createdAt",
      width: 180,
      render: (value: unknown) =>
        value ? formatDateTime(value as string | number | Date) : "—",
    },
    {
      title: i18n.t("system.security.account"),
      dataIndex: "username",
      width: 120,
    },
    {
      title: i18n.t("system.security.module"),
      dataIndex: "moduleLabel",
      width: 160,
    },
    {
      title: i18n.t("system.security.operationAction"),
      dataIndex: "actionLabel",
      width: 120,
    },
    {
      title: i18n.t("system.security.ipAddress"),
      dataIndex: "ip",
      width: 140,
      render: (value: unknown) => String(value ?? "") || "—",
    },
    {
      title: i18n.t("system.security.ipLocation"),
      dataIndex: "location",
      width: 160,
      render: (value: unknown) => String(value ?? "") || "—",
    },
    {
      title: i18n.t("system.security.durationMs"),
      key: "durationMs",
      width: 110,
      render: (_: unknown, row: ResourceRecord) =>
        String(row.durationMs ?? "") || "—",
    },
    {
      title: i18n.t("system.security.result"),
      key: "result",
      width: 100,
      render: (_: unknown, row: ResourceRecord) =>
        row.success ? (
          <Tag color="success">{i18n.t("common.success")}</Tag>
        ) : (
          <Tag color="error">{i18n.t("common.failed")}</Tag>
        ),
    },
  ] as TableColumnsType<ResourceRecord>).map((column) => ({
    ...column,
    // 表头和数据单元格都强制单行；长内容由表格的 overflow 裁切/省略，不换行。
    onHeaderCell: () => ({ style: { whiteSpace: "nowrap" as const } }),
    onCell: () => ({ style: { whiteSpace: "nowrap" as const } }),
  }));
function hasAuditSnapshot(value: unknown) {
  if (value == null) return false;
  if (typeof value === "object") {
    return Object.keys(value as object).length > 0;
  }
  return String(value).trim() !== "";
}

function prettyAuditSnapshot(value: unknown) {
  return JSON.stringify(value, null, 2);
}

function OperationLogDetailDrawer({
  row,
  open,
  onClose,
}: {
  row: ResourceRecord | null;
  open: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const { token } = theme.useToken();
  const showBefore = hasAuditSnapshot(row?.before);
  const showAfter = hasAuditSnapshot(row?.after);
  return (
    <Drawer
      open={open}
      onClose={onClose}
      width={720}
      title={t("system.security.operationDetail")}
    >
      {row ? (
        <Space orientation="vertical" size={16} style={{ width: "100%" }}>
          <Descriptions column={1} bordered size="small">
            <Descriptions.Item label={t("system.security.operationTime")}>
              {row.createdAt
                ? formatDateTime(row.createdAt as string | number | Date)
                : "—"}
            </Descriptions.Item>
            <Descriptions.Item label={t("system.security.account")}>
              {String(row.username ?? "") || "—"}
            </Descriptions.Item>
            <Descriptions.Item label={t("system.security.module")}>
              {String(row.moduleLabel ?? row.module ?? "") || "—"}
            </Descriptions.Item>
            <Descriptions.Item label={t("system.security.operationAction")}>
              {String(row.actionLabel ?? row.action ?? "") || "—"}
            </Descriptions.Item>
            <Descriptions.Item label={t("system.security.ipAddress")}>
              {String(row.ip ?? "") || "—"}
            </Descriptions.Item>
            <Descriptions.Item label={t("system.security.ipLocation")}>
              {String(row.location ?? "") || "—"}
            </Descriptions.Item>
            {row.errorCode || row.errorMessage ? (
              <Descriptions.Item label={t("system.security.errorInfo")}>
                {[row.errorCode, row.errorMessage].filter(Boolean).join(" · ")}
              </Descriptions.Item>
            ) : null}
            <Descriptions.Item label={t("system.security.result")}>
              <Space size={8}>
                {row.success ? (
                  <Tag color="success">{t("common.success")}</Tag>
                ) : (
                  <Tag color="error">{t("common.failed")}</Tag>
                )}
                {row.statusCode ? (
                  <span style={{ color: token.colorTextSecondary }}>
                    {String(row.statusCode)}
                  </span>
                ) : null}
              </Space>
            </Descriptions.Item>
          </Descriptions>
          {showBefore ? (
            <div>
              <div style={{ marginBottom: token.marginXS, fontWeight: 500 }}>
                {t("system.security.beforeValue")}
              </div>
              <pre style={jsonBlockStyle(token)}>{prettyAuditSnapshot(row.before)}</pre>
            </div>
          ) : null}
          {showAfter ? (
            <div>
              <div style={{ marginBottom: token.marginXS, fontWeight: 500 }}>
                {t("system.security.afterValue")}
              </div>
              <pre style={jsonBlockStyle(token)}>{prettyAuditSnapshot(row.after)}</pre>
            </div>
          ) : null}
          <Collapse
            destroyOnHidden
            // 技术信息默认展开：排障时最常看的就是 method/path/权限码，
            // 多一次点击不值得；要看变更前后快照时再收起。
            defaultActiveKey={["technical"]}
            items={[
              {
                key: "technical",
                label: t("system.security.technicalInfo"),
                children: (
                  <Descriptions column={1} bordered size="small">
                    <Descriptions.Item label={t("system.security.method")}>
                      {String(row.method ?? "") || "—"}
                    </Descriptions.Item>
                    <Descriptions.Item label={t("system.security.path")}>
                      {String(row.path ?? "") || "—"}
                    </Descriptions.Item>
                    <Descriptions.Item label={t("system.security.permissionCode")}>
                      {String(row.permission ?? "") || "—"}
                    </Descriptions.Item>
                    <Descriptions.Item label={t("system.security.requestId")}>
                      {String(row.requestId ?? "") || "—"}
                    </Descriptions.Item>
                    <Descriptions.Item label={t("system.security.durationMs")}>
                      {String(row.durationMs ?? "") || "—"}
                    </Descriptions.Item>
                    <Descriptions.Item label={t("system.security.device")}>
                      {formatDevice(String(row.userAgent ?? "")) || "—"}
                    </Descriptions.Item>
                    <Descriptions.Item label={t("system.security.browser")}>
                      {formatBrowser(String(row.userAgent ?? "")) || "—"}
                    </Descriptions.Item>
                  </Descriptions>
                ),
              },
            ]}
          />
        </Space>
      ) : null}
    </Drawer>
  );
}

export function OperationLogPage() {
  const { t } = useTranslation();
  const [options, setOptions] = useState<{
    modules: OperationLogOption[];
    actions: OperationLogOption[];
  }>({ modules: [], actions: [] });
  const [detail, setDetail] = useState<ResourceRecord | null>(null);

  useEffect(() => {
    let alive = true;
    listOperationLogOptionsApi()
      .then((result) => {
        if (alive) setOptions(result);
      })
      .catch(() => {
        // The filter dropdowns degrade to empty; the list still loads.
      });
    return () => {
      alive = false;
    };
  }, [i18n.language]);

  const load = useCallback(
    (q: DataTableQuery) => {
      const filters = q.filters ?? {};
      return listOperationLogsApi({
        page: q.page,
        pageSize: q.pageSize,
        username: String(filters.username ?? ""),
        ip: String(filters.ip ?? ""),
        module: String(filters.module ?? ""),
        action: String(filters.action ?? ""),
        success:
          typeof filters.success === "boolean" ? filters.success : undefined,
        createdFrom: String(filters.createdFrom ?? ""),
        createdTo: String(filters.createdTo ?? ""),
      });
    },
    [],
  );
  return (
    <>
      <DataTablePage
        title={t("system.security.operationLog")}
        hideKeyword
        loadData={load}
        searchFilters={[
          {
            key: "module",
            label: t("system.security.module"),
            type: "select",
            options: options.modules.map((option) => ({
              label: option.label,
              value: option.value,
            })),
            width: 160,
          },
          {
            key: "action",
            label: t("system.security.operationAction"),
            type: "select",
            options: options.actions.map((option) => ({
              label: option.label,
              value: option.value,
            })),
            width: 140,
          },
          {
            key: "username",
            label: t("system.security.account"),
            width: 140,
          },
          {
            key: "ip",
            label: t("system.security.ipAddress"),
            width: 150,
          },
          {
            key: "success",
            label: t("system.security.result"),
            type: "select",
            options: [
              { label: t("common.success"), value: true },
              { label: t("common.failed"), value: false },
            ],
            width: 120,
          },
          {
            key: "createdAt",
            label: t("system.security.operationTimeRange"),
            type: "dateRange",
            rangeKeys: ["createdFrom", "createdTo"],
            width: 280,
          },
        ]}
        columns={operationLogColumns()}
        actions={[
          {
            icon: <Eye size={16} />,
            label: t("system.security.operationDetail"),
            onClick: (row) => setDetail(row),
          },
        ]}
      />
      <OperationLogDetailDrawer
        row={detail}
        open={detail !== null}
        onClose={() => setDetail(null)}
      />
    </>
  );
}
