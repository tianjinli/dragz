import { useCallback } from "react";
import { Space, Tag, Tooltip } from "antd";
import { CircleAlert } from "lucide-react";
import { useTranslation } from "react-i18next";
import { listOAuthAuditsApi } from "@/api/system";
import {
  DataTablePage,
  type DataTableQuery,
} from "@/components/DataTablePage";
import {
  PROVIDER_TYPES,
  PROVIDER_TYPE_LABEL_KEYS,
} from "@/utils/provider-label";
import { sessionDevice } from "./online-users";

// Binding events written by the backend (store.SocialBindLogLogin/Bind/Unbind)
// to sys_social_bind_log. Provider config changes live in the operation log,
// not on this page.
const EVENT_KEYS: Record<string, string> = {
  login: "eventLogin",
  bind: "eventBind",
  unbind: "eventUnbind",
};

// Each event gets its own tag color so login / bind / unbind rows are
// distinguishable at a glance.
const EVENT_COLORS: Record<string, string> = {
  login: "blue",
  bind: "green",
  unbind: "orange",
};

// Failure reasons are i18n keys stored verbatim by the backend; map them to
// the audit section's localized messages.
const REASON_KEYS: Record<string, string> = {
  "oauth_audit.reason.binding_required": "reasonBindingRequired",
  "oauth_audit.reason.not_bound": "reasonNotBound",
  "oauth_audit.reason.bind_failed": "reasonBindFailed",
  "oauth_audit.reason.identity_taken": "reasonIdentityTaken",
  "oauth_audit.reason.provider_bound": "reasonProviderBound",
  "oauth_audit.reason.account_disabled": "reasonAccountDisabled",
  "oauth_audit.reason.resolve_failed": "reasonResolveFailed",
};

export function OAuthAuditPage() {
  const { t } = useTranslation();
  const tr = (suffix: string) => t(`system.security.oauthAudit.${suffix}`);

  const load = useCallback((q: DataTableQuery) => {
    const f = q.filters ?? {};
    return listOAuthAuditsApi({
      page: q.page,
      pageSize: q.pageSize,
      event: String(f.event ?? ""),
      providerType: String(f.providerType ?? ""),
      success: typeof f.success === "string" ? f.success : "",
      keyword: String(f.keyword ?? ""),
    });
  }, []);

  // Rows and the filter name the vendor (GitHub / 企业微信 …); the admin-chosen
  // custom name only appears in the hover tip.
  const providerTypeLabel = (type: string) => {
    const key = PROVIDER_TYPE_LABEL_KEYS[type];
    return key ? t(key) : type;
  };

  const eventOptions = Object.keys(EVENT_KEYS).map((value) => ({
    label: tr(EVENT_KEYS[value]),
    value,
  }));
  const providerOptions = PROVIDER_TYPES.map((value) => ({
    label: providerTypeLabel(value),
    value,
  }));

  return (
    <DataTablePage
      title={tr("title")}
      hideKeyword
      loadData={load}
      searchFilters={[
        {
          key: "keyword",
          label: tr("accountKeyword"),
          placeholder: tr("accountKeyword"),
          width: 200,
        },
        {
          key: "event",
          label: tr("event"),
          type: "select",
          options: eventOptions,
          width: 140,
        },
        {
          key: "providerType",
          label: tr("providerType"),
          type: "select",
          options: providerOptions,
          width: 150,
        },
        {
          key: "success",
          label: tr("result"),
          type: "select",
          options: [
            { label: t("common.success"), value: "true" },
            { label: t("common.failed"), value: "false" },
          ],
          width: 120,
        },
      ]}
      columns={[
        {
          title: tr("event"),
          dataIndex: "event",
          render: (value) => {
            const key = String(value);
            const label = EVENT_KEYS[key] ? tr(EVENT_KEYS[key]) : key;
            return <Tag color={EVENT_COLORS[key] ?? "default"}>{label}</Tag>;
          },
        },
        {
          title: tr("provider"),
          dataIndex: "providerType",
          render: (value, row) => {
            const type = String(value ?? "");
            const customName = String(row.providerName ?? "").trim();
            const label = type ? providerTypeLabel(type) : customName || "—";
            if (!label) return "—";
            return (
              <Tooltip title={customName && customName !== label ? customName : undefined}>
                <span>{label}</span>
              </Tooltip>
            );
          },
        },
        { title: tr("account"), dataIndex: "username", render: (v) => String(v || "—") },
        {
          title: tr("externalAccount"),
          dataIndex: "externalUserId",
          render: (v) => String(v || "—"),
        },
        {
          title: tr("result"),
          key: "result",
          render: (_, row) => {
            const success = row.success === true || row.success === "true";
            const rawReason = String(row.failureReason ?? "").trim();
            const reason = REASON_KEYS[rawReason]
              ? tr(REASON_KEYS[rawReason])
              : rawReason;
            return (
              <Space size={8}>
                <Tag color={success ? "success" : "error"}>
                  {success ? t("common.success") : t("common.failed")}
                </Tag>
                {!success && reason ? (
                  <Tooltip title={reason} trigger={["hover", "focus"]}>
                    <span
                      aria-label={`${t("system.security.failureReason")}: ${reason}`}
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
        { title: tr("ipAddress"), dataIndex: "ip", render: (v) => String(v || "—") },
        { title: tr("ipLocation"), dataIndex: "location", render: (v) => String(v || "—") },
        {
          title: tr("device"),
          key: "device",
          // Same UA parsing as 登录日志: device_name is usually empty, the
          // human-readable model (Pixel 10 / iPhone / PC …) comes from userAgent.
          render: (_, row) => sessionDevice(row),
        },
        {
          title: tr("time"),
          dataIndex: "createdAt",
          // The timestamp must stay fully readable by default instead of
          // being clipped by the table's default column width.
          width: 180,
          ellipsis: false,
        },
      ]}
    />
  );
}
