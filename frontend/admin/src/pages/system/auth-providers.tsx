import { useTranslation } from "react-i18next";
import { ResourceCrudPage } from "@/components/ResourceCrudPage";

export const AuthProviderPage = () => {
  const { t } = useTranslation();
  return (
    <ResourceCrudPage
      title={t("system.settings.authProvider.title")}
      endpoint="/system/auth-providers"
      createCode="system:config:auth-provider:create"
      updateCode="system:config:auth-provider:update"
      deleteCode="system:config:auth-provider:delete"
      columns={[
        { title: t("common.name"), dataIndex: "name" },
        { title: t("common.type"), dataIndex: "type" },
        {
          title: t("system.settings.authProvider.clientId"),
          dataIndex: "clientId",
        },
        { title: t("common.status"), dataIndex: "enabled" },
      ]}
      fields={[
        { key: "name", label: t("common.name"), required: true },
        { key: "type", label: t("common.type"), required: true },
        {
          key: "clientId",
          label: t("system.settings.authProvider.clientId"),
          required: true,
        },
        {
          key: "clientSecret",
          label: t("system.settings.authProvider.clientSecret"),
          type: "password",
        },
        {
          key: "authorizeUrl",
          label: t("system.settings.authProvider.authorizeUrl"),
        },
        { key: "tokenUrl", label: t("system.settings.authProvider.tokenUrl") },
        {
          key: "userInfoUrl",
          label: t("system.settings.authProvider.userInfoUrl"),
        },
        { key: "scopes", label: t("system.security.scopesLabel") },
        {
          key: "enabled",
          label: t("common.enabled"),
          type: "switch",
        },
      ]}
    />
  );
};
