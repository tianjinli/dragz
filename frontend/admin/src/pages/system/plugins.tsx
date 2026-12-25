import { useCallback, useEffect, useState } from "react";
import { Button, Card, Input, Modal, Switch, Tag, Tooltip, Typography, message } from "antd";
import { Download, PackageMinus } from "lucide-react";
import { useTranslation } from "react-i18next";
import { ListPagePanel } from "@/components/ListPagePanel";
import { Page } from "@/components/Page";
import { actionColumnWidth } from "@/components/TableActionGroup";
import { TablePanel } from "@/components/TablePanel";
import { normalizeListColumns } from "@/utils/table-columns";
import {
  installPluginApi,
  listPluginsApi,
  uninstallPluginApi,
  updatePluginEnabledApi,
  type PluginRecord,
} from "@/api/system";
import { useAuthStore } from "@/stores/auth";
import { postAuthMessage } from "@/utils/auth-sync";

/**
 * Plugin center — Available / Installed+Disabled / Installed+Enabled.
 *
 * - Status always shows a Switch. Uninstalled and builtin are disabled (off / on).
 * - Available (!installed): Actions offer Install (migrations, stay disabled).
 * - Installed: Switch toggles Enable/Disable; Uninstall when disabled.
 *
 * The switch and buttons reflect SERVER state, never an optimistic guess:
 * enabling can fail. On failure the interceptor already surfaced the localized
 * backend message; reloading re-reads the truth.
 */
export function PluginPage() {
  const { t } = useTranslation();
  const [items, setItems] = useState<PluginRecord[]>([]);
  const [loading, setLoading] = useState(false);
  const [pending, setPending] = useState<string>();
  // PLUGIN-DROP-001: uninstall drops the plugin's tables with no backup, so
  // the modal demands the plugin id be typed verbatim before arming the call.
  const [uninstallTarget, setUninstallTarget] = useState<PluginRecord>();
  const [uninstallConfirm, setUninstallConfirm] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setItems(await listPluginsApi());
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const refreshAccess = () => {
    void useAuthStore.getState().loadAccess().catch(() => undefined);
    // Other tabs of the same browser hold a cached menus/codes/plugin list;
    // tell them to re-read their access bundle immediately.
    postAuthMessage({ type: "access-changed" });
  };

  const applyToggle = async (row: PluginRecord, next: boolean) => {
    setPending(row.id);
    try {
      await updatePluginEnabledApi(row.id, next);
      void message.success(
        next ? t("system.plugins.pluginEnabled") : t("system.plugins.pluginDisabled"),
      );
      await load();
      refreshAccess();
    } catch {
      await load();
    } finally {
      setPending(undefined);
    }
  };

  const toggle = (row: PluginRecord, next: boolean) => {
    // Disabling takes the plugin's pages and permission codes away from every
    // tenant at once, so the confirm names that blast radius. Enabling
    // applies directly.
    if (!next) {
      Modal.confirm({
        title: t("crud.statusConfirmTitle"),
        content: t("system.plugins.disablePluginHint", {
          name: String(row.name ?? row.id),
        }),
        okText: t("common.confirm"),
        cancelText: t("common.cancel"),
        onOk: () => applyToggle(row, next),
      });
      return;
    }
    void applyToggle(row, next);
  };

  // Install materialises schema and stamps installed; the switch stays off
  // until the administrator enables explicitly.
  const install = async (row: PluginRecord) => {
    setPending(row.id);
    try {
      await installPluginApi(row.id);
      void message.success(t("system.plugins.installed"));
      await load();
    } catch {
      await load();
    } finally {
      setPending(undefined);
    }
  };

  // Returns whether the call succeeded so the caller can decide whether to
  // dismiss the modal. Uninstall is destructive (drops tables, no backup), so
  // the modal must stay open on failure: the interceptor has already shown the
  // localized error, and keeping the typed id lets the user retry immediately.
  const uninstall = async (row: PluginRecord): Promise<boolean> => {
    setPending(row.id);
    try {
      await uninstallPluginApi(row.id);
      // Flip to Available immediately so Status never keeps a disabled Switch
      // while the list refetch is in flight.
      setItems((prev) =>
        prev.map((item) =>
          item.id === row.id
            ? { ...item, installed: false, enabled: false, lastError: "" }
            : item,
        ),
      );
      void message.success(t("system.plugins.uninstalled"));
      await load();
      refreshAccess();
      return true;
    } catch {
      await load();
      return false;
    } finally {
      setPending(undefined);
    }
  };

  return (
    <Page title={t("system.plugins.title")}>
      <Card className="table-card fit-list">
        <ListPagePanel title={t("system.plugins.listTitle")}>
          <TablePanel
            className="list-page-table"
            bordered
            sticky
            scroll={{ x: "max-content" }}
            rowKey="id"
            loading={loading}
            pagination={false}
            dataSource={items}
            columns={normalizeListColumns<PluginRecord>([
              { title: t("system.plugins.id"), dataIndex: "id", width: 120 },
              { title: t("common.name"), dataIndex: "name", width: 160 },
              { title: t("system.plugins.version"), dataIndex: "version", width: 100 },
              { title: t("system.plugins.description"), dataIndex: "description" },
              {
                title: t("system.plugins.dependencies"),
                dataIndex: "dependsOn",
                width: 140,
                render: (value: string[]) =>
                  value && value.length ? value.join(", ") : "—",
              },
              {
                title: t("system.plugins.pendingMigrations"),
                dataIndex: "pendingMigrations",
                width: 120,
                render: (value: number) =>
                  value > 0 ? <Tag color="orange">{value}</Tag> : null,
              },
              {
                title: t("common.status"),
                dataIndex: "enabled",
                width: 120,
                align: "center",
                ellipsis: false,
                render: (_: boolean, row: PluginRecord) => {
                  const notInstalled = !row.builtin && !row.installed;
                  return (
                    <Tooltip
                      title={
                        row.builtin
                          ? t("system.plugins.builtinCannotDisable")
                          : notInstalled
                            ? t("system.plugins.installFirst")
                            : row.lastError || undefined
                      }
                    >
                      <Switch
                        checked={row.enabled}
                        checkedChildren={t("common.enabled")}
                        disabled={row.builtin || notInstalled || pending === row.id}
                        loading={pending === row.id}
                        unCheckedChildren={t("common.disabled")}
                        onChange={(next) => void toggle(row, next)}
                      />
                    </Tooltip>
                  );
                },
              },
              {
                title: t("system.plugins.lastError"),
                dataIndex: "lastError",
                render: (value: string) =>
                  value ? (
                    <Typography.Text type="danger">{value}</Typography.Text>
                  ) : (
                    null
                  ),
              },
              {
                title: t("common.actions"),
                key: "actions",
                width: actionColumnWidth(2),
                ellipsis: false,
                render: (_: unknown, row: PluginRecord) => {
                  if (row.builtin) {
                    return (
                      <Tooltip title={t("system.plugins.builtinCannotUninstall")}>
                        <Button
                          aria-label={t("system.plugins.uninstall")}
                          danger
                          type="link"
                          size="small"
                          icon={<PackageMinus size={16} />}
                          disabled
                        />
                      </Tooltip>
                    );
                  }
                  if (!row.installed) {
                    return (
                      <Tooltip title={t("system.plugins.install")}>
                        <Button
                          aria-label={t("system.plugins.install")}
                          type="link"
                          size="small"
                          icon={<Download size={16} />}
                          loading={pending === row.id}
                          disabled={pending === row.id}
                          onClick={() => void install(row)}
                        />
                      </Tooltip>
                    );
                  }
                  if (row.noUninstall) {
                    return (
                      <Tooltip title={t("system.plugins.uninstallProtected")}>
                        <Button
                          aria-label={t("system.plugins.uninstall")}
                          danger
                          type="link"
                          size="small"
                          icon={<PackageMinus size={16} />}
                          disabled
                        />
                      </Tooltip>
                    );
                  }
                  const blocked = row.enabled
                    ? t("system.plugins.disableFirst")
                    : undefined;
                  return (
                    <Tooltip title={blocked || t("system.plugins.uninstall")}>
                      <Button
                        aria-label={t("system.plugins.uninstall")}
                        danger
                        type="link"
                        size="small"
                        icon={<PackageMinus size={16} />}
                        disabled={!!blocked || pending === row.id}
                        loading={pending === row.id}
                        onClick={() => {
                          setUninstallTarget(row);
                          setUninstallConfirm("");
                        }}
                      />
                    </Tooltip>
                  );
                },
              },
            ])}
          />
        </ListPagePanel>
      </Card>
      <Modal
        title={t("system.plugins.uninstallTitle", { name: uninstallTarget?.name ?? "" })}
        open={!!uninstallTarget}
        onCancel={() => setUninstallTarget(undefined)}
        okText={t("system.plugins.confirmUninstall")}
        okButtonProps={{
          danger: true,
          disabled: uninstallConfirm.trim() !== uninstallTarget?.id,
        }}
        cancelText={t("common.cancel")}
        confirmLoading={!!uninstallTarget && pending === uninstallTarget.id}
        onOk={async () => {
          if (!uninstallTarget) return;
          // Controlled <Modal> never closes itself on OK — only onCancel does.
          // Dismiss only when the server actually removed the plugin.
          const succeeded = await uninstall(uninstallTarget);
          if (succeeded) {
            setUninstallTarget(undefined);
            setUninstallConfirm("");
          }
        }}
      >
        <Typography.Paragraph type="danger">
          {t("system.plugins.uninstallDescription")}
        </Typography.Paragraph>
        <Typography.Paragraph>
          {t("system.plugins.uninstallConfirmPrompt", { id: uninstallTarget?.id ?? "" })}
        </Typography.Paragraph>
        <Input
          value={uninstallConfirm}
          onChange={(event) => setUninstallConfirm(event.target.value)}
          placeholder={uninstallTarget?.id}
          aria-label={t("system.plugins.uninstallConfirmPrompt", { id: uninstallTarget?.id ?? "" })}
        />
      </Modal>
    </Page>
  );
}
