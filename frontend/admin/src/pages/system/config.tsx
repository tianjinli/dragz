import { ListPagePanel } from "@/components/ListPagePanel";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import {
  Button,
  Card,
  Input,
  InputNumber,
  Segmented,
  Select,
  Spin,
  Tabs,
  Tooltip,
  message,
} from "antd";
import { Save, Send } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  getMailStatusApi,
  listConfigsApi,
  sendTestMailApi,
  updateConfigApi,
  type ResourceRecord,
} from "@/api/system";
import { Page } from "@/components/Page";
import {
  configNumberBounds,
  isConfigFieldRequired,
  validateConfigFieldValue,
} from "@/utils/config-form-validation";
import { SwitchSettingRow } from "@/components/SwitchSettingRow";
import { StorageConfigPage } from "./storage-config";
import { MailConfigPage } from "./mail-config";
import { MailTemplatePage } from "./mail-template";
import { MAIL_GUARD_STATE_KEY, takeMailGuardResume } from "@/hooks/useMailGuard";

/** Config groups shown under each 配置管理 tab.
 * Basic site identity lives on 租户设置; security policy stays platform-only. */
const CONFIG_TAB_GROUPS = {
  website: ["security"],
} as const;

const CONFIG_GROUP_LABELS: Record<string, string> = {
  security: "system.settings.config.groups.security",
  mail: "system.settings.config.groups.mail",
};

/** Unit suffix after numeric inputs, matching the settings form mock. */
const CONFIG_UNITS: Record<string, string> = {
  "security.login.maxAttempts": "system.settings.config.units.times",
  "security.login.lockMinutes": "system.settings.config.units.minutes",
  "security.password.minLength": "system.settings.config.units.chars",
  "security.inviteTtlHours": "system.settings.config.units.hours",
};

/** Config keys rendered as a read-only Select (fixed enum, no free-text input). */
const CONFIG_SELECT_OPTIONS: Record<string, { labelKey: string; value: string }[]> = {
  // 0 = off; 1/2/3 = the three captcha styles.
  "security.captcha.type": [
    { labelKey: "system.settings.config.captchaTypes.off", value: "0" },
    { labelKey: "system.settings.config.captchaTypes.slide", value: "1" },
    { labelKey: "system.settings.config.captchaTypes.click", value: "2" },
    { labelKey: "system.settings.config.captchaTypes.rotate", value: "3" },
  ],
};

/** Config keys rendered as a segmented control (value is a fixed enum). */
const CONFIG_SEGMENTED_OPTIONS: Record<string, { labelKey: string; value: string }[]> = {
  // Matches platform/mailer: implicit TLS or STARTTLS upgrade. The port is
  // derived from this choice (465 / 587) when the operator switches.
  "mail.smtp.encryption": [
    { labelKey: "system.settings.config.mailEncryptions.tls", value: "tls" },
    { labelKey: "system.settings.config.mailEncryptions.starttls", value: "starttls" },
  ],
};

/** Short always-visible examples shown under config controls (not placeholders). */
const CONFIG_FIELD_EXTRAS: Record<string, string> = {
  "security.inviteTtlHours": "system.settings.config.fieldExtras.inviteTtlHours",
  "mail.smtp.host": "system.settings.config.mailPlaceholders.host",
  "mail.smtp.username": "system.settings.config.mailPlaceholders.username",
  "mail.smtp.password": "system.settings.config.mailPlaceholders.password",
  "mail.smtp.testTo": "system.settings.config.mailPlaceholders.testTo",
};

/** Preferred field order for platform-owned security and mail keys. */
const CONFIG_KEY_ORDER = [
  "security.captcha.type",
  "security.password.minLength",
  "security.login.maxAttempts",
  "security.login.lockMinutes",
  "security.inviteTtlHours",
  "mail.smtp.encryption",
  "mail.smtp.host",
  "mail.smtp.port",
  "mail.smtp.username",
  "mail.smtp.password",
  "mail.smtp.testTo",
] as const;

/** Config keys retired from the settings form; kept out of the UI even if a
 * legacy row still exists in an older database. */
const HIDDEN_CONFIG_KEYS = new Set([
  "security.captcha.enabled",
  "system.name",
  // Mail is enabled by a complete host + SMTP account; the old on/off switch,
  // invite-link origin and hand-entered sender fields are no longer exposed.
  // Basic site identity is edited on 租户设置.
  "mail.smtp.enabled",
  "mail.invite.baseUrl",
  "mail.smtp.from",
  "mail.smtp.fromName",
  "system.dateTimeFormat",
  "system.copyright",
  "system.companyName",
  "system.companySiteLink",
  "system.icp",
  "system.icpLink",
]);

/** Optional fields that do not carry the required asterisk. */
const CONFIG_NO_REQUIRED_KEYS = new Set<string>();

function sortConfigRows(rows: ResourceRecord[]) {
  const rank = new Map(CONFIG_KEY_ORDER.map((key, index) => [key, index]));
  return [...rows].sort((left, right) => {
    const leftKey = String(left.key ?? left.configKey ?? "");
    const rightKey = String(right.key ?? right.configKey ?? "");
    const leftRank = rank.get(leftKey as (typeof CONFIG_KEY_ORDER)[number]);
    const rightRank = rank.get(rightKey as (typeof CONFIG_KEY_ORDER)[number]);
    if (leftRank != null && rightRank != null) return leftRank - rightRank;
    if (leftRank != null) return -1;
    if (rightRank != null) return 1;
    return leftKey.localeCompare(rightKey);
  });
}

function configValue(row: ResourceRecord) {
  return String(row.value ?? row.configValue ?? "");
}

function configType(row: ResourceRecord) {
  return String(row.valueType ?? row.type ?? "string");
}

function isSecretConfig(row: ResourceRecord) {
  return (
    row.isSecret === true ||
    row.isSecret === 1 ||
    row.is_secret === true ||
    row.is_secret === 1 ||
    row.sensitive === true ||
    row.sensitive === 1
  );
}

function parseBooleanConfigValue(value: string) {
  return value === "true" || value === "1";
}

function ConfigField({
  row,
  value,
  formValues,
  onChange,
  onChangeKey,
  error,
}: {
  row: ResourceRecord;
  value: string;
  formValues: Record<string, string>;
  onChange: (next: string) => void;
  onChangeKey?: (key: string, next: string) => void;
  error?: string;
}) {
  const { t } = useTranslation();
  const [testingMail, setTestingMail] = useState(false);
  const key = String(row.key);
  const label = String(row.name || key);
  const inputId = `config-${key}`;
  const type = configType(row);
  const unit = CONFIG_UNITS[key];
  const configExtraKey = CONFIG_FIELD_EXTRAS[key];
  const configExtraValues = { year: new Date().getFullYear() };
  const fieldExtra = configExtraKey
    ? t(configExtraKey, configExtraValues)
    : undefined;
  const selectOptions = CONFIG_SELECT_OPTIONS[key];
  const segmentedOptions = CONFIG_SEGMENTED_OPTIONS[key];
  const controlStatus = error ? ("error" as const) : undefined;

  const sendTestMail = async () => {
    const to = value.trim();
    if (!to) return;
    setTestingMail(true);
    try {
      await sendTestMailApi({
        to,
        host: formValues["mail.smtp.host"] ?? "",
        port: formValues["mail.smtp.port"] ?? "",
        encryption: formValues["mail.smtp.encryption"] ?? "",
        username: formValues["mail.smtp.username"] ?? "",
        password: formValues["mail.smtp.password"] ?? "",
      });
      void message.success(t("system.settings.config.mailTestSent"));
    } catch {
      /* interceptor surfaces the localized backend error */
    } finally {
      setTestingMail(false);
    }
  };

  let control: ReactNode;
  if (type === "boolean") {
    control = (
      <SwitchSettingRow
        aria-label={label}
        checked={parseBooleanConfigValue(value)}
        descriptionOff={t("crud.switchDisabledSummary")}
        descriptionOn={t("crud.switchEnabledSummary")}
        id={inputId}
        title={label}
        onChange={(checked) => onChange(String(checked))}
      />
    );
  } else if (selectOptions) {
    // Read-only enum: a plain Select (no showSearch, no mode="tags") so the
    // value can only be picked from the fixed list, never typed in.
    control = (
      <Select
        aria-label={label}
        className="full-width"
        id={inputId}
        status={controlStatus}
        options={selectOptions.map((option) => ({
          value: option.value,
          label: t(option.labelKey),
        }))}
        value={value || selectOptions[0]?.value}
        onChange={(next) => onChange(String(next))}
      />
    );
  } else if (segmentedOptions) {
    // Segmented wins over the generic number input: a fixed enum stored as a
    // non-numeric value (e.g. SMTP encryption) is edited as a small choice set.
    control = (
      <Segmented
        aria-label={label}
        className="config-form-segmented"
        id={inputId}
        options={segmentedOptions.map((option) => ({
          value: option.value,
          label: t(option.labelKey),
        }))}
        value={value || segmentedOptions[0]?.value}
        onChange={(next) => {
          const choice = String(next);
          onChange(choice);
          // Encryption and port are one decision: TLS is implicit on 465,
          // STARTTLS upgrades on 587.
          if (key === "mail.smtp.encryption") {
            onChangeKey?.("mail.smtp.port", choice === "starttls" ? "587" : "465");
          }
        }}
      />
    );
  } else if (type === "number") {
    const numberBounds = configNumberBounds(key);
    control = (
      <InputNumber
        suffix={unit ? t(unit) : undefined}
        aria-label={label}
        id={inputId}
        max={numberBounds.max}
        min={numberBounds.min}
        status={controlStatus}
        precision={0}
        style={{ width: "100%" }}
        value={value === "" ? null : Number(value)}
        onChange={(next) => onChange(next == null ? "" : String(next))}
      />
    );
  } else if (key === "mail.smtp.testTo") {
    control = (
      <Input
        aria-label={label}
        id={inputId}
        status={controlStatus}
        suffix={
          <Tooltip title={t("system.settings.config.mailTestSend")}>
            <button
              aria-label={t("system.settings.config.mailTestSend")}
              className="config-affix-icon-button"
              disabled={!value.trim() || testingMail}
              type="button"
              onClick={() => void sendTestMail()}
            >
              {testingMail ? <Spin size="small" /> : <Send size={16} />}
            </button>
          </Tooltip>
        }
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    );
  } else if (isSecretConfig(row)) {
    control = (
      <Input.Password
        aria-label={label}
        id={inputId}
        status={controlStatus}
        value={value}
        visibilityToggle={value !== ""}
        onChange={(event) => onChange(event.target.value)}
      />
    );
  } else {
    control = (
      <Input
        aria-label={label}
        id={inputId}
        status={controlStatus}
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    );
  }
  if (type === "boolean") {
    return (
      <div className="config-form-field config-form-field--wide config-form-field--switch">
        <div className="config-form-control">
          {control}
          {fieldExtra ? (
            <div className="config-form-extra">{fieldExtra}</div>
          ) : null}
          {error ? (
            <div className="config-form-error" role="alert">
              {error}
            </div>
          ) : null}
        </div>
      </div>
    );
  }

  return (
    <div
      className={`config-form-field${key === "mail.smtp.encryption" ? " config-form-field--wide" : ""}`}
    >
      <div className="config-form-label-wrap">
        <label className="config-form-label" htmlFor={inputId}>
          {key !== "mail.smtp.testTo" && !CONFIG_NO_REQUIRED_KEYS.has(key) ? (
            <span aria-hidden className="config-form-required">*</span>
          ) : null}
          {label}
        </label>
      </div>
      <div className="config-form-control">
        {control}
        {fieldExtra ? (
          <div className="config-form-extra">{fieldExtra}</div>
        ) : null}
        {error ? (
          <div className="config-form-error" role="alert">
            {error}
          </div>
        ) : null}
      </div>
    </div>
  );
}

function ConfigFormPanel({
  groups,
  headerTabs,
}: {
  groups: readonly string[];
  headerTabs?: ReactNode;
}) {
  const { t, i18n } = useTranslation();
  const [items, setItems] = useState<ResourceRecord[]>([]);
  const [values, setValues] = useState<Record<string, string>>({});
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [saving, setSaving] = useState(false);
  const savedValuesRef = useRef<Record<string, string>>({});
  const groupSet = useRef(new Set(groups));
  groupSet.current = new Set(groups);
  const load = useCallback(async () => {
    // One round-trip for every group the tab owns; empty group would return
    // every config including ones that belong to other tabs.
    const batches = await Promise.all(groups.map((group) => listConfigsApi(group)));
    const data = batches.flat().filter((item) => groupSet.current.has(String(item.group)));
    setItems(data);
    const next = Object.fromEntries(
      data.map((item) => [String(item.key), configValue(item)]),
    );
    setValues(next);
    savedValuesRef.current = next;
  }, [groups]);
  useEffect(() => {
    void load();
  }, [load]);
  const dirtyKeys = items
    .map((item) => String(item.key))
    .filter((key) => (savedValuesRef.current[key] ?? "") !== (values[key] ?? ""));
  const clearFieldError = (key: string) => {
    setFieldErrors((current) => {
      if (!current[key]) return current;
      const next = { ...current };
      delete next[key];
      return next;
    });
  };

  const collectFieldErrors = () => {
    const next: Record<string, string> = {};
    for (const row of items) {
      const key = String(row.key ?? row.configKey);
      if (HIDDEN_CONFIG_KEYS.has(key)) continue;
      if (!groupSet.current.has(String(row.group))) continue;
      const required = isConfigFieldRequired(key, {
        noRequiredKeys: CONFIG_NO_REQUIRED_KEYS,
        valueType: configType(row),
      });
      const message = validateConfigFieldValue(key, values[key] ?? "", {
        label: String(row.name || key),
        valueType: configType(row),
        isSecret: isSecretConfig(row),
        required,
        t,
      });
      if (message) next[key] = message;
    }
    return next;
  };

  const saveAll = async () => {
    if (dirtyKeys.length === 0) return;
    const validationErrors = collectFieldErrors();
    if (Object.keys(validationErrors).length > 0) {
      setFieldErrors(validationErrors);
      return;
    }
    setFieldErrors({});
    setSaving(true);
    try {
      for (const key of dirtyKeys) {
        const value = values[key] ?? "";
        await updateConfigApi(key, value);
        savedValuesRef.current = { ...savedValuesRef.current, [key]: value };
      }
      const { useSystemConfigStore } = await import("@/stores/system-config");
      void useSystemConfigStore.getState().refresh();
      void message.success(i18n.t("common.saveSuccess"));
    } finally {
      setSaving(false);
    }
  };
  return (
    <Card className="table-card resource-grid-card fit-list config-form-card">
      <ListPagePanel
        headerTabs={headerTabs}
        toolbar={{
          afterTools: (
            <Tooltip title={t("common.save")}>
              <Button
                aria-label={t("common.save")}
                disabled={dirtyKeys.length === 0}
                icon={<Save size={15} />}
                loading={saving}
                type="text"
                onClick={() => void saveAll()}
              />
            </Tooltip>
          ),
        }}
      >
        <div className="config-form-body">
          {groups.map((group) => {
            const rows = items.filter((item) => {
              const key = String(item.key ?? item.configKey);
              if (String(item.group) !== group) return false;
              if (HIDDEN_CONFIG_KEYS.has(key)) return false;
              return true;
            });
            if (rows.length === 0) return null;
            return (
              <section className="config-form-section" id={`config-group-${group}`} key={group}>
                <h3 className="config-form-section-title">
                  {t(CONFIG_GROUP_LABELS[group] ?? group)}
                </h3>
                <div className="config-form-grid">
                  {sortConfigRows(rows).map((row) => {
                    const key = String(row.key);
                    return (
                      <ConfigField
                        key={key}
                        error={fieldErrors[key]}
                        onChange={(next) => {
                          clearFieldError(key);
                          setValues((current) => ({ ...current, [key]: next }));
                        }}
                        onChangeKey={(otherKey, next) => {
                          clearFieldError(otherKey);
                          setValues((current) => ({ ...current, [otherKey]: next }));
                        }}
                        row={row}
                        value={values[key] ?? ""}
                        formValues={values}
                      />
                    );
                  })}
                </div>
              </section>
            );
          })}
        </div>
      </ListPagePanel>
    </Card>
  );
}

type ConfigTab = "website" | "mail" | "mail-template" | "storage";

function parseConfigTab(value: string | null): ConfigTab {
  return value === "mail" || value === "mail-template" || value === "storage"
    ? value
    : "website";
}

export function ConfigPage() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const [activeTab, setActiveTabState] = useState<ConfigTab>(() =>
    parseConfigTab(searchParams.get("tab")),
  );
  // `searchParams` reflects the current location even when this page is reused
  // from the keep-alive cache, so sync the active tab from it instead of only
  // initializing on mount.
  useEffect(() => {
    setActiveTabState(parseConfigTab(searchParams.get("tab")));
  }, [searchParams]);
  // After any mail write (create / set default / unset default / enable), probe
  // the real mail status. Resume only once mail is actually usable — clearing
  // the default leaves it unusable, so the operator stays on this page.
  const handleMailChanged = useCallback(() => {
    const resume = takeMailGuardResume();
    if (!resume) return;
    void Promise.resolve(getMailStatusApi())
      .then((status) => {
        if (status?.configured !== true) return;
        navigate(resume.from, { state: { [MAIL_GUARD_STATE_KEY]: resume.action } });
      })
      .catch(() => undefined);
  }, [navigate]);
  const setActiveTab = useCallback(
    (key: ConfigTab) => {
      setActiveTabState(key);
      const next = new URLSearchParams(searchParams);
      if (key === "website") next.delete("tab");
      else next.set("tab", key);
      setSearchParams(next, { replace: true });
    },
    [searchParams, setSearchParams],
  );
  // Group switch sits flush atop the settings card.
  const groupTabs = (
    <Tabs
      activeKey={activeTab}
      items={[
        { key: "website", label: t("system.settings.config.tabs.website") },
        { key: "mail", label: t("system.settings.config.tabs.mail") },
        {
          key: "mail-template",
          label: t("system.settings.config.tabs.mailTemplate"),
        },
        { key: "storage", label: t("system.settings.config.tabs.storage") },
      ]}
      onChange={(key) => setActiveTab(key as ConfigTab)}
      size="small"
      tabBarStyle={{ marginBottom: 0 }}
    />
  );
  return (
    <Page title={t("system.settings.config.title")}>
      {activeTab === "website" ? (
        <ConfigFormPanel groups={CONFIG_TAB_GROUPS.website} headerTabs={groupTabs} />
      ) : null}
      {activeTab === "mail" ? (
        <MailConfigPage headerTabs={groupTabs} onChanged={handleMailChanged} />
      ) : null}
      {activeTab === "mail-template" ? (
        <MailTemplatePage headerTabs={groupTabs} />
      ) : null}
      {activeTab === "storage" ? <StorageConfigPage headerTabs={groupTabs} /> : null}
    </Page>
  );
}
