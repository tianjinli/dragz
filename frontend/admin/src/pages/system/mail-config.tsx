import { type ReactNode } from "react";
import { Tag, message } from "antd";
import { Check, PlugZap, Star, StarOff } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  setDefaultMailConfigApi,
  testMailConfigApi,
  unsetDefaultMailConfigApi,
} from "@/api/system";
import { ResourceCrudPage, isEnabled } from "@/components/ResourceCrudPage";

export function MailConfigPage({
  headerTabs,
  onChanged,
}: {
  headerTabs?: ReactNode;
  onChanged?: () => void;
} = {}) {
  const { t } = useTranslation();
  const encryptionLabels: Record<string, string> = {
    tls: t("system.settings.config.mailEncryptions.tls"),
    starttls: t("system.settings.config.mailEncryptions.starttls"),
  };

  return (
    <ResourceCrudPage
      title={t("system.settings.mail.title")}
      endpoint="/system/mail-configs"
      createCode="system:config:mail:create"
      updateCode="system:config:mail:update"
      deleteCode="system:config:mail:delete"
      headerTabs={headerTabs}
      onChanged={onChanged}
      paged={false}
      searchMode="none"
      // The default account must stay enabled and cannot be deleted; disable
      // both controls up front instead of letting the API reject the click.
      deleteDisabled={(row) => row.isDefault === true}
      statusSwitchDisabled={(row) => row.isDefault === true}
      defaultValues={{
        name: "",
        smtpHost: "",
        smtpPort: 465,
        encryption: "tls",
        username: "",
        password: "",
        senderName: "",
        senderEmail: "",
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
          title: t("system.settings.mail.host"),
          dataIndex: "smtpHost",
          width: 240,
          align: "center",
          render: (value, record) => {
            const host = String(value || "");
            if (!host) return "—";
            return `${host}:${record.smtpPort ?? 465}`;
          },
        },
        {
          title: t("system.settings.mail.encryption"),
          dataIndex: "encryption",
          width: 110,
          align: "center",
          render: (value) => {
            const key = String(value || "");
            const label = encryptionLabels[key] ?? key;
            if (!label) return "—";
            return (
              <Tag color={key === "starttls" ? "geekblue" : "blue"}>
                {label}
              </Tag>
            );
          },
        },
        {
          title: t("system.settings.mail.username"),
          dataIndex: "username",
          width: 200,
          align: "center",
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
        { key: "name", label: t("system.settings.mail.name"), required: true },
        {
          key: "smtpHost",
          label: t("system.settings.mail.host"),
          required: true,
        },
        {
          key: "smtpPort",
          label: t("system.settings.mail.port"),
          type: "number",
          required: true,
        },
        {
          key: "encryption",
          label: t("system.settings.mail.encryption"),
          type: "select",
          required: true,
          options: [
            {
              label: encryptionLabels.tls,
              value: "tls",
            },
            {
              label: encryptionLabels.starttls,
              value: "starttls",
            },
          ],
        },
        {
          key: "username",
          label: t("system.settings.mail.username"),
          required: true,
        },
        {
          key: "password",
          label: t("system.settings.mail.password"),
          type: "password",
        },
        {
          key: "senderName",
          label: t("system.settings.mail.senderName"),
        },
        {
          key: "senderEmail",
          label: t("system.settings.mail.senderEmail"),
          // Optional, but invalid input must still be rejected.
          rules: [{ type: "email", message: t("validation.email") }],
        },
        {
          key: "isDefault",
          label: t("system.settings.mail.setDefault"),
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
          label: t("system.settings.mail.setDefault"),
          hidden: (row) => row.isDefault === true,
          disabled: (row) => !isEnabled(row.enabled),
          onClick: async (row) => {
            await setDefaultMailConfigApi(Number(row.id));
          },
        },
        {
          icon: <StarOff size={16} />,
          label: t("system.settings.mail.unsetDefault"),
          // Zero defaults is a valid state; mail-only actions simply stop
          // sending until an account is promoted again.
          hidden: (row) => row.isDefault !== true,
          onClick: async (row) => {
            await unsetDefaultMailConfigApi(Number(row.id));
          },
        },
        {
          icon: <PlugZap size={16} />,
          label: t("system.settings.mail.testSend"),
          reload: false,
          disabled: (row) => !isEnabled(row.enabled),
          onClick: async (row) => {
            await testMailConfigApi(Number(row.id));
            void message.success(t("system.settings.mail.testSuccess"));
          },
        },
      ]}
    />
  );
}
