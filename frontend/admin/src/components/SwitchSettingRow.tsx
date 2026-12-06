import { Switch } from "antd";
import type { SwitchProps } from "antd";
import { useTranslation } from "react-i18next";
import { FormFieldHintDisclosure } from "@/components/FormItemLabel";

export type SwitchSettingRowProps = Omit<
  SwitchProps,
  "checkedChildren" | "unCheckedChildren"
> & {
  checked?: boolean;
  descriptionOff: string;
  descriptionOn: string;
  hint?: string;
  title: string;
};

/** Boolean setting row: title, state badge, summary line, and a plain switch. */
export function SwitchSettingRow({
  checked,
  descriptionOff,
  descriptionOn,
  disabled,
  hint,
  loading,
  onChange,
  title,
  ...rest
}: SwitchSettingRowProps) {
  const { t } = useTranslation();
  const on = !!checked;
  const description = on ? descriptionOn : descriptionOff;
  const badgeLabel = on ? t("common.enabled") : t("common.disabled");

  return (
    <div className="switch-setting-row">
      <div className="switch-setting-main">
        <div className="switch-setting-heading">
          <span className="switch-setting-title">
            {title}
            {hint ? (
              <span className="form-label-with-hint">
                <FormFieldHintDisclosure hint={hint} />
              </span>
            ) : null}
          </span>
          <span
            className={`switch-setting-badge${on ? " is-on" : " is-off"}`}
            aria-hidden
          >
            <span className="switch-setting-badge-dot" />
            {badgeLabel}
          </span>
        </div>
        <p className="switch-setting-description">{description}</p>
      </div>
      <Switch
        {...rest}
        aria-label={rest["aria-label"] ?? title}
        checked={on}
        disabled={disabled}
        loading={loading}
        onChange={onChange}
      />
    </div>
  );
}