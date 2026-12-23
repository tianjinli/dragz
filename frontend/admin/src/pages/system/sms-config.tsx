import { type ReactNode } from "react";
import { Tag } from "antd";
import { Check, Star, StarOff } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  setDefaultSmsConfigApi,
  unsetDefaultSmsConfigApi,
} from "@/api/system";
import { ResourceCrudPage, isEnabled } from "@/components/ResourceCrudPage";

/** SMS gateways are platform-global and support several providers at once.
 * The provider-side template id is NOT configured here: it belongs to the
 * scene (短信模板 tab, sys_sms_template.provider_template_id), which also
 * carries the per-scene override the sender prefers over any legacy gateway
 * templateId still stored in sys_sms_config. */
export function SmsConfigPage({
  headerTabs,
}: {
  headerTabs?: ReactNode;
} = {}) {
  const { t } = useTranslation();
  const providerLabels: Record<string, string> = {
    aliyun: t("system.settings.sms.providers.aliyun"),
    tencent: t("system.settings.sms.providers.tencent"),
    custom: t("system.settings.sms.providers.custom"),
  };

  return (
    <ResourceCrudPage
      title={t("system.settings.sms.title")}
      endpoint="/system/sms-configs"
      createCode="system:config:sms:create"
      updateCode="system:config:sms:update"
      deleteCode="system:config:sms:delete"
      headerTabs={headerTabs}
      paged={false}
      searchMode="none"
      // The default gateway must stay enabled and cannot be deleted.
      deleteDisabled={(row) => row.isDefault === true}
      statusSwitchDisabled={(row) => row.isDefault === true}
      defaultValues={{
        name: "",
        provider: "aliyun",
        signName: "",
        accessKey: "",
        secretKey: "",
        region: "",
        appId: "",
        endpoint: "",
        isDefault: false,
        enabled: true,
      }}
      columns={[
        {
          title: t("common.name"),
          dataIndex: "name",
          width: 160,
          align: "center",
        },
        {
          title: t("system.settings.sms.provider"),
          dataIndex: "provider",
          width: 120,
          align: "center",
          render: (value) => {
            const key = String(value || "");
            const label = providerLabels[key] ?? key;
            if (!label) return "—";
            return (
              <Tag color={key === "aliyun" ? "orange" : key === "tencent" ? "blue" : "default"}>
                {label}
              </Tag>
            );
          },
        },
        {
          title: t("system.settings.sms.signName"),
          dataIndex: "signName",
          width: 140,
          align: "center",
        },
        {
          title: t("system.settings.sms.accessKey"),
          dataIndex: "accessKey",
          width: 160,
        },
        {
          title: t("system.settings.common.default"),
          dataIndex: "isDefault",
          width: 100,
          align: "center",
          render: (value) =>
            value === true ? (
              <span
                aria-label={t("system.settings.common.default")}
                className="default-mark"
                role="img"
              >
                <Check size={16} />
              </span>
            ) : null,
        },
        { title: t("common.status"), dataIndex: "enabled", width: 100, align: "center" },
      ]}
      fields={[
        { key: "name", label: t("system.settings.sms.name"), required: true },
        {
          key: "provider",
          label: t("system.settings.sms.provider"),
          type: "select",
          required: true,
          options: [
            { label: providerLabels.aliyun, value: "aliyun" },
            { label: providerLabels.tencent, value: "tencent" },
            { label: providerLabels.custom, value: "custom" },
          ],
        },
        {
          key: "signName",
          label: t("system.settings.sms.signName"),
          required: true,
        },
        {
          key: "accessKey",
          label: t("system.settings.sms.accessKey"),
          required: true,
        },
        {
          key: "secretKey",
          label: t("system.settings.sms.secretKey"),
          type: "password",
          required: true,
        },
        {
          key: "region",
          label: t("system.settings.sms.region"),
          dependencies: ["provider"],
          visibleWhen: (getFieldValue) => getFieldValue("provider") !== "custom",
          extra: t("system.settings.sms.regionHint"),
        },
        {
          key: "appId",
          label: t("system.settings.sms.appId"),
          required: true,
          dependencies: ["provider"],
          visibleWhen: (getFieldValue) => getFieldValue("provider") === "tencent",
          extra: t("system.settings.sms.appIdHint"),
        },
        {
          key: "endpoint",
          label: t("system.settings.sms.endpoint"),
          required: true,
          dependencies: ["provider"],
          visibleWhen: (getFieldValue) => getFieldValue("provider") === "custom",
          extra: t("system.settings.sms.endpointHint"),
        },
        {
          key: "isDefault",
          label: t("system.settings.sms.setDefault"),
          listOnly: true,
          type: "switch",
        },
        {
          key: "enabled",
          label: t("common.status"),
          listOnly: true,
          type: "switch",
        },
      ]}
      rowActions={[
        {
          icon: <Star size={16} />,
          label: t("system.settings.sms.setDefault"),
          hidden: (row) => row.isDefault === true,
          disabled: (row) => !isEnabled(row.enabled),
          onClick: async (row) => {
            await setDefaultSmsConfigApi(Number(row.id));
          },
        },
        {
          icon: <StarOff size={16} />,
          label: t("system.settings.sms.unsetDefault"),
          hidden: (row) => row.isDefault !== true,
          onClick: async (row) => {
            await unsetDefaultSmsConfigApi(Number(row.id));
          },
        },
      ]}
    />
  );
}
