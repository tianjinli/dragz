import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  Button,
  Card,
  Input,
  InputNumber,
  Popover,
  Tooltip,
  Typography,
  message,
} from "antd";
import dayjs from "dayjs";
import { CalendarClock, Save } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  listTenantConfigsApi,
  updateTenantConfigApi,
  type TenantConfigRecord,
} from "@/api/system";
import { FormFieldHintDisclosure } from "@/components/FormItemLabel";
import {
  configNumberBounds,
  isConfigFieldRequired,
  validateConfigFieldValue,
} from "@/utils/config-form-validation";
import { ListPagePanel } from "@/components/ListPagePanel";
import { Page } from "@/components/Page";
import { useSystemConfigStore } from "@/stores/system-config";
import { hasAccessByCodes } from "@/stores/access";

/** Display groups on 租户设置, in render order. Footer identity is split out
 * of the backend `basic` group for the UI only; the remaining basic fields
 * render last as 其他设置. Backend config_group stays unchanged. */
const TENANT_CONFIG_GROUPS = ["footer", "notice", "basic"] as const;

const GROUP_LABELS: Record<string, string> = {
  basic: "system.settings.config.groups.basic",
  footer: "system.settings.config.groups.footer",
  notice: "system.settings.config.groups.notice",
};

const FOOTER_CONFIG_KEYS = new Set([
  "system.companyName",
  "system.companySiteLink",
  "system.copyright",
  "system.icp",
  "system.icpLink",
]);

function configGroupOf(row: TenantConfigRecord) {
  return FOOTER_CONFIG_KEYS.has(row.key) ? "footer" : row.group;
}

const CONFIG_UNITS: Record<string, string> = {
  "notice.revokeWindowMinutes": "system.settings.config.units.minutes",
};

/** Always-visible help shown under tenant config controls (not tip icons). */
const CONFIG_FIELD_EXTRAS: Record<string, string> = {
  "notice.revokeWindowMinutes":
    "system.settings.config.fieldExtras.revokeWindowMinutes",
  "system.dateTimeFormat": "system.settings.config.fieldExtras.dateTimeFormat",
  "system.copyright": "system.settings.config.placeholders.copyright",
  "system.icpLink": "system.settings.config.placeholders.icpLink",
};

const CONFIG_KEY_ORDER = [
  "system.dateTimeFormat",
  "system.companyName",
  "system.companySiteLink",
  "system.icp",
  "system.icpLink",
  // Copyright stays at the bottom of the 版权设置 section.
  "system.copyright",
  "notice.revokeWindowMinutes",
] as const;

const DATE_TIME_FORMAT_PRESETS = [
  "YYYY-MM-DD HH:mm:ss",
  "YYYY/MM/DD HH:mm:ss",
  "YYYY-MM-DD HH:mm",
  "YYYY/MM/DD HH:mm",
  "DD/MM/YYYY HH:mm:ss",
  "MM/DD/YYYY HH:mm:ss",
  "YYYY-MM-DD HH:mm:ss Z",
  "YYYY/MM/DD HH:mm:ss Z",
] as const;

const CONFIG_NO_HELP_KEYS = new Set([
  "system.companyName",
  "system.companySiteLink",
  "system.copyright",
  "system.icp",
  "system.icpLink",
  "notice.revokeWindowMinutes",
  "system.dateTimeFormat",
]);

const CONFIG_NO_REQUIRED_KEYS = new Set([
  "system.dateTimeFormat",
  "system.copyright",
  "system.companyName",
  "system.companySiteLink",
  "system.icp",
  "system.icpLink",
  "notice.revokeWindowMinutes",
]);

const CHINESE_ONLY_CONFIG_KEYS = new Set(["system.icp", "system.icpLink"]);

function isChineseUiLocale(language: string) {
  return language === "zh-CN" || language.startsWith("zh");
}

function sortConfigRows(rows: TenantConfigRecord[]) {
  const rank = new Map(CONFIG_KEY_ORDER.map((key, index) => [key, index]));
  return [...rows].sort((left, right) => {
    const leftRank = rank.get(left.key as (typeof CONFIG_KEY_ORDER)[number]);
    const rightRank = rank.get(right.key as (typeof CONFIG_KEY_ORDER)[number]);
    if (leftRank != null && rightRank != null) return leftRank - rightRank;
    if (leftRank != null) return -1;
    if (rightRank != null) return 1;
    return left.key.localeCompare(right.key);
  });
}

function TenantConfigField({
  row,
  value,
  onChange,
  disabled,
  error,
}: {
  row: TenantConfigRecord;
  value: string;
  onChange: (next: string) => void;
  disabled?: boolean;
  error?: string;
}) {
  const { t } = useTranslation();
  const [formatPresetsOpen, setFormatPresetsOpen] = useState(false);
  const key = row.key;
  const label = row.name || key;
  const hint = CONFIG_NO_HELP_KEYS.has(key) ? "" : row.remark || "";
  const inputId = `tenant-config-${key}`;
  const unit = CONFIG_UNITS[key];
  const configExtraKey = CONFIG_FIELD_EXTRAS[key];
  const fieldExtra = configExtraKey ? t(configExtraKey) : undefined;
  const controlStatus = error ? ("error" as const) : undefined;

  let control: ReactNode;
  if (row.valueType === "number") {
    const bounds = configNumberBounds(key);
    control = (
      <InputNumber
        aria-label={label}
        disabled={disabled}
        id={inputId}
        max={bounds.max}
        min={bounds.min}
        precision={0}
        status={controlStatus}
        style={{ width: "100%" }}
        suffix={unit ? t(unit) : undefined}
        value={value === "" ? null : Number(value)}
        onChange={(next) => onChange(next == null ? "" : String(next))}
      />
    );
  } else if (key === "system.dateTimeFormat") {
    const sample = dayjs();
    control = (
      <Input
        aria-label={label}
        disabled={disabled}
        id={inputId}
        status={controlStatus}
        suffix={
          <Popover
            content={
              <div className="config-format-presets">
                {DATE_TIME_FORMAT_PRESETS.map((preset) => (
                  <Button
                    key={preset}
                    block
                    className="config-format-preset"
                    type="text"
                    onClick={() => {
                      onChange(preset);
                      setFormatPresetsOpen(false);
                    }}
                  >
                    <Typography.Text code>{preset}</Typography.Text>
                    <span className="config-format-preset-sample">{sample.format(preset)}</span>
                  </Button>
                ))}
              </div>
            }
            open={formatPresetsOpen}
            placement="bottomRight"
            title={t("system.settings.config.dateTimeFormatPresets")}
            trigger="click"
            onOpenChange={setFormatPresetsOpen}
          >
            <button
              aria-label={t("system.settings.config.dateTimeFormatPresets")}
              className="config-affix-icon-button"
              disabled={disabled}
              type="button"
            >
              <CalendarClock size={16} />
            </button>
          </Popover>
        }
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    );
  } else {
    control = (
      <Input
        aria-label={label}
        disabled={disabled}
        id={inputId}
        status={controlStatus}
        value={value}
        onChange={(event) => onChange(event.target.value)}
      />
    );
  }

  return (
    <div className="config-form-field">
      <div className="config-form-label-wrap">
        <span className="form-label-with-hint">
          <label className="config-form-label" htmlFor={inputId}>
            {!CONFIG_NO_REQUIRED_KEYS.has(key) ? (
              <span aria-hidden className="config-form-required">
                *
              </span>
            ) : null}
            {label}
          </label>
          {hint ? <FormFieldHintDisclosure hint={hint} /> : null}
        </span>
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

/**
 * 租户设置 edits allowlisted overrides with the same form layout as 配置管理.
 * Date-time format, footer identity and the notice revoke window live here;
 * security policy stays on the platform config page and is not tenant-overridable.
 */
export function TenantConfigPage() {
  const { t, i18n } = useTranslation();
  const showIcpFields = isChineseUiLocale(i18n.language);
  const [items, setItems] = useState<TenantConfigRecord[]>([]);
  const [values, setValues] = useState<Record<string, string>>({});
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [saving, setSaving] = useState(false);
  const savedValuesRef = useRef<Record<string, string>>({});
  const canUpdate = hasAccessByCodes(["system:tenantConfig:update"]);

  const load = useCallback(async () => {
    try {
      const rows = await listTenantConfigsApi();
      const nextRows = rows ?? [];
      setItems(nextRows);
      const next = Object.fromEntries(
        nextRows.map((row) => [row.key, row.effectiveValue ?? ""]),
      );
      setValues(next);
      savedValuesRef.current = next;
    } catch {
      setItems([]);
      setValues({});
      savedValuesRef.current = {};
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const visibleItems = useMemo(
    () =>
      items.filter((row) => {
        if (!showIcpFields && CHINESE_ONLY_CONFIG_KEYS.has(row.key)) return false;
        return (TENANT_CONFIG_GROUPS as readonly string[]).includes(configGroupOf(row));
      }),
    [items, showIcpFields],
  );

  const dirtyKeys = visibleItems
    .map((row) => row.key)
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
    for (const row of visibleItems) {
      const required = isConfigFieldRequired(row.key, {
        noRequiredKeys: CONFIG_NO_REQUIRED_KEYS,
        valueType: row.valueType,
      });
      const message = validateConfigFieldValue(row.key, values[row.key] ?? "", {
        label: row.name || row.key,
        valueType: row.valueType,
        isSecret: row.isSecret,
        required,
        t,
      });
      if (message) next[row.key] = message;
    }
    return next;
  };

  const saveAll = async () => {
    if (!canUpdate || dirtyKeys.length === 0) return;
    const validationErrors = collectFieldErrors();
    if (Object.keys(validationErrors).length > 0) {
      setFieldErrors(validationErrors);
      return;
    }
    setFieldErrors({});
    setSaving(true);
    try {
      for (const key of dirtyKeys) {
        await updateTenantConfigApi(key, values[key] ?? "");
        savedValuesRef.current = { ...savedValuesRef.current, [key]: values[key] ?? "" };
      }
      void message.success(t("common.saveSuccess"));
      await Promise.all([load(), useSystemConfigStore.getState().refresh()]);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Page title={t("system.tenantConfig.title")}>
      <Card className="table-card resource-grid-card fit-list config-form-card">
        <ListPagePanel
          toolbar={{
            afterTools: canUpdate ? (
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
            ) : null,
          }}
        >
          <div className="config-form-body">
            {TENANT_CONFIG_GROUPS.map((group) => {
              const rows = sortConfigRows(
                visibleItems.filter((item) => configGroupOf(item) === group),
              );
              if (rows.length === 0) return null;
              return (
                <section className="config-form-section" id={`tenant-config-group-${group}`} key={group}>
                  <h3 className="config-form-section-title">
                    {t(GROUP_LABELS[group] ?? group)}
                  </h3>
                  <div className="config-form-grid">
                    {rows.map((row) => (
                      <TenantConfigField
                        key={row.key}
                        disabled={!canUpdate}
                        error={fieldErrors[row.key]}
                        row={row}
                        value={values[row.key] ?? ""}
                        onChange={(next) => {
                          clearFieldError(row.key);
                          setValues((current) => ({ ...current, [row.key]: next }));
                        }}
                      />
                    ))}
                  </div>
                </section>
              );
            })}
          </div>
        </ListPagePanel>
      </Card>
    </Page>
  );
}

export default TenantConfigPage;
