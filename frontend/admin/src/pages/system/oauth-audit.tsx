import { useCallback, useEffect, useMemo, useState } from "react";
import { Space, Tag, Tooltip, theme } from "antd";
import { CircleAlert } from "lucide-react";
import { useTranslation } from "react-i18next";
import { listSocialProvidersApi } from "@/api/auth";
import { listOAuthAuditsApi } from "@/api/system";
import {
  DataTablePage,
  type DataTableQuery,
  type DataTableSelectOption,
} from "@/components/DataTablePage";
import {
  PROVIDER_TYPES,
  PROVIDER_TYPE_LABEL_KEYS,
} from "@/utils/provider-label";
import { sessionDevice } from "./online-users";

// Binding events written by the backend (store.SocialBindLogBind/Unbind) to
// sys_social_bind_log. Sign-in events live in sys_login_log; provider config
// changes live in the operation log, not on this page.
const EVENT_KEYS: Record<string, string> = {
  bind: "eventBind",
  unbind: "eventUnbind",
};

// Each event gets its own tag color so bind / unbind rows are distinguishable
// at a glance.
const EVENT_COLORS: Record<string, string> = {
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
  const { token } = theme.useToken();

  // Rows name the vendor (GitHub / 企业微信 …); the admin-chosen custom name
  // only appears in the hover tip.
  const providerTypeLabel = useCallback(
    (type: string) => {
      const key = PROVIDER_TYPE_LABEL_KEYS[type];
      return key ? t(key) : type;
    },
    [t],
  );

  // Provider types with at least one enabled social config (admin or member).
  // The config table is tiny and needs no permission, so this highlight adds
  // no cost to a 10^9-row log table. Disabled types stay selectable for audit.
  const [enabledProviders, setEnabledProviders] = useState<Set<string>>(
    () => new Set(),
  );
  useEffect(() => {
    let active = true;
    listSocialProvidersApi()
      .then((providers) => {
        if (active) {
          setEnabledProviders(
            new Set(
              providers.filter((p) => p.enabled).map((p) => p.providerType),
            ),
          );
        }
      })
      .catch(() => {
        // Highlight is decorative; keep the static list usable on failure.
      });
    return () => {
      active = false;
    };
  }, []);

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

  const eventOptions = Object.keys(EVENT_KEYS).map((value) => ({
    label: tr(EVENT_KEYS[value]),
    value,
  }));
  // Static provider catalogue: no distinct query over the log table, so a
  // 10^9-row log has no extra read cost. Enabled providers float to the top
  // (keeping PROVIDER_TYPES order within each group); disabled ones stay
  // selectable so historical bind/unbind rows remain filterable.
  const providerOptions = useMemo(() => {
    const enabled = PROVIDER_TYPES.filter((value) =>
      enabledProviders.has(value),
    );
    const disabled = PROVIDER_TYPES.filter(
      (value) => !enabledProviders.has(value),
    );
    return [...enabled, ...disabled].map((value, index) => {
      const isEnabled = enabledProviders.has(value);
      const isFirstDisabled = !isEnabled && index === enabled.length;
      return {
        label: providerTypeLabel(value),
        value,
        style: isEnabled
          ? { background: token.colorSuccessBg }
          : isFirstDisabled
            ? { borderTop: `1px solid ${token.colorBorderSecondary}` }
            : undefined,
      };
    });
  }, [enabledProviders, providerTypeLabel, token.colorSuccessBg, token.colorBorderSecondary]);

  const providerOptionRender = (option: DataTableSelectOption) => {
    const isEnabled = enabledProviders.has(String(option.value));
    return (
      <span style={{ alignItems: "center", display: "inline-flex", gap: 8 }}>
        <span
          style={{
            width: 6,
            height: 6,
            borderRadius: "50%",
            background: isEnabled ? token.colorSuccess : token.colorBorder,
            flex: "0 0 auto",
          }}
        />
        <span
          style={
            isEnabled
              ? { fontWeight: 500 }
              : { color: token.colorTextTertiary }
          }
        >
          {option.label}
        </span>
      </span>
    );
  };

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
          optionRender: providerOptionRender,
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
      ]}
    />
  );
}
