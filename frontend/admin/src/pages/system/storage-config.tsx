import { type ReactNode } from "react";
import { Tag, message } from "antd";
import { Check, PlugZap, Star } from "lucide-react";
import { useTranslation } from "react-i18next";
import i18n from "@/i18n";
import {
  setDefaultStorageConfigApi,
  testStorageConfigApi,
} from "@/api/system";
import { ResourceCrudPage, isEnabled } from "@/components/ResourceCrudPage";

const BYTES_PER_MB = 1024 * 1024;

function bytesToMb(bytes: unknown) {
  const size = Number(bytes);
  if (!Number.isFinite(size) || size <= 0) return 0;
  return Math.max(1, Math.ceil(size / BYTES_PER_MB));
}

function requireWhenStorageType(type: "local" | "s3", label: string) {
  return ({ getFieldValue }: { getFieldValue: (name: string) => unknown }) => [
    {
      validator: async (_: unknown, value: unknown) => {
        if (getFieldValue("storageType") !== type) return;
        if (value == null || String(value).trim() === "") {
          throw new Error(
            i18n.t("system.settings.validation.required", { field: label }),
          );
        }
      },
    },
  ];
}

export function StorageConfigPage({
  headerTabs,
}: {
  headerTabs?: ReactNode;
} = {}) {
  const { t } = useTranslation();
  const storageTypeLabels: Record<string, string> = {
    local: t("system.settings.storage.local"),
    s3: "S3 / MinIO",
  };
  return (
    <ResourceCrudPage
      title={t("system.settings.storage.title")}
      endpoint="/system/storage-configs"
      createCode="system:config:storage:create"
      updateCode="system:config:storage:update"
      deleteCode="system:config:storage:delete"
      headerTabs={headerTabs}
      paged={false}
      searchMode="none"
      // Same guard as mail configs: the default storage stays enabled and
      // cannot be deleted, so both controls are disabled in the list.
      deleteDisabled={(row) => row.isDefault === true}
      statusSwitchDisabled={(row) => row.isDefault === true}
      mapRecordValues={(values) => ({
        ...values,
        maxFileSize: bytesToMb(values.maxFileSize),
      })}
      mapSubmitValues={(values) => ({
        ...values,
        maxFileSize: Number(values.maxFileSize || 0) * BYTES_PER_MB,
      })}
      defaultValues={{
        storageType: "local",
        endpoint: "",
        bucket: "",
        region: "",
        basePath: "./data/uploads",
        publicBaseUrl: "",
        useHttps: true,
        pathStyle: true,
        privateAccess: true,
        maxFileSize: 100,
        allowedExtensions: "",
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
          title: t("common.type"),
          dataIndex: "storageType",
          width: 120,
          align: "center",
          render: (value) => {
            const type = String(value || "");
            const label = storageTypeLabels[type] || type || "—";
            return <Tag color={type === "s3" ? "geekblue" : "green"}>{label}</Tag>;
          },
        },
        {
          title: t("system.settings.storage.target"),
          dataIndex: "endpoint",
          width: 220,
          align: "center",
          render: (_value, record) => {
            const type = String(record.storageType || "");
            if (type === "local") return String(record.basePath || "—");
            const endpoint = String(record.endpoint || "");
            const bucket = String(record.bucket || "");
            return [endpoint, bucket].filter(Boolean).join(" / ") || "—";
          },
        },
        {
          title: t("system.settings.storage.maxFile"),
          dataIndex: "maxFileSize",
          width: 110,
          align: "center",
          render: (value) => {
            const mb = bytesToMb(value);
            return mb > 0 ? `${mb} MB` : "—";
          },
        },
        {
          title: t("system.settings.storage.allowedExtensions"),
          dataIndex: "allowedExtensions",
          width: 180,
          align: "center",
          render: (value) => {
            const exts = String(value || "").trim();
            return exts || t("system.settings.storage.allExtensions");
          },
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
        { key: "name", label: t("common.name"), required: true },
        {
          key: "storageType",
          label: t("system.settings.storage.storageType"),
          type: "select",
          required: true,
          options: [
            { label: t("system.settings.storage.local"), value: "local" },
            { label: "S3 / MinIO", value: "s3" },
          ],
        },
        {
          key: "basePath",
          label: t("system.settings.storage.path"),
          dependencies: ["storageType"],
          requiredWhen: ({ getFieldValue }) =>
            getFieldValue("storageType") === "local",
          rules: requireWhenStorageType(
            "local",
            t("system.settings.storage.path"),
          ),
          extra: t("system.settings.storage.pathPlaceholder"),
        },
        {
          key: "maxFileSize",
          label: t("system.settings.storage.maxFileSizeMb"),
          type: "number",
          required: true,
          unit: "MB",
        },
        {
          key: "allowedExtensions",
          label: t("system.settings.storage.allowedExtensions"),
          extra: t("system.settings.storage.allowedExtensionsPlaceholder"),
        },
        {
          key: "publicBaseUrl",
          label: t("system.settings.storage.publicBaseUrl"),
        },
        {
          key: "useHttps",
          label: t("system.settings.storage.useHttps"),
          type: "switch",
          switchDescriptionOn: t("system.settings.storage.useHttpsOn"),
          switchDescriptionOff: t("system.settings.storage.useHttpsOff"),
        },
        {
          key: "privateAccess",
          label: t("system.settings.storage.privateAccess"),
          type: "switch",
          switchDescriptionOn: t("system.settings.storage.privateAccessOn"),
          switchDescriptionOff: t("system.settings.storage.privateAccessOff"),
        },
        {
          key: "endpoint",
          label: t("system.settings.storage.endpoint"),
          dependencies: ["storageType"],
          visibleWhen: (get) => get("storageType") === "s3",
          requiredWhen: ({ getFieldValue }) =>
            getFieldValue("storageType") === "s3",
          rules: requireWhenStorageType(
            "s3",
            t("system.settings.storage.endpoint"),
          ),
          extra: t("system.settings.storage.endpointPlaceholder"),
        },
        {
          key: "bucket",
          label: t("system.settings.storage.bucket"),
          dependencies: ["storageType"],
          visibleWhen: (get) => get("storageType") === "s3",
          requiredWhen: ({ getFieldValue }) =>
            getFieldValue("storageType") === "s3",
          rules: requireWhenStorageType(
            "s3",
            t("system.settings.storage.bucket"),
          ),
        },
        {
          key: "region",
          label: t("system.settings.storage.region"),
          dependencies: ["storageType"],
          visibleWhen: (get) => get("storageType") === "s3",
        },
        {
          key: "accessKey",
          label: t("system.settings.storage.accessKey"),
          type: "password",
          dependencies: ["storageType"],
          visibleWhen: (get) => get("storageType") === "s3",
        },
        {
          key: "secretKey",
          label: t("system.settings.storage.secretKey"),
          type: "password",
          dependencies: ["storageType"],
          visibleWhen: (get) => get("storageType") === "s3",
        },
        {
          key: "pathStyle",
          label: t("system.settings.storage.pathStyle"),
          type: "switch",
          dependencies: ["storageType"],
          visibleWhen: (get) => get("storageType") === "s3",
          switchDescriptionOn: t("system.settings.storage.pathStyleOn"),
          switchDescriptionOff: t("system.settings.storage.pathStyleOff"),
          tooltip: t("system.settings.storage.pathStyleTip"),
        },
        {
          key: "isDefault",
          label: t("system.settings.storage.setDefault"),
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
          label: t("system.settings.storage.setDefault"),
          hidden: (row) => row.isDefault === true,
          disabled: (row) => !isEnabled(row.enabled),
          onClick: async (row) => {
            await setDefaultStorageConfigApi(Number(row.id));
          },
        },
        {
          icon: <PlugZap size={16} />,
          label: t("system.settings.storage.testConnection"),
          reload: false,
          onClick: async (row) => {
            await testStorageConfigApi(row.id);
            void message.success(t("system.settings.storage.testSuccess"));
          },
        },
      ]}
    />
  );
}
