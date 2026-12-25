/**
 * Social provider types in alphabetical order, with the i18n key of their
 * display label (shared by 社交配置 and the 平台用户 social bindings section).
 */
export const PROVIDER_TYPES = [
  "apple",
  "dingtalk",
  "feishu",
  "github",
  "gitlab",
  "google",
  "wechat",
  "wecom",
] as const;

export const PROVIDER_TYPE_LABEL_KEYS: Record<string, string> = {
  apple: "system.settings.authProvider.typeApple",
  dingtalk: "system.settings.authProvider.typeDingtalk",
  feishu: "system.settings.authProvider.typeFeishu",
  github: "system.settings.authProvider.typeGithub",
  gitlab: "system.settings.authProvider.typeGitlab",
  google: "system.settings.authProvider.typeGoogle",
  wechat: "system.settings.authProvider.typeWechat",
  wecom: "system.settings.authProvider.typeWecom",
};
