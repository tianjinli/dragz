import { apiGet, apiPost } from "@/api/request";
import type { ListQuery, PagedResult } from "@/types";
import type { ResourceRecord } from "@/api/system";

/**
 * Notice / message-center endpoints. They belong to the notice plugin
 * (backend/plugins/notice); when the plugin is disabled every call answers
 * 404 and the plugin UI hides itself.
 */

export type { ResourceRecord };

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
