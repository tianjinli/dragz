import { useTranslation } from "react-i18next";
import type { ReactNode } from "react";
import { Modal, Typography } from "antd";
import { CheckCircleFilled, ClockCircleOutlined, CloseCircleFilled, LoadingOutlined } from "@ant-design/icons";
import { PlugZap } from "lucide-react";
import { type AuthProviderTestCheck, testAuthProviderApi } from "@/api/system";
import { ResourceCrudPage } from "@/components/ResourceCrudPage";
import { TableEllipsisTip } from "@/components/TableEllipsisTip";

/**
 * Social config providers (系统设置 → 社交配置).
 *
 * 微信 / 企业微信 / 钉钉 / 飞书 / GitHub / Google / GitLab / Apple ship vendor
 * default endpoints: picking the type prefills them and the backend falls back
 * to the same defaults. PKCE + state are always applied; client_secret is
 * stored encrypted and echoed back on edit; the callback URL is derived from the
 * request origin by the backend and shown in the list for copying.
 */

type FieldChangeHelpers = {
  setFieldValue: (name: string, value: unknown) => void;
};

type ProviderPreset = {
  authorizeUrl: string;
  tokenUrl: string;
  userInfoUrl: string;
  scopes: string;
};

const VENDOR_DEFAULTS: Record<string, ProviderPreset> = {
  apple: {
    authorizeUrl: "https://appleid.apple.com/auth/authorize",
    tokenUrl: "https://appleid.apple.com/auth/token",
    userInfoUrl: "",
    scopes: "name email",
  },
  dingtalk: {
    authorizeUrl: "https://login.dingtalk.com/oauth2/auth",
    tokenUrl: "https://api.dingtalk.com/v1.0/oauth2/userAccessToken",
    userInfoUrl: "https://api.dingtalk.com/v1.0/contact/users/me",
    scopes: "openid",
  },
  feishu: {
    authorizeUrl: "https://open.feishu.cn/open-apis/authen/v1/authorize",
    tokenUrl: "https://open.feishu.cn/open-apis/authen/v2/oauth/token",
    userInfoUrl: "https://open.feishu.cn/open-apis/authen/v1/user_info",
    scopes: "",
  },
  github: {
    authorizeUrl: "https://github.com/login/oauth/authorize",
    tokenUrl: "https://github.com/login/oauth/access_token",
    userInfoUrl: "https://api.github.com/user",
    scopes: "read:user user:email",
  },
  gitlab: {
    authorizeUrl: "https://gitlab.com/oauth/authorize",
    tokenUrl: "https://gitlab.com/oauth/token",
    userInfoUrl: "https://gitlab.com/api/v4/user",
    scopes: "read_user",
  },
  google: {
    authorizeUrl: "https://accounts.google.com/o/oauth2/v2/auth",
    tokenUrl: "https://oauth2.googleapis.com/token",
    userInfoUrl: "https://openidconnect.googleapis.com/v1/userinfo",
    scopes: "openid email profile",
  },
  wechat: {
    authorizeUrl: "https://open.weixin.qq.com/connect/qrconnect",
    tokenUrl: "https://api.weixin.qq.com/sns/oauth2/access_token",
    userInfoUrl: "https://api.weixin.qq.com/sns/userinfo",
    scopes: "snsapi_login",
  },
  wecom: {
    authorizeUrl: "https://login.work.weixin.qq.com/wwlogin/sso/login",
    tokenUrl: "https://qyapi.weixin.qq.com/cgi-bin/gettoken",
    userInfoUrl: "https://qyapi.weixin.qq.com/cgi-bin/auth/getuserinfo",
    scopes: "",
  },
};

const PROVIDER_CHECK_KEYS = ["credentials", "endpoints", "reachability"] as const;

export const AuthProviderPage = ({ headerTabs }: { headerTabs?: ReactNode } = {}) => {
  const { t } = useTranslation();
  const [modal, contextHolder] = Modal.useModal();

  const runConnectionTest = async (id: number) => {
    // Paint every check up front. The active one spins while its probe runs,
    // then turns into a check or a cross; pending rows stay neutral.
    const checks: AuthProviderTestCheck[] = [];
    let activeKey: string | null = PROVIDER_CHECK_KEYS[0];
    const renderChecks = () => (
      <ul style={{ listStyle: "none", margin: "8px 0 0", paddingLeft: 0 }}>
        {PROVIDER_CHECK_KEYS.map((key) => {
          const check = checks.find((item) => item.key === key);
          const label = t(`system.settings.authProvider.check.${key}`, { defaultValue: key });
          const description = t(`system.settings.authProvider.check.${key}Desc`, { defaultValue: "" });
          const isActive = activeKey === key;
          return (
            <li
              key={key}
              style={{ alignItems: "flex-start", display: "flex", gap: 8, marginBottom: 10 }}
            >
              <span style={{ flex: "0 0 auto", fontSize: 16, lineHeight: "20px" }}>
                {check ? (
                  check.ok
                    ? <CheckCircleFilled style={{ color: "#52c41a" }} />
                    : <CloseCircleFilled style={{ color: "#ff4d4f" }} />
                ) : isActive ? (
                  <LoadingOutlined />
                ) : (
                  <ClockCircleOutlined style={{ color: "#bfbfbf" }} />
                )}
              </span>
              <span style={{ minWidth: 0 }}>
                <strong>{label}</strong>
                {description ? <div style={{ fontSize: 12, opacity: 0.75 }}>{description}</div> : null}
                {check?.detail ? (
                  <div style={{ fontSize: 12, opacity: 0.65 }}>{check.detail}</div>
                ) : isActive ? (
                  <div style={{ fontSize: 12, opacity: 0.65 }}>
                    {t("system.settings.authProvider.check.checking")}
                  </div>
                ) : null}
              </span>
            </li>
          );
        })}
      </ul>
    );
    const instance = modal.info({
      centered: true,
      icon: <LoadingOutlined />,
      title: t("system.settings.authProvider.testing"),
      content: renderChecks(),
      okButtonProps: { hidden: true },
      closable: false,
      maskClosable: false,
    });
    try {
      let allOK = true;
      for (const key of PROVIDER_CHECK_KEYS) {
        activeKey = key;
        instance.update({
          icon: <LoadingOutlined />,
          title: t("system.settings.authProvider.testing"),
          content: renderChecks(),
          okButtonProps: { hidden: true },
          closable: false,
          maskClosable: false,
        });
        const result = await testAuthProviderApi(id, key);
        const [rawCheck] = result.checks;
        if (!rawCheck) {
          activeKey = null;
          continue;
        }
        // The step we requested is authoritative: even an older backend that
        // ignores `check` and returns the first item every time still paints
        // three distinct, correctly labelled rows.
        const check = { ...rawCheck, key };
        const existing = checks.findIndex((item) => item.key === key);
        if (existing >= 0) checks[existing] = check;
        else checks.push(check);
        if (!check.ok) allOK = false;
        activeKey = null;
        instance.update({
          icon: <LoadingOutlined />,
          title: t("system.settings.authProvider.testing"),
          content: renderChecks(),
          okButtonProps: { hidden: true },
          closable: false,
          maskClosable: false,
        });
      }
      instance.update({
        icon: allOK
          ? <CheckCircleFilled style={{ color: "#52c41a" }} />
          : <CloseCircleFilled style={{ color: "#ff4d4f" }} />,
        title: allOK
          ? t("system.settings.authProvider.testSuccess")
          : t("system.settings.authProvider.testFailed"),
        content: renderChecks(),
        okButtonProps: { hidden: false },
        closable: true,
        maskClosable: true,
      });
    } catch {
      // The request layer already toasts transport/permission failures; keep
      // whatever checks finished visible and resolve out of the loading state.
      activeKey = null;
      instance.update({
        icon: <CloseCircleFilled style={{ color: "#ff4d4f" }} />,
        title: t("system.settings.authProvider.testFailed"),
        content: checks.length ? renderChecks() : null,
        okButtonProps: { hidden: false },
        closable: true,
        maskClosable: true,
      });
    }
  };

  return (
    <>
    {contextHolder}
    <ResourceCrudPage
      title={t("system.settings.authProvider.title")}
      endpoint="/system/auth-providers"
      headerTabs={headerTabs}
      searchMode="none"
      defaultValues={{ sort: 0, enabled: true, userType: "admin" }}
      createCode="system:config:auth-provider:create"
      updateCode="system:config:auth-provider:update"
      deleteCode="system:config:auth-provider:delete"
      columns={[
        { title: t("common.name"), dataIndex: "name", width: 160 },
        {
          title: t("system.settings.authProvider.userType"),
          dataIndex: "userType",
          width: 110,
          render: (value) =>
            value === "member"
              ? t("system.settings.authProvider.userTypeMember")
              : t("system.settings.authProvider.userTypeAdmin"),
        },
        {
          title: t("system.settings.authProvider.typeLabel"),
          dataIndex: "providerType",
          width: 140,
        },
        {
          title: t("system.settings.authProvider.clientId"),
          dataIndex: "clientId",
          width: 200,
        },
        {
          title: t("system.settings.authProvider.callbackUrl"),
          dataIndex: "callbackUrl",
          // 1.5× the name column; a long URL truncates inside this cell and
          // the copy icon stays pinned at the right edge.
          width: 240,
          render: (value) => {
            const text = value == null ? "" : String(value);
            if (!text) return "—";
            return (
              <span
                style={{
                  alignItems: "center",
                  display: "flex",
                  gap: 4,
                  minWidth: 0,
                }}
              >
                <span style={{ flex: "1 1 auto", minWidth: 0 }}>
                  <TableEllipsisTip title={text}>{text}</TableEllipsisTip>
                </span>
                <Typography.Text
                  copyable={{ text }}
                  style={{ flex: "0 0 auto", fontSize: 12 }}
                />
              </span>
            );
          },
        },
        {
          title: t("system.settings.authProvider.sort"),
          dataIndex: "sort",
          width: 100,
        },
        {
          title: t("system.settings.authProvider.remark"),
          dataIndex: "remark",
          width: 200,
          render: (value) => (value ? String(value) : "—"),
        },
        { title: t("common.status"), dataIndex: "enabled", width: 100, align: "center" },
      ]}
      rowActions={[
        {
          icon: <PlugZap size={16} />,
          label: t("system.settings.authProvider.testConnection"),
          reload: false,
          onClick: async (row) => {
            try {
              await runConnectionTest(Number(row.id));
            } catch {
              // Request layer toasts transport/permission failures.
            }
          },
        },
      ]}
      fields={[
        { key: "name", label: t("common.name"), required: true },
        {
          key: "userType",
          label: t("system.settings.authProvider.userType"),
          type: "select",
          required: true,
          options: [
            { label: t("system.settings.authProvider.userTypeAdmin"), value: "admin" },
            { label: t("system.settings.authProvider.userTypeMember"), value: "member" },
          ],
          onChange: (value, helpers: FieldChangeHelpers) => {
            helpers.setFieldValue("providerType", undefined);
            helpers.setFieldValue("authorizationUrl", "");
            helpers.setFieldValue("tokenUrl", "");
            helpers.setFieldValue("userInfoUrl", "");
            helpers.setFieldValue("scopes", "");
            helpers.setFieldValue("agentId", "");
          },
        },
        {
          key: "providerType",
          label: t("system.settings.authProvider.typeLabel"),
          required: true,
          selectAsDropdown: true,
          type: "select",
          options: [
            { label: t("system.settings.authProvider.typeApple"), value: "apple" },
            { label: t("system.settings.authProvider.typeDingtalk"), value: "dingtalk" },
            { label: t("system.settings.authProvider.typeFeishu"), value: "feishu" },
            { label: t("system.settings.authProvider.typeGithub"), value: "github" },
            { label: t("system.settings.authProvider.typeGitlab"), value: "gitlab" },
            { label: t("system.settings.authProvider.typeGoogle"), value: "google" },
            { label: t("system.settings.authProvider.typeWechat"), value: "wechat" },
            { label: t("system.settings.authProvider.typeWecom"), value: "wecom" },
            { label: t("system.settings.authProvider.typeWechatMini"), value: "wechat_mini" },
            { label: t("system.settings.authProvider.typeWechatMp"), value: "wechat_mp" },
            { label: t("system.settings.authProvider.typeDouyin"), value: "douyin" },
          ],
          onChange: (value, helpers: FieldChangeHelpers) => {
            const defaults = typeof value === "string" ? VENDOR_DEFAULTS[value] : undefined;
            helpers.setFieldValue("authorizationUrl", defaults?.authorizeUrl ?? "");
            helpers.setFieldValue("tokenUrl", defaults?.tokenUrl ?? "");
            helpers.setFieldValue("userInfoUrl", defaults?.userInfoUrl ?? "");
            helpers.setFieldValue("scopes", defaults?.scopes ?? "");
            helpers.setFieldValue("agentId", "");
          },
        },
        {
          key: "clientId",
          label: t("system.settings.authProvider.clientId"),
          required: true,
        },
        {
          key: "clientSecret",
          label: t("system.settings.authProvider.clientSecret"),
          type: "password",
          required: true,
          rules: [
            {
              validator: (_rule, value) =>
                String(value ?? "").trim()
                  ? Promise.resolve()
                  : Promise.reject(
                      new Error(t("system.settings.authProvider.clientSecretRequired")),
                    ),
            },
          ],
        },
        {
          key: "agentId",
          label: t("system.settings.authProvider.agentId"),
          extra: t("system.settings.authProvider.agentIdHint"),
          dependencies: ["providerType"],
          visibleWhen: (getFieldValue) => getFieldValue("providerType") === "wecom",
          requiredWhen: (context) => context.getFieldValue("providerType") === "wecom",
          rules: ({ getFieldValue }) => [
            {
              validator: (_rule, value) => {
                if (getFieldValue("providerType") === "wecom" && !String(value ?? "").trim()) {
                  return Promise.reject(new Error(t("system.settings.authProvider.agentIdRequired")));
                }
                return Promise.resolve();
              },
            },
          ],
        },
        {
          key: "authorizationUrl",
          label: t("system.settings.authProvider.authorizeUrl"),
        },
        {
          key: "tokenUrl",
          label: t("system.settings.authProvider.tokenUrl"),
        },
        {
          key: "userInfoUrl",
          label: t("system.settings.authProvider.userInfoUrl"),
        },
        { key: "scopes", label: t("system.security.scopesLabel") },
        {
          key: "sort",
          label: t("system.settings.authProvider.sort"),
          type: "number",
        },
        {
          key: "remark",
          label: t("system.settings.authProvider.remark"),
          type: "textarea",
        },
        {
          key: "enabled",
          label: t("common.enabled"),
          type: "switch",
        },
      ]}
    />
    </>
  );
};
