import { Switch, Tooltip } from "antd";
import type { SwitchProps } from "antd";
import { CircleHelp } from "lucide-react";
import { useTranslation } from "react-i18next";

export type SwitchSettingRowProps = Omit<
  SwitchProps,
  "checkedChildren" | "unCheckedChildren"
> & {
  checked?: boolean;
  descriptionOff: string;
  descriptionOn: string;
  title: string;
  /** Help content shown on hover of the icon beside the title. */
  tooltip?: string;
  /**
   * antd 6's SwitchProps no longer declares the aria-* pass-through props, but
   * the attribute still reaches the DOM. Declaring it here keeps
   * `rest["aria-label"]` typed instead of indexing an object with no such key.
   */
  "aria-label"?: string;
};

/** Boolean setting row: title, state badge, summary line, and a plain switch. */
export function SwitchSettingRow({
  checked,
  descriptionOff,
  descriptionOn,
  disabled,
  loading,
  onChange,
  title,
  tooltip,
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
            {tooltip && (
              <Tooltip title={tooltip}>
                <span aria-label={tooltip} className="switch-setting-tip">
                  <CircleHelp aria-hidden size={12} strokeWidth={1.75} />
                </span>
              </Tooltip>
            )}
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
