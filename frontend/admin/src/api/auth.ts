import { apiGet, apiPost, apiPut, rawClient } from './request';
import type { AdminUserInfo, ApiEnvelope, MenuRoute } from '@/types';

export interface LoginInput {
  captchaCode?: string;
  captchaId?: string;
  deviceId?: string;
  deviceName?: string;
  password: string;
  username: string;
}
export interface TokenResult { accessToken: string; expiresIn: number; refreshExpiresIn: number; tokenType: 'Bearer' }
export type CaptchaKind = 'slide' | 'click' | 'rotate';
export interface CaptchaIssueResult {
  captchaId: string;
  captchaType: CaptchaKind;
  imageBase64: string;
  pieceBase64: string;
  width: number;
  height: number;
  pieceSize: number;
  pieceTop: number;
  /** Only set for the click captcha: how many characters must be clicked. */
  challengeLen?: number;
  expiresIn: number;
}
/** Public login policy from GET /auth/login-challenge (includes security.login.lockMinutes). */
export interface LoginChallengeResult { captchaRequired: boolean; lockMinutes?: number }

export const loginApi = (data: LoginInput) => apiPost<TokenResult>('/auth/login', data);
export const switchTenantApi = (tenantId: number) => apiPost<TokenResult>('/auth/switch-tenant', { tenantId });
export const issueCaptchaApi = () => apiGet<CaptchaIssueResult>('/auth/captcha');
export const loginChallengeApi = (username: string) =>
  apiGet<LoginChallengeResult>('/auth/login-challenge', { params: { username } });
export const getAccessCodesApi = () => apiGet<string[]>('/auth/codes');
export const getMenusApi = () => apiGet<MenuRoute[]>('/auth/menus');
export const getUserInfoApi = () => apiGet<AdminUserInfo>('/auth/profile');
export const updateProfileApi = (data: {
  avatarFileId?: number;
  bio?: string;
  birthday?: string;
  gender?: number;
  nickname: string;
}) => apiPut<void>('/auth/profile', data);
/** Login-only avatar upload for 个人中心 — does not need system:file:upload. */
export async function uploadAvatarApi(file: Blob | File) {
  const data = new FormData();
  data.append('file', file);
  return apiPost<{ id: number; success: boolean; url?: string }>('/auth/avatar', data);
}
export const sendContactCodeApi = (data: { channel: 'email' | 'mobile'; target: string }) =>
  apiPost<{ expiresIn: number; success: boolean }>('/auth/contact/send-code', data);
export const updateEmailApi = (data: { code: string; email: string }) =>
  apiPut<{ success: boolean }>('/auth/email', data);
export const updateMobileApi = (data: { code: string; mobile: string }) =>
  apiPut<{ success: boolean }>('/auth/mobile', data);
export const changePasswordApi = (data: { newPassword: string; oldPassword: string }) => apiPost<{ reloginRequired?: boolean; success: boolean }>('/auth/change-password', data);
export const verifyPasswordApi = (data: { password: string }) => apiPost<{ success: boolean }>('/auth/verify-password', data);
export const publicAuthProvidersApi = () => apiGet<Array<Record<string, unknown>>>('/auth/providers');
export interface TenantContext {
  name: string;
  resolved: boolean;
  slug: string;
  tenantId: number;
}
export const getTenantContextApi = () => apiGet<TenantContext>('/auth/tenant-context');
export const startOAuthApi = (id: number, returnPath = '/auth/oauth-callback') => apiGet<{ authorizationUrl: string }>(`/auth/oauth/${id}/start`, { params: { returnPath } });
export const exchangeOAuthApi = (code: string) => apiPost<TokenResult>('/auth/oauth/exchange', { code });

export async function refreshTokenApi() {
  const response = await rawClient.post<ApiEnvelope<TokenResult>>('/auth/refresh');
  return response.data.data;
}
export async function logoutApi() {
  // Same as refresh: rely on the HttpOnly refresh cookie (withCredentials).
  // The route is public so logout still revokes the online session when the
  // access token has already expired or was never attached to this client.
  await rawClient.post('/auth/logout');
}

