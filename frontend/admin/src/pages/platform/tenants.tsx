import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Button,
  Card,
  DatePicker,
  Dropdown,
  Form,
  Input,
  Modal,
  Select,
  Space,
  Switch,
  Tag,
  Tooltip,
  message,
} from "antd";
import dayjs, { type Dayjs } from "dayjs";
import { CalendarRange, Pencil, Plus, RotateCcw, Search, TimerReset, Undo2 } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  addTenantDomain,
  cancelTenantPurge,
  createTenant,
  listPlans,
  listTenantDomains,
  listTenants,
  removeTenantDomain,
  scheduleTenantPurge,
  updateTenant,
  updateTenantStatus,
  type PlatformPlan,
  type PlatformTenant,
  type TenantDomain,
} from "@/api/platform";
import { FormDrawer } from "@/components/FormDrawer";
import { formFieldTooltip, ValidatedFormItem } from "@/components/FormItemLabel";
import { InviteIssuedModal } from "@/components/InviteIssuedModal";
import { ListPagePanel } from "@/components/ListPagePanel";
import { NameTags } from "@/components/NameTags";
import { Page } from "@/components/Page";
import { STATUS_OPTIONS } from "@/components/ResourceCrudPage";
import { TableActionGroup, actionColumnWidth } from "@/components/TableActionGroup";
import { TablePanel } from "@/components/TablePanel";
import { useAccessStore } from "@/stores/access";
import { getScheduledPurgeDays } from "@/stores/system-config";
import { normalizeListColumns } from "@/utils/table-columns";
import { formatDateTime } from "@/utils/format-time";
import { SuperAdminDenied } from "./super-admin";

interface TenantFormValues {
  /** Create-only: the code cannot be changed once the tenant exists. */
  code?: string;
  name: string;
  planId: number;
  expiresAt: Dayjs;
  /** `$1[:$2]` entries: IP / domain / subdomain with optional port. */
  domains: string[];
  status: number;
  remark?: string;
  /** Create-only bootstrap invite. Empty shows the link instead of sending mail. */
  adminEmail?: string;
}

interface TenantQuery {
  keyword: string;
  status?: number;
  page: number;
  pageSize: number;
}

const CODE_PATTERN = /^[A-Za-z0-9_-]+$/;
const SLUG_PATTERN = /^[a-z][a-z0-9-]{1,62}$/;
const RESERVED_SLUGS = new Set(["www", "api", "admin", "app", "static"]);
const HOST_LABEL_PATTERN = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/;

/** The built-in tenant is never purged and its status switch stays locked. */
function isDefaultTenant(row: PlatformTenant) {
  return row.id === 1 || row.code === "default";
}

/** Split `$1[:$2]`; IPv6 with a port must be written as `[::1]:5280`. */
function splitDomainEntry(value: string) {
  let host = value;
  let port = "";
  if (host.startsWith("[")) {
    const matched = /^\[([^\]]+)\](?::(\d+))?$/.exec(host);
    if (matched) {
      host = matched[1];
      port = matched[2] ?? "";
    }
  } else if ((host.match(/:/g) ?? []).length === 1) {
    const [part, maybePort] = host.split(":");
    if (maybePort !== "") {
      host = part;
      port = maybePort;
    }
  }
  return { host, port };
}

/** Canonical form sent to the backend: lowercase host, port kept, IPv6 bracketed with port. */
function normalizeDomainEntry(raw: string) {
  const value = raw.trim().toLowerCase().replace(/\.+$/, "");
  if (!value) return "";
  const { host, port } = splitDomainEntry(value);
  const canonicalHost = port && host.includes(":") ? `[${host}]` : host;
  return port ? `${canonicalHost}:${port}` : canonicalHost;
}

function isValidIPv6(host: string) {
  try {
    return new URL(`http://[${host}]/`).hostname === `[${host}]`;
  } catch {
    return false;
  }
}

function isValidDomainHost(host: string) {
  if (host.includes(":")) return isValidIPv6(host);
  if (/^\d{1,3}(?:\.\d{1,3}){3}$/.test(host)) {
    return host.split(".").every((part) => Number(part) <= 255);
  }
  if (host.length > 253) return false;
  return host.split(".").every((label) => HOST_LABEL_PATTERN.test(label));
}

function isValidDomainEntry(value: string) {
  const entry = normalizeDomainEntry(value);
  if (!entry) return false;
  const { host, port } = splitDomainEntry(entry);
  if (port) {
    const number = Number(port);
    if (!Number.isInteger(number) || number < 1 || number > 65535) return false;
  }
  return isValidDomainHost(host);
}

function slugFromDomainEntry(entry: string) {
  const label = splitDomainEntry(entry).host.split(".")[0];
  return SLUG_PATTERN.test(label) && !RESERVED_SLUGS.has(label) ? label : "";
}

function normalizeDomains(
  values: string[] | undefined,
  deriveSlugFromHost: boolean,
) {
  const entries = (values ?? [])
    .map((value) => normalizeDomainEntry(value))
    .filter(Boolean);
  const first = entries[0] ?? "";
  const firstIsSlug = SLUG_PATTERN.test(first) && !RESERVED_SLUGS.has(first);
  // On create, a host in the first slot also seeds the slug from its first
  // label. On edit it must not: removing the slug tag while leaving e.g.
  // "baidu.com" would otherwise re-derive "baidu" and undo the deletion.
  const derived = deriveSlugFromHost ? slugFromDomainEntry(first) : "";
  return {
    primary: firstIsSlug ? first : derived,
    extras: firstIsSlug ? entries.slice(1) : entries,
  };
}

/** Built-in subscription terms for the expiry field's preset menu. */
const EXPIRY_PRESETS = [
  {
    key: "trial",
    label: "platform.expiryPresetTrial",
    resolve: () => dayjs().add(7, "day").startOf("day"),
  },
  {
    key: "month",
    label: "platform.expiryPresetMonth",
    resolve: () => dayjs().add(1, "month").startOf("day"),
  },
  {
    key: "quarter",
    label: "platform.expiryPresetQuarter",
    resolve: () => dayjs().add(3, "month").startOf("day"),
  },
  {
    key: "year",
    label: "platform.expiryPresetYear",
    resolve: () => dayjs().add(12, "month").startOf("day"),
  },
  {
    key: "twoYear",
    label: "platform.expiryPresetTwoYear",
    resolve: () => dayjs().add(24, "month").startOf("day"),
  },
  {
    key: "lifetime",
    label: "platform.expiryPresetLifetime",
    resolve: () => dayjs("2999-12-31").startOf("day"),
  },
] as const;

/** Date-only picker: always persist local midnight, never the previous UTC day. */
function expiryIso(value: Dayjs | undefined): string {
  return (value?.isValid() ? value : dayjs()).startOf("day").format("YYYY-MM-DDTHH:mm:ssZ");
}

export function PlatformTenantsPage() {
  const isSuperAdmin = useAccessStore((state) => !!state.userInfo?.isSuperAdmin);
  if (!isSuperAdmin) return <SuperAdminDenied />;
  return <TenantConsole />;
}

function TenantConsole() {
  const { t } = useTranslation();
  const [items, setItems] = useState<PlatformTenant[]>([]);
  const [plans, setPlans] = useState<PlatformPlan[]>([]);
  const [total, setTotal] = useState(0);
  const [query, setQuery] = useState<TenantQuery>({ keyword: "", page: 1, pageSize: 20 });
  const [keywordDraft, setKeywordDraft] = useState("");
  const [statusDraft, setStatusDraft] = useState<number>();
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [pending, setPending] = useState<string>();
  const [createOpen, setCreateOpen] = useState(false);
  const [issuedToken, setIssuedToken] = useState<string>();
  const [editing, setEditing] = useState<PlatformTenant>();
  const [editingDomains, setEditingDomains] = useState<TenantDomain[]>([]);
  const [createForm] = Form.useForm<TenantFormValues>();
  const [editForm] = Form.useForm<TenantFormValues>();

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const page = await listTenants({
        keyword: query.keyword,
        status: query.status,
        page: query.page,
        pageSize: query.pageSize,
      });
      setItems(page.items ?? []);
      setTotal(page.total ?? 0);
    } catch {
      setItems([]);
      setTotal(0);
    } finally {
      setLoading(false);
    }
  }, [query]);

  const loadPlans = useCallback(async () => {
    try {
      setPlans(await listPlans());
    } catch {
      setPlans([]);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    void loadPlans();
  }, [loadPlans]);

  const assignablePlans = useMemo(
    () => plans.filter((plan) => plan.status === 1),
    [plans],
  );

  const planOptions = useMemo(
    () =>
      (editing ? plans : assignablePlans).map((plan) => ({
        label: `${plan.name} (${plan.code})`,
        value: plan.id,
        disabled: plan.status !== 1,
      })),
    [assignablePlans, editing, plans],
  );

  const applySearch = () => {
    setQuery((previous) => ({
      ...previous,
      keyword: keywordDraft.trim(),
      status: statusDraft,
      page: 1,
    }));
  };

  const resetSearch = () => {
    setKeywordDraft("");
    setStatusDraft(undefined);
    setQuery({ keyword: "", page: 1, pageSize: query.pageSize });
  };

  const submitCreate = async () => {
    let values: TenantFormValues;
    try {
      values = await createForm.validateFields();
    } catch {
      return;
    }
    const { primary, extras } = normalizeDomains(values.domains, true);
    const adminEmail = (values.adminEmail ?? "").trim();
    setIssuedToken(undefined);
    setSaving(true);
    try {
      const created = await createTenant({
        code: (values.code ?? "").trim(),
        name: values.name.trim(),
        remark: values.remark?.trim() ?? "",
        slug: primary || undefined,
        planId: values.planId,
        expiresAt: expiryIso(values.expiresAt),
        status: values.status,
        adminEmail,
      });
      const tenantId = created.tenant?.id;
      for (const host of extras) {
        if (tenantId) await addTenantDomain(tenantId, host);
      }
      void message.success(t("platform.created"));
      setCreateOpen(false);
      // Development has no SMTP relay, so hand the operator the one-time link
      // to test the invite. Every other mode delivers by email and never
      // exposes the token in the UI.
      if (import.meta.env.MODE === "development" && created.inviteToken) {
        setIssuedToken(created.inviteToken);
      }
      const status = created.inviteDelivery || "pending";
      const text = t("platform.inviteMailResult", {
        status: t(`system.members.delivery.${status}`),
      });
      if (status === "failed") void message.error(text);
      else if (status === "skipped") void message.warning(text);
      else if (status === "pending") void message.info(text);
      else void message.success(text);
      await load();
    } catch {
      /* interceptor */
    } finally {
      setSaving(false);
    }
  };

  const isPurgePending = (row: PlatformTenant) =>
    row.purgeStatus === "pending_delete" && !!row.purgeAfter;

  const submitEdit = async () => {
    if (!editing) return;
    let values: TenantFormValues;
    try {
      values = await editForm.validateFields();
    } catch {
      return;
    }
    const { primary, extras } = normalizeDomains(values.domains, false);
    const enablingClearsPurge = values.status === 1 && isPurgePending(editing);
    setSaving(true);
    try {
      await updateTenant(editing.id, {
        name: values.name.trim(),
        remark: values.remark?.trim() ?? "",
        slug: primary,
        planId: values.planId,
        expiresAt: expiryIso(values.expiresAt),
        status: values.status,
      });
      const existingHosts = new Set(editingDomains.map((domain) => domain.host));
      for (const domain of editingDomains) {
        if (!extras.includes(domain.host)) {
          await removeTenantDomain(editing.id, domain.id);
        }
      }
      for (const host of extras) {
        if (!existingHosts.has(host)) await addTenantDomain(editing.id, host);
      }
      void message.success(
        enablingClearsPurge
          ? t("platform.purgeCancelledByEnable")
          : t("platform.tenantUpdated"),
      );
      setEditing(undefined);
      await load();
    } catch {
      /* interceptor */
    } finally {
      setSaving(false);
    }
  };

  const toggleStatus = async (row: PlatformTenant, status: number) => {
    if (isDefaultTenant(row)) return;
    const key = `${row.id}:status`;
    setPending(key);
    try {
      const result = await updateTenantStatus(row.id, status);
      if (status === 1 && result.purgeCancelled) {
        void message.success(t("platform.purgeCancelledByEnable"));
      } else {
        void message.success(t("platform.statusUpdated"));
      }
      await load();
    } finally {
      setPending(undefined);
    }
  };

  const schedulePurge = async (row: PlatformTenant, days: number) => {
    if (isDefaultTenant(row) || isPurgePending(row)) return;
    const key = `${row.id}:purge`;
    setPending(key);
    try {
      await scheduleTenantPurge(row.id, days);
      void message.success(t("platform.purgeScheduled"));
      await load();
    } finally {
      setPending(undefined);
    }
  };

  const confirmCancelPurge = (row: PlatformTenant) => {
    Modal.confirm({
      title: t("platform.cancelPurge"),
      content: t("platform.cancelPurgeConfirm", { name: row.name }),
      okText: t("common.confirm"),
      cancelText: t("common.cancel"),
      onOk: async () => {
        await cancelTenantPurge(row.id);
        void message.success(t("platform.purgeCancelled"));
        await load();
      },
    });
  };

  const openEdit = async (row: PlatformTenant) => {
    try {
      setEditingDomains(await listTenantDomains(row.id));
    } catch {
      setEditingDomains([]);
    }
    setEditing(row);
  };

  const createInitial: Partial<TenantFormValues> = {
    status: 1,
    planId: assignablePlans[0]?.id,
    expiresAt: dayjs().add(1, "year").startOf("day"),
    domains: [],
  };

  const editInitial: Partial<TenantFormValues> | undefined = editing
    ? {
        name: editing.name,
        planId: editing.planId || assignablePlans[0]?.id,
        expiresAt: editing.expiresAt
          ? dayjs(editing.expiresAt).startOf("day")
          : dayjs().add(1, "year").startOf("day"),
        domains: [
          ...(editing.slug ? [editing.slug] : []),
          ...editingDomains.map((domain) => domain.host),
        ],
        status: editing.status,
        remark: editing.remark ?? "",
      }
    : undefined;

  return (
    <Page title={t("platform.tenantsTitle")}>
      <Card className="table-card fit-list">
        <ListPagePanel
          title={t("platform.tenantsList")}
          toolbar={{
            actions: (
              <Tooltip title={t("common.add")}>
                <Button
                  aria-label={t("common.add")}
                  icon={<Plus size={16} />}
                  type="primary"
                  onClick={() => setCreateOpen(true)}
                />
              </Tooltip>
            ),
            search: (
              <Space wrap>
                <Input
                  allowClear
                  placeholder={t("platform.tenantKeywordPlaceholder")}
                  style={{ width: 200 }}
                  value={keywordDraft}
                  onChange={(event) => setKeywordDraft(event.target.value)}
                  onPressEnter={applySearch}
                />
                <Select
                  allowClear
                  options={STATUS_OPTIONS()}
                  placeholder={t("common.status")}
                  style={{ width: 120 }}
                  value={statusDraft}
                  onChange={(value) => setStatusDraft(value)}
                />
                <Tooltip title={t("crud.query")}>
                  <Button
                    aria-label={t("crud.query")}
                    icon={<Search size={16} />}
                    type="primary"
                    onClick={applySearch}
                  />
                </Tooltip>
                <Tooltip title={t("common.reset")}>
                  <Button
                    aria-label={t("common.reset")}
                    icon={<RotateCcw size={16} />}
                    onClick={resetSearch}
                  />
                </Tooltip>
              </Space>
            ),
          }}
        >
          <TablePanel
            className="list-page-table"
            bordered
            sticky
            scroll={{ x: "max-content" }}
            rowKey="id"
            loading={loading}
            pagination={{
              current: query.page,
              pageSize: query.pageSize,
              total,
              showSizeChanger: true,
              showTotal: (count) => t("common.total", { count }),
              onChange: (page, pageSize) =>
                setQuery((previous) => ({ ...previous, page, pageSize })),
            }}
            dataSource={items}
            columns={normalizeListColumns<PlatformTenant>([
              {
                title: t("platform.tenantName"),
                dataIndex: "name",
                width: 240,
                render: (value: string, row: PlatformTenant) => {
                  const purgePending = isPurgePending(row);
                  return (
                    <Space size={6} wrap>
                      <span>{value}</span>
                      {purgePending ? (
                        <Tooltip
                          title={t("platform.purgeAtTooltip", {
                            time: formatDateTime(row.purgeAfter),
                          })}
                        >
                          <Tag color="warning">{t("platform.purgePending")}</Tag>
                        </Tooltip>
                      ) : null}
                    </Space>
                  );
                },
              },
              { title: t("platform.tenantCode"), dataIndex: "code", width: 140 },
              { title: t("platform.plan"), dataIndex: "planName", width: 160 },
              {
                title: t("platform.expiresAt"),
                dataIndex: "expiresAt",
                width: 180,
                render: (value: string | null | undefined) =>
                  value ? formatDateTime(value) : null,
              },
              {
                title: t("platform.domain"),
                key: "domains",
                width: 240,
                ellipsis: false,
                render: (_: unknown, row: PlatformTenant) => {
                  // Show the primary slug first, then every custom host. The
                  // editor uses the same slug + domains order. NameTags keeps
                  // one line and folds overflow into a tooltip, like user roles.
                  return (
                    <NameTags
                      value={[
                        ...(row.slug ? [row.slug] : []),
                        ...(row.domains ?? []),
                      ]}
                    />
                  );
                },
              },
              {
                title: t("common.status"),
                dataIndex: "status",
                width: 100,
                ellipsis: false,
                render: (value: number, row: PlatformTenant) => {
                  const locked = isDefaultTenant(row);
                  const key = `${row.id}:status`;
                  const purgePending = isPurgePending(row);
                  return (
                    <Tooltip
                      title={
                        locked
                          ? t("platform.defaultTenantStatusLocked")
                          : purgePending
                            ? t("platform.enableCancelsPurgeHint")
                            : undefined
                      }
                    >
                      <Switch
                        checked={value === 1}
                        checkedChildren={t("common.enabled")}
                        disabled={locked || pending === key}
                        loading={pending === key}
                        unCheckedChildren={t("common.disabled")}
                        onChange={(checked) => void toggleStatus(row, checked ? 1 : 0)}
                      />
                    </Tooltip>
                  );
                },
              },
              { title: t("platform.remark"), dataIndex: "remark", width: 160 },
              {
                title: t("common.actions"),
                key: "actions",
                width: actionColumnWidth(2),
                ellipsis: false,
                render: (_: unknown, row: PlatformTenant) => {
                  const purgePending = isPurgePending(row);
                  // Keep the popconfirm copy in sync with the store at the
                  // moment the row is rendered, not with a stale module value.
                  const purgeDays = getScheduledPurgeDays();
                  return (
                    <TableActionGroup
                      actions={[
                        {
                          icon: <Pencil size={16} />,
                          label: t("common.edit"),
                          onClick: () => openEdit(row),
                        },
                        purgePending
                          ? {
                              icon: <Undo2 size={16} />,
                              label: t("platform.cancelPurge"),
                              onClick: () => confirmCancelPurge(row),
                            }
                          : {
                              icon: <TimerReset size={16} />,
                              label: t("platform.schedulePurge"),
                              danger: true,
                              disabled:
                                isDefaultTenant(row) ||
                                pending === `${row.id}:purge`,
                              confirmTitle: t("platform.schedulePurgeFor", {
                                name: row.name,
                              }),
                              confirmDescription: t("platform.schedulePurgeConfirm", {
                                days: purgeDays,
                              }),
                              confirmOkText: t("common.confirm"),
                              confirmClassName: "tenant-purge-popconfirm",
                              onClick: () => void schedulePurge(row, purgeDays),
                            },
                      ]}
                    />
                  );
                },
              },
            ])}
          />
        </ListPagePanel>
      </Card>

      <FormDrawer
        confirmLoading={saving}
        form={createForm}
        initialValues={createInitial}
        open={createOpen}
        title={t("platform.createTenant")}
        width={720}
        onClose={() => setCreateOpen(false)}
        onOk={() => void submitCreate()}
      >
        <TenantFields
          form={createForm}
          formKey={createOpen ? "create-open" : "create-closed"}
          initialValues={createInitial}
          planOptions={planOptions}
          codeEditable
          showAdminInvite
        />
      </FormDrawer>

      <FormDrawer
        confirmLoading={saving}
        form={editForm}
        initialValues={editInitial}
        open={!!editing}
        title={t("platform.editTenant")}
        width={720}
        onClose={() => setEditing(undefined)}
        onOk={() => void submitEdit()}
      >
        {editInitial ? (
          <TenantFields
            form={editForm}
            formKey={editing ? `edit-${editing.id}` : "edit-closed"}
            initialValues={editInitial}
            planOptions={planOptions}
            codeEditable={false}
            enableCancelsPurge={editing ? isPurgePending(editing) : false}
          />
        ) : null}
      </FormDrawer>

      <InviteIssuedModal
        open={!!issuedToken}
        token={issuedToken}
        onClose={() => setIssuedToken(undefined)}
      />
    </Page>
  );
}

/**
 * Date-only picker plus a separate subscription-term button. The button stays
 * outside the picker so the picker keeps its own calendar icon, and Form.Item
 * still writes the selected Dayjs through the forwarded value/onChange props.
 */
function ExpiryControl({
  id,
  onPreset,
  onChange,
  value,
}: {
  id?: string;
  onPreset: (key: string) => void;
  onChange?: (value: Dayjs | null) => void;
  value?: Dayjs | null;
}) {
  const { t } = useTranslation();
  return (
    <div className="tenant-expiry-control">
      <DatePicker
        className="tenant-expiry-input"
        format="YYYY-MM-DD"
        id={id}
        onChange={onChange}
        placeholder={t("common.selectPlaceholder", { label: t("platform.expiresAt") })}
        value={value}
      />
      <Dropdown
        menu={{
          items: EXPIRY_PRESETS.map((preset) => ({
            key: preset.key,
            label: t(preset.label),
          })),
          onClick: ({ key }) => onPreset(key),
        }}
        placement="bottomRight"
        trigger={["click"]}
      >
        <Button
          aria-label={t("platform.expiryPreset")}
          icon={<CalendarRange size={14} />}
          title={t("platform.expiryPreset")}
        />
      </Dropdown>
    </div>
  );
}

function TenantFields({
  form,
  formKey,
  initialValues,
  planOptions,
  codeEditable,
  enableCancelsPurge = false,
  showAdminInvite = false,
}: {
  form: ReturnType<typeof Form.useForm<TenantFormValues>>[0];
  formKey: string;
  initialValues: Partial<TenantFormValues>;
  planOptions: Array<{ label: string; value: number; disabled?: boolean }>;
  codeEditable: boolean;
  enableCancelsPurge?: boolean;
  showAdminInvite?: boolean;
}) {
  const { t } = useTranslation();
  const applyExpiryPreset = (key: string) => {
    const preset = EXPIRY_PRESETS.find((item) => item.key === key);
    if (!preset) return;
    form.setFieldsValue({ expiresAt: preset.resolve() });
  };
  return (
    <Form
      key={formKey}
      form={form}
      initialValues={initialValues}
      labelAlign="left"
      labelCol={{ flex: "0 0 96px" }}
      layout="horizontal"
      preserve={false}
      wrapperCol={{ flex: "1 1 auto" }}
    >
      <ValidatedFormItem
        name="name"
        label={t("platform.tenantName")}
        rules={[
          { required: true, whitespace: true, message: t("platform.nameRequired") },
          { max: 128, message: t("platform.nameRequired") },
        ]}
      >
        <Input maxLength={128} />
      </ValidatedFormItem>
      {codeEditable ? (
        <ValidatedFormItem
          name="code"
          label={t("platform.tenantCode")}
          rules={[
            { required: true, whitespace: true, message: t("platform.codeRequired") },
            { max: 64, message: t("platform.codeInvalid") },
            { pattern: CODE_PATTERN, message: t("platform.codeInvalid") },
          ]}
        >
          <Input maxLength={64} />
        </ValidatedFormItem>
      ) : null}
      <ValidatedFormItem
        name="planId"
        label={t("platform.plan")}
        placeholderKind="select"
        rules={[{ required: true, message: t("platform.planRequired") }]}
      >
        <Select options={planOptions} />
      </ValidatedFormItem>
      <ValidatedFormItem
        name="expiresAt"
        label={t("platform.expiresAt")}
        rules={[{ required: true, message: t("platform.expiresAtRequired") }]}
        showErrors
      >
        <ExpiryControl onPreset={applyExpiryPreset} />
      </ValidatedFormItem>
      {showAdminInvite ? (
        <ValidatedFormItem
          name="adminEmail"
          label={t("platform.adminEmail")}
          tooltip={formFieldTooltip(t("platform.adminEmailHint"))}
          rules={[
            { required: true, whitespace: true, message: t("platform.adminEmailRequired") },
            { type: "email", message: t("validation.email") },
          ]}
        >
          <Input maxLength={255} placeholder={t("platform.adminEmailPlaceholder")} />
        </ValidatedFormItem>
      ) : null}
      <ValidatedFormItem
        name="domains"
        label={t("platform.domain")}
        tooltip={formFieldTooltip(t("platform.domainHint"))}
        rules={[
          {
            validator: async (_, values: string[] | undefined) => {
              const entries = (values ?? [])
                .map((value) => normalizeDomainEntry(value))
                .filter(Boolean);
              if (entries.length === 0) return;
              for (const entry of entries) {
                if (!isValidDomainEntry(entry)) {
                  throw new Error(t("platform.domainInvalid"));
                }
              }
              if (new Set(entries).size !== entries.length) {
                throw new Error(t("platform.domainInvalid"));
              }
            },
          },
        ]}
        showErrors
      >
        <Select
          mode="tags"
          placeholder={t("platform.domainPlaceholder")}
          tokenSeparators={[",", " ", "\n"]}
        />
      </ValidatedFormItem>
      <Form.Item
        name="status"
        label={t("common.status")}
        extra={enableCancelsPurge ? t("platform.enableCancelsPurgeHint") : undefined}
        valuePropName="checked"
        getValueFromEvent={(checked: boolean) => (checked ? 1 : 0)}
        getValueProps={(value: number) => ({ checked: value === 1 })}
      >
        <Switch
          checkedChildren={t("common.enabled")}
          unCheckedChildren={t("common.disabled")}
        />
      </Form.Item>
      <Form.Item
        name="remark"
        label={t("platform.remark")}
        rules={[{ max: 500, message: t("platform.remarkTooLong") }]}
      >
        <Input.TextArea
          maxLength={500}
          placeholder={t("platform.remarkPlaceholder")}
          rows={3}
          showCount
        />
      </Form.Item>
    </Form>
  );
}
