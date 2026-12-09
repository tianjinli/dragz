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
  source: string;
  recipient: string;
  subject: string;
  content: string;
  status: "sent" | "failed" | "skipped";
  error: string;
  createdAt: string;
}

export interface MailLogQuery extends ListQuery {
  status?: string;
}

export const listMailLogsApi = (params?: MailLogQuery) =>
  apiGet<PagedResult<MailLog>>("/system/mail-logs", { params });

export interface TestMailPayload {
  to: string;
  host: string;
  port: string;
  encryption: string;
  username: string;
  password: string;
}

/** Connects with the values currently on the form, saved or not. */
export const sendTestMailApi = (payload: TestMailPayload) =>
  apiPost<{ success: boolean }>("/system/mail/test", payload);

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
  options?: { accessType?: "private" | "public"; storageId?: number },
) {
  const data = new FormData();
  data.append("file", file);
  data.append("accessType", options?.accessType ?? "public");
  if (options?.storageId) data.append("storageId", String(options.storageId));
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

/* ---- translations (preset-data localization) ---- */
export interface TranslationCandidate {
  code: string;
  source: string;
}
export const listTranslationsApi = (params?: ListQuery) =>
  apiGet<PagedResult<ResourceRecord>>("/system/translations", { params });
/** Preset entities that have no English translation yet; feeds the create form. */
export const listTranslationCandidatesApi = (params?: { keyword?: string; lang?: string }) =>
  apiGet<TranslationCandidate[]>("/system/translations/candidates", { params });
export interface TranslateResult {
  /** Provider that produced the text ("mymemory", "google", or "cache"). */
  provider: string;
  text: string;
  cached: boolean;
}
/**
 * Machine-translates a preset text into another language.
 *
 * Both language columns of the translations page carry a translate button, so
 * either side can be the source: `source` defaults to Chinese and `target` to
 * English. It is deliberately a separate call rather than part of the save — the
 * operator can still correct the result, and a slow or blocked translation
 * service never blocks writing the record.
 */
export const translatePresetTextApi = (payload: {
  text: string;
  source?: string;
  target?: string;
}) => apiPost<TranslateResult>("/system/translations/translate", payload);
/**
 * Drops one entity's translation, so it falls back to the Chinese source. The
 * id a row shows is a display key (the list is one row per preset entity), so
 * the code is what actually addresses it; the path id only satisfies the route
 * shape. `lang` names the target language of the row; left out the backend
 * resolves the primary target.
 */
export const deleteTranslationApi = (
  id: number,
  code: string,
  lang?: string,
) => apiDelete<void>(`/system/translations/${id}`, { params: { code, lang } });
/**
 * Deletes every translation of one entity in one request, whatever language
 * it was filed under. The management page lists one row per entity, so that
 * row's delete action must not leave other languages behind. The id is only a
 * display key — the code is what addresses the row.
 */
export const deleteAllTranslationsApi = (id: number, code: string) =>
  apiDelete<void>(`/system/translations/${id}`, {
    params: { code, all: true },
  });
/**
 * Deletes every translation filed under one code. The management page lists
 * preset entities by code rather than by the synthetic numeric id, so this is
 * the delete action it uses.
 */
export const deleteTranslationByCodeApi = (code: string) =>
  // The code is also a query parameter: codes contain dots
  // (`menu.dashboard`, `dict.user_sex.male`), and a path segment can lose the part
  // after the last dot. The query value is the one the handler trusts.
  apiDelete<void>(`/system/translations/code/${encodeURIComponent(code)}`, {
    params: { code },
  });
/** Per-target-language completion over the preset catalog. */
export interface TranslationLanguageStat {
  lang: string;
  total: number;
  translated: number;
  /** Translations whose source text changed after they were saved. */
  stale: number;
}
/** The source language plus every target with its completion stats. */
export const listTranslationLanguagesApi = () =>
  apiGet<{ source: string; targets: TranslationLanguageStat[] }>(
    "/system/translations/languages",
  );
/**
 * Downloads one XLSX workbook with a sheet per target language. Each sheet has
 * the columns code / source / value, so it can be edited and imported
 * straight back.
 */
export async function exportTranslationsApi(params?: { namespace?: string }) {
  const response = await requestClient.get<Blob>("/system/translations/export", {
    params,
    responseType: "blob",
  });
  const url = URL.createObjectURL(response.data);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = "translations.xlsx";
  anchor.click();
  URL.revokeObjectURL(url);
}
/** Feeds the exported workbook back in; reports imported/skipped rows. */
export const importTranslationsApi = (file: File) => {
  const data = new FormData();
  data.append("file", file);
  return apiPost<{ imported: number; skipped: number }>(
    "/system/translations/import",
    data,
  );
};
/** Deletes translation rows whose preset entity no longer exists. */
export const purgeOrphansApi = () =>
  apiPost<{ removed: number }>("/system/translations/purge-orphans");
