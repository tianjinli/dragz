import { useCallback, useEffect, useMemo, useState, type Key } from "react";
import { App as AntApp, Button, Drawer, Tooltip } from "antd";
import { KeyRound, LogOut } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  listSessionsApi,
  revokeSessionsBatchApi,
  revokeUserSessionsApi,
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

export function sessionDevice(row: ResourceRecord) {
  return formatDevice(String(row.userAgent ?? ""), String(row.deviceName ?? ""));
}

export function sessionBrowser(row: ResourceRecord) {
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
