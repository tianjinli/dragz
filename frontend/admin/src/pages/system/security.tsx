import { useCallback, useEffect, useMemo, useState, type Key } from "react";
import { App as AntApp, Button, Collapse, Descriptions, Drawer, Space, Tag, Tooltip, theme, type TableColumnsType } from "antd";
import { CircleAlert, Eye, KeyRound, LogOut } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  listLoginLogsApi,
  listOperationLogOptionsApi,
  listOperationLogsApi,
  listSessionsApi,
  revokeSessionsBatchApi,
  revokeUserSessionsApi,
  type OperationLogOption,
  type ResourceRecord,
} from "@/api/system";
import {
  DataTablePage,
  type DataTableQuery,
} from "@/components/DataTablePage";
import { TablePanel } from "@/components/TablePanel";
import { useAccessStore } from "@/stores/access";
import { formatDateTime } from "@/utils/format-time";
import { normalizeListColumns } from "@/utils/table-columns";
import { formatBrowser, formatDevice } from "@/utils/user-agent";
import i18n from "@/i18n";

function sessionDevice(row: ResourceRecord) {
  return formatDevice(String(row.userAgent ?? ""), String(row.deviceName ?? ""));
}

function sessionBrowser(row: ResourceRecord) {
  return formatBrowser(String(row.userAgent ?? ""));
}

export function isCurrentSession(row: ResourceRecord, currentSessionId = 0) {
  if (currentSessionId > 0 && Number(row.id) === currentSessionId) return true;
  return row.isCurrent === true || row.isCurrent === 1 || row.isCurrent === "true";
}

export function selectableTokenKeys(
  keys: Key[],
  rows: ResourceRecord[],
  currentSessionId: number,
) {
  return keys
    .map(Number)
    .filter((id) => {
      const row = rows.find((item) => Number(item.id) === id);
      return Boolean(row && !isCurrentSession(row, currentSessionId));
    });
}

export function OnlineUserPage() {
  const { t } = useTranslation();
  const { message } = AntApp.useApp();
  const currentUserId = Number(useAccessStore((state) => state.userInfo?.userId) ?? 0);
  const [tokenUser, setTokenUser] = useState<ResourceRecord | null>(null);
  const [listVersion, setListVersion] = useState(0);
  const load = useCallback(
    (q: DataTableQuery) => {
      void listVersion;
      const filters = q.filters ?? {};
      return listSessionsApi({
        page: q.page,
        pageSize: q.pageSize,
        username: String(filters.username ?? ""),
        ip: String(filters.ip ?? ""),
        loginFrom: String(filters.loginFrom ?? ""),
        loginTo: String(filters.loginTo ?? ""),
      });
    },
    [listVersion],
  );
  return (
    <>
      <DataTablePage
        title={t("system.security.onlineUser")}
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
          { title: t("system.security.lastLoginAt"), dataIndex: "lastLoginAt" },
        ]}
        actions={[
          {
            icon: <KeyRound size={16} />,
            label: t("system.security.tokenList"),
            onClick: (row) => setTokenUser(row),
          },
          {
            icon: <LogOut size={16} />,
            label: t("system.security.forceLogout"),
            danger: true,
            confirmTitle: (row) =>
              t("system.security.forceLogoutConfirm", {
                name: String(row.username ?? row.nickname ?? ""),
              }),
            confirmDescription: t("system.security.forceLogoutConfirmDetail"),
            hidden: (row) =>
              currentUserId > 0 && Number(row.userId) === currentUserId,
            onClick: async (row, reload) => {
              await revokeUserSessionsApi(Number(row.userId));
              void message.success(t("system.security.sessionRevoked"));
              await reload();
            },
          },
        ]}
      />
      <UserTokenDrawer
        user={tokenUser}
        onClose={() => setTokenUser(null)}
        onChanged={() => setListVersion((v) => v + 1)}
      />
    </>
  );
}

function UserTokenDrawer({
  user,
  onClose,
  onChanged,
}: {
  user: ResourceRecord | null;
  onClose: () => void;
  onChanged: () => void;
}) {
  const { t } = useTranslation();
  const { message } = AntApp.useApp();
  const [items, setItems] = useState<ResourceRecord[]>([]);
  const [currentSessionId, setCurrentSessionId] = useState(0);
  const [loading, setLoading] = useState(false);
  const [selectedKeys, setSelectedKeys] = useState<number[]>([]);
  const userId = user ? Number(user.userId) : 0;
  const account = user ? String(user.username ?? "") : "";

  const load = useCallback(async () => {
    if (!userId) return;
    setLoading(true);
    try {
      const data = await listSessionsApi({ userId, page: 1, pageSize: 200 });
      const sessionId = Number(data.currentSessionId ?? 0);
      setCurrentSessionId(sessionId);
      setItems(data.items);
      setSelectedKeys((prev) =>
        prev.filter((id) => {
          const row = data.items.find((item) => Number(item.id) === id);
          return row ? !isCurrentSession(row, sessionId) : false;
        }),
      );
    } finally {
      setLoading(false);
    }
  }, [userId]);

  useEffect(() => {
    if (!userId) {
      setItems([]);
      setCurrentSessionId(0);
      setSelectedKeys([]);
      return;
    }
    void load();
  }, [load, userId]);

  const batchDelete = async () => {
    const deletable = selectedKeys.filter((id) => {
      const row = items.find((item) => Number(item.id) === id);
      return row ? !isCurrentSession(row, currentSessionId) : false;
    });
    if (!deletable.length) {
      void message.warning(
        selectedKeys.length
          ? t("system.security.cannotRevokeSelfSession")
          : t("system.security.selectTokensFirst"),
      );
      return;
    }
    const result = await revokeSessionsBatchApi(deletable);
    void message.success(
      t("system.security.tokensRevoked", { count: result.revoked }),
    );
    await load();
    onChanged();
  };

  const columns = useMemo(() => {
    const nowrapProps = () => ({ style: { whiteSpace: "nowrap" as const } });
    return normalizeListColumns<ResourceRecord>([
      {
        title: t("system.security.ipAddress"),
        dataIndex: "ip",
        ellipsis: false,
        onHeaderCell: nowrapProps,
        onCell: nowrapProps,
      },
      {
        title: t("system.security.ipLocation"),
        dataIndex: "location",
        ellipsis: false,
        onHeaderCell: nowrapProps,
        onCell: nowrapProps,
      },
      {
        title: t("system.security.device"),
        key: "device",
        ellipsis: false,
        onHeaderCell: nowrapProps,
        onCell: nowrapProps,
        render: (_, row) => sessionDevice(row),
      },
      {
        title: t("system.security.browser"),
        key: "browser",
        ellipsis: false,
        onHeaderCell: nowrapProps,
        onCell: nowrapProps,
        render: (_, row) => sessionBrowser(row),
      },
      {
        title: t("system.security.expiresAt"),
        dataIndex: "expiresAt",
        ellipsis: false,
        onHeaderCell: nowrapProps,
        onCell: nowrapProps,
        render: (value) =>
          value == null || value === ""
            ? ""
            : formatDateTime(value as string | number | Date),
      },
    ]);
  }, [t]);

  return (
    <Drawer
      className="token-list-drawer"
      destroyOnHidden
      open={!!user}
      size={800}
      title={t("system.security.tokenListTitle", { account })}
      onClose={onClose}
      extra={
        <Tooltip title={t("system.security.batchDeleteTokens")}>
          <Button
            danger
            disabled={!selectedKeys.length}
            aria-label={t("system.security.batchDeleteTokens")}
            icon={<LogOut size={16} />}
            onClick={() => void batchDelete()}
          />
        </Tooltip>
      }
    >
      {/* list-table-main-wrapper is what TablePanel measures for scroll.y, so
          the vertical bar lives on the table body under a fixed header. */}
      <div className="list-table-main-wrapper fit-list">
        <TablePanel
          className="list-page-table token-list-table"
          bordered
          sticky
          tableLayout="auto"
          loading={loading}
          rowKey={(row) => Number(row.id)}
          dataSource={items}
          scroll={{ x: true }}
          rowSelection={{
            selectedRowKeys: selectedKeys,
            preserveSelectedRowKeys: false,
            onChange: (keys) =>
              setSelectedKeys(selectableTokenKeys(keys, items, currentSessionId)),
            getCheckboxProps: (row) => {
              const locked = isCurrentSession(row, currentSessionId);
              return {
                disabled: locked,
                // Block click / shift-range from toggling the locked checkbox.
                style: locked ? { pointerEvents: "none" } : undefined,
                title: locked
                  ? t("system.security.cannotRevokeSelfSession")
                  : undefined,
              };
            },
          }}
          pagination={false}
          columns={columns}
        />
      </div>
    </Drawer>
  );
}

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
            const success =
              row.success === true || row.success === 1 || row.success === "true";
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
function jsonBlockStyle(token: ReturnType<typeof theme.useToken>["token"]) {
  return {
    margin: 0,
    padding: token.paddingSM,
    borderRadius: token.borderRadius,
    background: token.colorFillQuaternary,
    color: token.colorText,
    fontSize: token.fontSizeSM,
    lineHeight: token.lineHeightSM,
    maxHeight: 240,
    overflow: "auto",
    whiteSpace: "pre-wrap" as const,
    wordBreak: "break-word" as const,
  };
}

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
