import { useCallback } from "react";
import { Space, Tag, Tooltip } from "antd";
import { CircleAlert } from "lucide-react";
import { useTranslation } from "react-i18next";
import { listLoginLogsApi } from "@/api/system";
import {
  DataTablePage,
  type DataTableQuery,
} from "@/components/DataTablePage";
import { sessionDevice, sessionBrowser } from './online-users';

export function LoginLogPage() {
  const { t } = useTranslation();
  const load = useCallback((q: DataTableQuery) => {
    const filters = q.filters ?? {};
    return listLoginLogsApi({
      page: q.page,
      pageSize: q.pageSize,
      username: String(filters.username ?? ""),
      ip: String(filters.ip ?? ""),
      loginFrom: String(filters.loginFrom ?? ""),
      loginTo: String(filters.loginTo ?? ""),
      success: typeof filters.success === "boolean" ? filters.success : undefined,
    });
  }, []);
  return (
    <DataTablePage
      title={t("system.security.loginLog")}
      hideKeyword
      loadData={load}
      searchFilters={[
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
          key: "loginAt",
          label: t("system.security.loginTimeRange"),
          type: "dateRange",
          rangeKeys: ["loginFrom", "loginTo"],
          width: 280,
        },
      ]}
      columns={[
        { title: t("system.security.account"), dataIndex: "username" },
        { title: t("system.security.nickname"), dataIndex: "nickname" },
        { title: t("system.security.ipAddress"), dataIndex: "ip" },
        { title: t("system.security.ipLocation"), dataIndex: "location" },
        {
          title: t("system.security.device"),
          key: "device",
          render: (_, row) => sessionDevice(row),
        },
        {
          title: t("system.security.browser"),
          key: "browser",
          render: (_, row) => sessionBrowser(row),
        },
        { title: t("system.security.loginAt"), dataIndex: "createdAt" },
        {
          title: t("system.security.result"),
          key: "result",
          render: (_, row) => {
            const success = row.success === true || row.success === "true";
            const failureReason = String(row.failureReason ?? "").trim();
            return (
              <Space size={8}>
                <Tag color={success ? "success" : "error"}>
                  {success ? t("common.success") : t("common.failed")}
                </Tag>
                {!success && failureReason ? (
                  <Tooltip title={failureReason} trigger={["hover", "focus"]}>
                    <span
                      aria-label={`${t("system.security.failureReason")}: ${failureReason}`}
                      style={{ cursor: "pointer", display: "inline-flex" }}
                      tabIndex={0}
                    >
                      <CircleAlert aria-hidden size={14} />
                    </span>
                  </Tooltip>
                ) : null}
              </Space>
            );
          },
        },
      ]}
    />
  );
}
