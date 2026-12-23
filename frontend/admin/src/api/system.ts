import { apiDelete, apiGet, apiPost, apiPut } from "./request";
import { requestClient } from "./request";
import type { ListQuery, PagedResult } from "@/types";

export type ResourceRecord = Record<string, unknown> & { id: number };
export interface DictionaryValueRecord {
  id: number;
  label: string;
  value: string;
}
export interface DictionaryValuesResponse {
  /** `segmented` | `dropdown` | `checkbox` — the control the type is rendered with. */
  displayType: string;
  items: DictionaryValueRecord[];
}
export const listResourceApi = <T>(path: string, params?: ListQuery) =>
  apiGet<T>(path, { params });
export const getResourceApi = <T>(path: string) => apiGet<T>(path);
export const createResourceApi = <T = { id: number }>(
  path: string,
  data: unknown,
) => apiPost<T>(path, data);
export const updateResourceApi = (
  path: string,
  id: string | number,
  data: unknown,
) => apiPut<void>(`${path}/${id}`, data);
export const updateResourceEnabledApi = (
  path: string,
  id: string | number,
  enabled: boolean,
) => apiPut<void>(`${path}/${id}/enabled`, { enabled });
/** @deprecated Use `updateResourceEnabledApi`. */
export const updateResourceStatusApi = updateResourceEnabledApi;
export const updateResourceVisibleApi = (
  path: string,
  id: string | number,
  visible: boolean,
) => apiPut<void>(`${path}/${id}/visible`, { visible });
export const deleteResourceApi = (path: string, id: string | number) =>
  apiDelete<void>(`${path}/${id}`);

export const listDepartmentsApi = () =>
  apiGet<ResourceRecord[]>("/system/departments");
export const listPositionsApi = (params?: ListQuery) =>
  apiGet<PagedResult<ResourceRecord>>("/system/positions", { params });
export const listRolesApi = (params?: ListQuery) =>
  apiGet<ResourceRecord[]>("/system/roles", { params });
// Picker reads for pages whose own buttons do not include the target page's
// query permission (members picks roles/departments/positions, roles picks
// departments). Same payloads as the list endpoints above, guarded by AnyOf
// on the backend so a page never depends on another page's grant.
export const listDepartmentOptionsApi = () =>
  apiGet<ResourceRecord[]>("/system/options/departments");
export const listPositionOptionsApi = (params?: ListQuery) =>
  apiGet<PagedResult<ResourceRecord>>("/system/options/positions", { params });
export const listRoleOptionsApi = (params?: ListQuery) =>
  apiGet<ResourceRecord[]>("/system/options/roles", { params });

export interface AuthProviderTestCheck {
  detail: string;
  key: string;
  ok: boolean;
}
/** Non-destructive connectivity probe for one social config provider. */
export const testAuthProviderApi = (id: number, check?: string) =>
  apiPost<{ checks: AuthProviderTestCheck[]; ok: boolean }>(
    `/system/auth-providers/${id}/test`,
    check ? { check } : undefined,
    check ? { params: { check } } : undefined,
  );
export const getRoleGrantsApi = (id: number) =>
  apiGet<Record<string, unknown>>(`/system/roles/${id}/grants`);
export const saveRoleGrantsApi = (id: number, data: unknown) =>
  apiPut<void>(`/system/roles/${id}/grants`, data);
export const listMenusApi = () => apiGet<ResourceRecord[]>("/system/menus");
/** Menus a tenant may actually be granted: live rows under enabled plugins. */
export const listAssignableMenusApi = () =>
  apiGet<ResourceRecord[]>("/system/menus", { params: { assignable: true } });
export const listDictionaryTypesApi = (params?: ListQuery) =>
  apiGet<ResourceRecord[]>("/system/dictionaries", { params });
export const createDictionaryTypeApi = (data: unknown) =>
  apiPost<{ id: number }>("/system/dictionaries", data);
export const updateDictionaryTypeApi = (id: number, data: unknown) =>
  apiPut<void>(`/system/dictionaries/${id}`, data);
export const deleteDictionaryTypeApi = (id: number) =>
  apiDelete<void>(`/system/dictionaries/${id}`);
export const listDictionaryItemsApi = (id: number) =>
  apiGet<ResourceRecord[]>(`/system/dictionaries/${id}/items`);
export const createDictionaryItemApi = (id: number, data: unknown) =>
  apiPost<void>(`/system/dictionaries/${id}/items`, data);
export const updateDictionaryItemApi = (id: number, data: unknown) =>
  apiPut<void>(`/system/dictionary-items/${id}`, data);
export const deleteDictionaryItemApi = (id: number) =>
  apiDelete<void>(`/system/dictionary-items/${id}`);
/** Presentation values of one dictionary type, keyed by its `code`. */
export const listDictionaryValuesApi = (code: string) =>
  apiGet<DictionaryValuesResponse>(
    `/system/dictionary-values/${encodeURIComponent(code)}`,
    // Optional read: a missing dictionary falls back to the caller's default
    // instead of raising a global error toast.
    { silent: true },
  );
export const listConfigsApi = (group?: string) =>
  apiGet<ResourceRecord[]>("/system/configs", { params: { group } });
/** Login-only read of system configs: any signed-in user may call it, secrets are masked. */
export const listPublicConfigsApi = (group?: string) =>
  apiGet<ResourceRecord[]>("/system/configs/public", { params: { group } });
/** Effective upload ceiling (MiB) from the default storage config the server enforces. */
export const getUploadLimitApi = () =>
  apiGet<{ maxFileSizeMb: number }>("/system/upload-limit");
/**
 * Whether a usable default SMTP account exists. Login-only; pages with
 * mail-only actions disable those controls up front. Silent because the UI
 * keeps its optimistic default when the probe fails.
 */
export const getMailStatusApi = () =>
  apiGet<{ configured: boolean }>("/system/mail-status", { silent: true });
/**
 * Whether a usable default SMS gateway exists. Login-only; the profile page
 * disables self-service mobile editing when no gateway is promoted.
 */
export const getSmsStatusApi = () =>
  apiGet<{ configured: boolean }>("/system/sms-status", { silent: true });
export const updateConfigApi = (key: string, value: string) =>
  apiPut<void>(`/system/configs/${encodeURIComponent(key)}`, { value });

/** One tenant-overridable config with the platform value, this tenant's override and the effective value. */
export interface TenantConfigRecord {
  id: number;
  group: string;
  key: string;
  name: string;
  valueType: string;
  platformValue: string;
  defaultValue: string;
  isSecret: boolean;
  isReadonly: boolean;
  effectMode: string;
  remark: string;
  overrideValue: string;
  overridden: boolean;
  effectiveValue: string;
  updatedAt: string;
}
export const listTenantConfigsApi = () =>
  apiGet<TenantConfigRecord[]>("/system/tenant-configs");
export const updateTenantConfigApi = (key: string, value: string) =>
  apiPut<void>(`/system/tenant-configs/${encodeURIComponent(key)}`, { value });
export const resetTenantConfigApi = (key: string) =>
  apiDelete<void>(`/system/tenant-configs/${encodeURIComponent(key)}`);

export interface MailLog {
  id: number;
  tenantId: number;
  /** sys_mail_config 发信账号 id；0 = 历史数据或未走持久化账号（未配置跳过、表单临时发信） */
  mailConfigId: number;
  /** 列表接口 LEFT JOIN 解析出的账号名，账号停用/删除后仍保留 */
  mailConfigName: string;
  source: string;
  recipient: string;
  subject: string;
  content: string;
  status: "sent" | "failed" | "skipped";
  error: string;
  createdAt: string;
  /** 发送尝试开始时刻；历史行（099 之前）为 null */
  sentAt: string | null;
  /** 生成该邮件的模板编码；历史行或固定测试邮件为空 */
  templateCode?: string;
  /** 生成该邮件的模板语言 */
  templateLang?: string;
}

export interface MailLogQuery extends ListQuery {
  status?: string;
}

export const listMailLogsApi = (params?: MailLogQuery) =>
  apiGet<PagedResult<MailLog>>("/system/mail-logs", { params });

export interface PluginRecord {
  id: string;
  name: string;
  version: string;
  description: string;
  dependsOn: string[];
  builtin: boolean;
  enabled: boolean;
  /** False when the plugin was never installed or was fully uninstalled. */
  installed: boolean;
  lastError: string;
  pendingMigrations: number;
}
export const listPluginsApi = () => apiGet<PluginRecord[]>("/system/plugins");
export const updatePluginEnabledApi = (id: string, enabled: boolean) =>
  apiPut<void>(`/system/plugins/${encodeURIComponent(id)}/enabled`, { enabled });
/** @deprecated Use `updatePluginEnabledApi`. */
export const updatePluginStatusApi = updatePluginEnabledApi;
/**
 * Install runs migrations and marks the plugin installed without enabling it.
 * The administrator must flip the switch separately.
 */
export const installPluginApi = (id: string) =>
  apiPost<void>(`/system/plugins/${encodeURIComponent(id)}/install`);
/**
 * Uninstall drops the plugin's tables and menus. It is only allowed while the
 * plugin is disabled, and the body must repeat the plugin id verbatim — the
 * server rejects the call when the typed confirmation does not match.
 */
export const uninstallPluginApi = (id: string) =>
  apiDelete<void>(`/system/plugins/${encodeURIComponent(id)}`, { data: { confirm: id } });
export const listAuthProvidersApi = () =>
  apiGet<ResourceRecord[]>("/system/auth-providers");
export const listStorageConfigsApi = () =>
  apiGet<ResourceRecord[]>("/system/storage-configs");
export const testStorageConfigApi = (id: number) =>
  apiPost<void>(`/system/storage-configs/${id}/test`);
export const setDefaultStorageConfigApi = (id: number) =>
  apiPut<void>(`/system/storage-configs/${id}/default`);

/** One saved SMTP account. `password` is echoed in plaintext for the edit form. */
export interface MailConfigRecord extends ResourceRecord {
  name: string;
  smtpHost: string;
  smtpPort: number;
  encryption: "tls" | "starttls";
  username: string;
  password: string;
  senderName: string;
  senderEmail: string;
  isDefault: boolean;
  enabled: boolean;
}
export const setDefaultMailConfigApi = (id: number) =>
  apiPut<void>(`/system/mail-configs/${id}/default`);
/** Demotes the default; zero mail configurations/defaults is a valid state. */
export const unsetDefaultMailConfigApi = (id: number) =>
  apiDelete<void>(`/system/mail-configs/${id}/default`);
/** One saved SMS gateway. Keys are echoed in plaintext for the edit form. */
export interface SmsConfigRecord extends ResourceRecord {
  name: string;
  provider: "aliyun" | "tencent" | "custom";
  accessKey: string;
  secretKey: string;
  signName: string;
  templateId: string;
  region: string;
  endpoint: string;
  isDefault: boolean;
  enabled: boolean;
}
export const setDefaultSmsConfigApi = (id: number) =>
  apiPut<void>(`/system/sms-configs/${id}/default`);
/** Demotes the default gateway; zero SMS configurations/defaults is valid. */
export const unsetDefaultSmsConfigApi = (id: number) =>
  apiDelete<void>(`/system/sms-configs/${id}/default`);
export const listNoticesApi = (params?: ListQuery) =>
  apiGet<PagedResult<ResourceRecord>>("/system/notices", { params });
export interface NoticeTargetOption {
  id: number;
  label: string;
  /** Departments only: parent id, so the picker can render the tree. */
  parentId?: number;
}
/**
 * 投放对象候选：只返回 id 与显示名。由公告权限放行，租户无需同时拥有
 * 用户 / 部门 / 角色管理权限。
 */
export const listNoticeTargetsApi = (targetType: string) =>
  apiGet<{ items: NoticeTargetOption[] }>("/system/notice-targets", {
    params: { targetType },
  });
export const getNoticeApi = (id: number) =>
  apiGet<ResourceRecord>(`/system/notices/${id}`);
export const publishNoticeApi = (id: number) =>
  apiPost<{ success: boolean }>(`/system/notices/${id}/publish`);
export const revokeNoticeApi = (id: number) =>
  apiPost<void>(`/system/notices/${id}/revoke`);
export const listMyNoticesApi = (params?: ListQuery & { unreadOnly?: boolean }) =>
  apiGet<PagedResult<ResourceRecord>>("/system/my-notices", { params });
export const getMyNoticeApi = (id: number) =>
  apiGet<ResourceRecord>(`/system/my-notices/${id}`);
export const markNoticeReadApi = (id: number) =>
  apiPost<void>(`/system/my-notices/${id}/read`);
export const listMyNotificationsApi = (
  params?: ListQuery & { unreadOnly?: boolean; channel?: string },
) => apiGet<PagedResult<ResourceRecord>>("/system/my-notifications", { params });
export const markNotificationReadApi = (id: number) =>
  apiPost<void>(`/system/my-notifications/${id}/read`);
export const markAllNotificationsReadApi = (channel?: string) =>
  apiPost<void>("/system/my-notifications/read-all", undefined, {
    params: channel ? { channel } : undefined,
  });
export const testNotificationApi = (data: {
  channel: string;
  title: string;
  content?: string;
  userId?: number;
}) =>
  apiPost<{ id: number; created: boolean }>(
    "/system/notifications/test",
    data,
  );
export const listFilesApi = (params?: ListQuery) =>
  apiGet<PagedResult<ResourceRecord>>("/system/files", { params });
export const uploadFileApi = (data: FormData) =>
  apiPost<ResourceRecord & { url?: string }>("/system/files/upload", data);
/** Upload via system storage; defaults to public so the returned `url` can be used in <img src>. */
export async function uploadStorageFileApi(
  file: Blob | File,
  options?: { accessType?: "private" | "public" },
) {
  const data = new FormData();
  data.append("file", file);
  data.append("accessType", options?.accessType ?? "public");
  return uploadFileApi(data);
}
/** 彻底删除文件：服务端删存储对象并把元数据置为 purged，不可恢复。 */
export const deleteFileApi = (id: number) =>
  apiDelete<void>(`/system/files/${id}`);
/** 行内改名：更新文件的展示名。 */
export const renameFileApi = (id: number, name: string) =>
  apiPut<void>(`/system/files/${id}/name`, { name });
/** 链接上传：服务端拉取 http/https 远程文件并按现有上传链路入库。 */
export const uploadFileByUrlApi = (url: string) =>
  apiPost<ResourceRecord & { url?: string }>("/system/files/upload-url", { url });
export const getFileDetailApi = (id: number) =>
  apiGet<{ file: ResourceRecord; references: ResourceRecord[] }>(
    `/system/files/${id}`,
  );
/** Origin used to absolutize public file URLs (API host when configured, else page origin). */
export function publicApiOrigin(): string {
  const base = String(import.meta.env.VITE_GLOB_API_URL || "/api").trim();
  if (/^https?:\/\//i.test(base)) {
    try {
      return new URL(base).origin;
    } catch {
      /* fall through */
    }
  }
  if (typeof window !== "undefined" && window.location?.origin) {
    return window.location.origin;
  }
  return "";
}

/** Rewrite relative/public paths to absolute http(s); leave absolute http(s) unchanged. */
export function toAbsoluteHttpUrl(pathOrUrl?: string | null): string {
  const raw = String(pathOrUrl ?? "").trim();
  if (!raw) return "";
  if (/^https?:\/\//i.test(raw)) return raw;
  if (raw.startsWith("//")) {
    const proto =
      typeof window !== "undefined" && window.location?.protocol === "https:"
        ? "https:"
        : "http:";
    return `${proto}${raw}`;
  }
  const path = raw.startsWith("/") ? raw : `/${raw}`;
  const origin = publicApiOrigin();
  return origin ? `${origin}${path}` : path;
}

/** Public content URL for files uploaded with accessType=public (always absolute http(s) when origin is known). */
export function storageFileContentUrl(fileId: number) {
  return toAbsoluteHttpUrl(`/api/system/files/${fileId}/content`);
}
export function parseStorageFileId(urlOrId?: string | number | null) {
  if (urlOrId == null || urlOrId === "") return undefined;
  if (typeof urlOrId === "number" && Number.isFinite(urlOrId) && urlOrId > 0) {
    return urlOrId;
  }
  const raw = String(urlOrId).trim();
  if (/^\d+$/.test(raw)) return Number(raw);
  const matched = raw.match(/\/(?:api\/)?system\/files\/(\d+)\/(?:content|download)\b/);
  if (matched) return Number(matched[1]);
  const wxMatched = raw.match(/\/(?:api\/)?wx\/files\/(\d+)\/content\b/);
  if (wxMatched) return Number(wxMatched[1]);
  return undefined;
}
export async function downloadFileApi(id: number, filename: string) {
  const response = await requestClient.get<Blob>(
    `/system/files/${id}/download`,
    { responseType: "blob" },
  );
  const url = URL.createObjectURL(response.data);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = filename;
  anchor.click();
  URL.revokeObjectURL(url);
}
/**
 * Inline blob for the authenticated preview of any ready file. The public
 * /content URL only serves accessType=public files, so private uploads need
 * this endpoint (same bytes, Content-Disposition: inline) to render.
 */
export async function getFileContentBlobApi(id: number) {
  const response = await requestClient.get<Blob>(
    `/system/files/${id}/download`,
    { params: { inline: true }, responseType: "blob" },
  );
  return response.data;
}
export const listSessionsApi = (
  params?: ListQuery & {
    userId?: number;
    username?: string;
    nickname?: string;
    ip?: string;
    location?: string;
    loginFrom?: string;
    loginTo?: string;
  },
) =>
  apiGet<PagedResult<ResourceRecord> & { currentSessionId?: number }>(
    "/system/sessions",
    { params },
  );
export const revokeSessionApi = (id: number) =>
  apiPost<void>(`/system/sessions/${id}/revoke`);
export const revokeUserSessionsApi = (userId: number) =>
  apiPost<void>(`/system/sessions/by-user/${userId}/revoke`);
export const revokeSessionsBatchApi = (ids: number[]) =>
  apiPost<{ success: boolean; revoked: number }>("/system/sessions/revoke-batch", {
    ids,
  });
export const listLoginLogsApi = (
  params?: ListQuery & {
    username?: string;
    ip?: string;
    loginFrom?: string;
    loginTo?: string;
    success?: boolean;
  },
) =>
  apiGet<PagedResult<ResourceRecord>>("/system/logs/login", { params });
export const listOAuthAuditsApi = (
  params?: ListQuery & {
    event?: string;
    providerType?: string;
    success?: string;
    keyword?: string;
  },
) => apiGet<PagedResult<ResourceRecord>>("/system/logs/oauth", { params });
export const listOperationLogsApi = (
  params?: ListQuery & {
    username?: string;
    ip?: string;
    module?: string;
    action?: string;
    success?: boolean;
    createdFrom?: string;
    createdTo?: string;
  },
) => apiGet<PagedResult<ResourceRecord>>("/system/logs/operation", { params });
export interface OperationLogOption {
  value: string;
  label: string;
}
export const listOperationLogOptionsApi = () =>
  apiGet<{ modules: OperationLogOption[]; actions: OperationLogOption[] }>(
    "/system/logs/operation/options",
  );
export interface DashboardSummary {
  users: number;
  enabledUsers: number;
  onlineSessions: number;
  departments: number;
  roles: number;
  files: number;
  storageBytes: number;
  unreadNotices: number;
  unreadNotifications: number;
  unreadMessages: number;
  todayLogins: number;
  todayFailures: number;
}
export interface DashboardTrendItem {
  date: string;
  success: number;
  failure: number;
}
export interface DashboardAccessCount {
  label: string;
  count: number;
  /** Distinct users (UV) — only populated for the daily trend. */
  unique: number;
}
export interface DashboardAccess {
  trend: DashboardAccessCount[];
  hours: DashboardAccessCount[];
  terminals: DashboardAccessCount[];
  browsers: DashboardAccessCount[];
}
/** Trimmed login row from /dashboard (no system:login-log:query required). */
export interface DashboardLoginRecord {
  id: number;
  username: string;
  nickname: string;
  ip: string;
  createdAt: string;
}
export interface DashboardData {
  summary: DashboardSummary;
  loginTrend: DashboardTrendItem[];
  access: DashboardAccess;
  recentLogins?: DashboardLoginRecord[];
  lastLogin?: DashboardLoginRecord | null;
}
export const getDashboardApi = () =>
  apiGet<DashboardData>("/dashboard");

/** SPA page-enter beacon for workbench PV/UV. Failures stay silent. */
export const recordPageViewApi = (path: string) =>
  apiPost<{ recorded: boolean }>("/analytics/page-view", { path }, { silent: true });

export interface JobRunnerQueueStatus {
  name: string;
  pending: number;
  active: number;
  retry: number;
  archived: number;
  scheduled: number;
}
export interface JobRunnerStatus {
  available: boolean;
  workers: number;
  queues: JobRunnerQueueStatus[];
}
export const listJobsApi = () =>
  apiGet<{ handlers: string[]; items: ResourceRecord[] }>("/system/jobs");
export const getJobRunnerStatusApi = () =>
  apiGet<JobRunnerStatus>("/system/jobs/status");
export const createJobApi = (data: unknown) =>
  apiPost<{ id: number }>("/system/jobs", data);
export const deleteJobApi = (id: number) =>
  apiDelete<void>(`/system/jobs/${id}`);
export const runJobApi = (id: number) =>
  apiPost<void>(`/system/jobs/${id}/run`);
export const updateJobApi = (id: number, data: unknown) =>
  apiPut<void>(`/system/jobs/${id}`, data);
export const listJobLogsApi = (id: number, params?: ListQuery) =>
  apiGet<PagedResult<ResourceRecord>>(`/system/jobs/${id}/logs`, { params });

export interface UserInput {
  departmentId?: number;
  nickname: string;
  email?: string;
  gender: number;
  mobile?: string;
  mustChangePassword: boolean;
  password?: string;
  positionIds: number[];
  remark?: string;
  roleIds: number[];
  enabled: boolean;
  username?: string;
}
export const listUsersApi = (params: ListQuery) =>
  apiGet<PagedResult<ResourceRecord>>("/system/users", { params });
export const getUserApi = (id: number) =>
  apiGet<ResourceRecord>(`/system/users/${id}`);
export interface UserTenant {
  tenantId: number;
  tenantCode: string;
  tenantName: string;
  tenantEnabled: boolean;
  tenantDeleted: boolean;
  memberEnabled: boolean;
  isTenantAdmin: boolean;
  joinedAt: string;
}
export interface UserSocialBinding {
  id: number;
  providerType: string;
  providerName: string;
  externalUserId: string;
  externalUsername: string;
  externalEmail: string;
  boundAt: string;
  lastLoginAt?: string | null;
}
export const listUserTenantsApi = (id: number) =>
  apiGet<{ items: UserTenant[] }>(`/system/users/${id}/tenants`);
export const unbindUserSocialBindingApi = (userId: number, bindingId: number) =>
  apiDelete<void>(`/system/users/${userId}/social-bindings/${bindingId}`);
export const createUserApi = (data: UserInput) =>
  apiPost<{ id: number }>("/system/users", data);
export const updateUserApi = (id: number, data: UserInput) =>
  apiPut<void>(`/system/users/${id}`, data);
export const updateUserEnabledApi = (id: number, enabled: boolean) =>
  apiPut<void>(`/system/users/${id}/enabled`, { enabled });
/** @deprecated Use `updateUserEnabledApi`. */
export const updateUserStatusApi = updateUserEnabledApi;
export const deleteUserApi = (id: number) =>
  apiDelete<void>(`/system/users/${id}`);
export const resetUserPasswordApi = (
  id: number,
  password: string,
  mustChangePassword: boolean,
) =>
  apiPost<void>(`/system/users/${id}/reset-password`, {
    password,
    mustChangePassword,
  });
export const forceLogoutUserApi = (id: number) =>
  apiPost<void>(`/system/users/${id}/logout`);

export interface MailTemplateVariable {
  name: string;
  label: Record<string, string>;
  description: Record<string, string>;
  trusted?: boolean;
}

export interface MailTemplate {
  code: string;
  name: string;
  category: string;
  disableLocked: boolean;
  enabled: boolean;
  langs: string[];
  overridden: boolean;
  updatedAt: string | null;
  variables: MailTemplateVariable[];
}

export interface MailTemplateContent {
  code: string;
  lang: string;
  subject: string;
  content: string;
  textContent: string;
  overridden: boolean;
  defaultSubject: string;
  defaultContent: string;
  defaultTextContent: string;
  variables: MailTemplateVariable[];
}

export interface MailTemplateContentPayload {
  lang: string;
  subject: string;
  content: string;
  textContent: string;
}

export interface MailTemplatePreview {
  code: string;
  lang: string;
  subject: string;
  htmlBody: string;
  textBody: string;
}

export const listMailTemplatesApi = () =>
  apiGet<MailTemplate[]>("/system/mail-templates");

export const getMailTemplateContentApi = (code: string, lang: string) =>
  apiGet<MailTemplateContent>(
    `/system/mail-templates/${encodeURIComponent(code)}/content`,
    { params: { lang } },
  );

export const saveMailTemplateContentApi = (
  code: string,
  data: MailTemplateContentPayload,
) =>
  apiPut<void>(`/system/mail-templates/${encodeURIComponent(code)}/content`, data);

export const setMailTemplateEnabledApi = (code: string, enabled: boolean) =>
  apiPut<void>(`/system/mail-templates/${encodeURIComponent(code)}/enabled`, {
    enabled,
  });

export const resetMailTemplateApi = (code: string, lang?: string) =>
  apiPost<void>(`/system/mail-templates/${encodeURIComponent(code)}/reset`, {
    lang: lang ?? "",
  });

export const previewMailTemplateApi = (code: string, lang: string) =>
  apiPost<MailTemplatePreview>(
    `/system/mail-templates/${encodeURIComponent(code)}/preview`,
    { lang },
  );

export const testMailTemplateApi = (code: string, to: string, lang: string) =>
  apiPost<void>(`/system/mail-templates/${encodeURIComponent(code)}/test`, {
    to,
    lang,
  });

/** SMS scene templates share the variable shape with mail templates; the
 * backend SMS Variable carries no trusted flag, so it stays optional here. */
export interface SmsTemplate {
  code: string;
  name: string;
  category: string;
  disableLocked: boolean;
  enabled: boolean;
  /** Provider-side template id for this scene; send-time precedence is
   * scene → gateway default. Empty means "no scene override". */
  providerTemplateId: string;
  langs: string[];
  overridden: boolean;
  updatedAt: string | null;
  variables: MailTemplateVariable[];
}

export interface SmsTemplateContent {
  code: string;
  lang: string;
  content: string;
  overridden: boolean;
  defaultContent: string;
  variables: MailTemplateVariable[];
}

export interface SmsTemplateContentPayload {
  lang: string;
  content: string;
  /** Omit to leave the scene's provider template id untouched; a value
   * (including an empty string) is persisted with this save. */
  providerTemplateId?: string;
}

export interface SmsTemplatePreview {
  code: string;
  lang: string;
  content: string;
}

export const listSmsTemplatesApi = () =>
  apiGet<SmsTemplate[]>("/system/sms-templates");

export const getSmsTemplateContentApi = (code: string, lang: string) =>
  apiGet<SmsTemplateContent>(
    `/system/sms-templates/${encodeURIComponent(code)}/content`,
    { params: { lang } },
  );

export const saveSmsTemplateContentApi = (
  code: string,
  data: SmsTemplateContentPayload,
) =>
  apiPut<void>(`/system/sms-templates/${encodeURIComponent(code)}/content`, data);

export const setSmsTemplateEnabledApi = (code: string, enabled: boolean) =>
  apiPut<void>(`/system/sms-templates/${encodeURIComponent(code)}/enabled`, {
    enabled,
  });

export const resetSmsTemplateApi = (code: string, lang?: string) =>
  apiPost<void>(`/system/sms-templates/${encodeURIComponent(code)}/reset`, {
    lang: lang ?? "",
  });

export const previewSmsTemplateApi = (code: string, lang: string) =>
  apiPost<SmsTemplatePreview>(
    `/system/sms-templates/${encodeURIComponent(code)}/preview`,
    { lang },
  );

export const testSmsTemplateApi = (code: string, phone: string, lang: string) =>
  apiPost<void>(`/system/sms-templates/${encodeURIComponent(code)}/test`, {
    phone,
    lang,
  });
