import {
  AppleFilled,
  DingdingOutlined,
  GithubOutlined,
  GitlabOutlined,
  GoogleOutlined,
  WechatOutlined,
  WechatWorkOutlined,
} from "@ant-design/icons";
import { Link2 } from "lucide-react";
import type { ReactNode } from "react";

/** Brand accent per provider type; neutral types follow the theme text color. */
const BRAND_COLORS: Record<string, string> = {
  apple: "var(--text)",
  dingtalk: "#0089ff",
  feishu: "#3370ff",
  github: "var(--text)",
  gitlab: "#fc6d26",
  google: "#4285f4",
  wechat: "#07c160",
  wecom: "#2f7dff",
};

/**
 * Lark/Feishu has no icon in @ant-design/icons; this stylised wing keeps the
 * same 1em box and currentColor so it sits beside the vendor icons unchanged.
 */
function FeishuIcon() {
  return (
    <svg aria-hidden="true" fill="currentColor" height="1em" viewBox="0 0 24 24" width="1em">
      <path d="M2.8 7.2c4.1-.5 7.4.5 9.9 2.8l8.5-6.1c-1.1 6.7-4.7 11.3-10.4 13.3l-7.3 3.2 4.1-6.1c-1.7-2.2-2.8-4.4-4.8-7.1Z" />
    </svg>
  );
}

const PROVIDER_ICONS: Record<string, ReactNode> = {
  apple: <AppleFilled />,
  dingtalk: <DingdingOutlined />,
  feishu: <FeishuIcon />,
  github: <GithubOutlined />,
  gitlab: <GitlabOutlined />,
  google: <GoogleOutlined />,
  wechat: <WechatOutlined />,
  wecom: <WechatWorkOutlined />,
};

/** Vendor mark for one social provider type, coloured with its brand accent. */
export function SocialProviderIcon({ providerType, className }: { providerType: string; className?: string }) {
  const icon = PROVIDER_ICONS[providerType];
  return (
    <span
      aria-hidden="true"
      className={className ?? "settings-connection-icon"}
      style={{ color: BRAND_COLORS[providerType] ?? "var(--muted)" }}
    >
      {icon ?? <Link2 size={18} strokeWidth={1.75} />}
    </span>
  );
}
