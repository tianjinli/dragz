import { apiDelete, apiGet, apiPost, apiPut, rawClient } from './request';
import type { AdminUserInfo, ApiEnvelope, MenuRoute } from '@/types';

export interface LoginInput {
  captchaCode?: string;
  captchaId?: string;
  deviceId?: string;
  deviceName?: string;
  password: string;
  username: string;
}
interface TokenResult { accessToken: string; expiresIn: number; refreshExpiresIn: number; tokenType: 'Bearer' }
/** Who signed in, attached to the OAuth exchange result for the confirmation page. */
export interface OAuthExchangeIdentity {
  providerType: string;
  externalUsername?: string;
  externalEmail?: string;
  externalUserId?: string;
  username: string;
  nickname?: string;
}
export interface OAuthExchangeResult extends TokenResult {
  identity?: OAuthExchangeIdentity;
}
export type CaptchaKind = 'slide' | 'click' | 'rotate';
interface CaptchaIssueResult {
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
interface LoginChallengeResult { captchaRequired: boolean; lockMinutes?: number }

export const loginApi = (data: LoginInput) => apiPost<TokenResult>('/auth/login', data);
export const switchTenantApi = (tenantId: number) => apiPost<TokenResult>('/auth/switch-tenant', { tenantId });
export const issueCaptchaApi = () => apiGet<CaptchaIssueResult>('/auth/captcha');
export const loginChallengeApi = (username: string) =>
  apiGet<LoginChallengeResult>('/auth/login-challenge', { params: { username } });
export const getAccessCodesApi = () => apiGet<string[]>('/auth/codes');
export const getMenusApi = () => apiGet<MenuRoute[]>('/auth/menus');
/**
 * Login-only list of enabled plugin IDs, used to hide plugin-contributed UI.
 * Silent: an older server without this route should not break the whole
 * bootstrap; the empty result simply hides plugin widgets until it upgrades.
 */
export const getEnabledPluginsApi = () => apiGet<string[]>('/auth/plugins', { silent: true });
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
interface TenantContext {
  name: string;
  resolved: boolean;
  slug: string;
  tenantId: number;
}
export const getTenantContextApi = () => apiGet<TenantContext>('/auth/tenant-context');
export const startOAuthApi = (id: number, returnPath = '/auth/oauth-callback') => apiGet<{ authorizationUrl: string }>(`/auth/oauth/${id}/start`, { params: { returnPath } });
export const exchangeOAuthApi = (code: string) => apiPost<OAuthExchangeResult>('/auth/oauth/exchange', { code });
/**
 * Manual binding: swaps a one-time bindToken (issued by the callback when the
 * external identity is unbound) plus existing account credentials for a full
 * session. The identity lands on the account the credentials belong to.
 */
export const bindOAuthApi = (data: { bindToken: string; deviceName?: string; password: string; username: string }) =>
  apiPost<TokenResult>('/auth/oauth/bind', data);
/** One binding row for the personal center's "社交绑定" block. */
export interface OAuthIdentity {
  boundAt: string;
  externalEmail: string;
  externalUsername: string;
  id: number;
  lastLoginAt: string | null;
  providerId: number;
  providerName: string;
  providerType: string;
}
export const listMyIdentitiesApi = () => apiGet<OAuthIdentity[]>('/auth/identities');
export const unbindIdentityApi = (id: number) => apiDelete<void>(`/auth/identities/${id}`);
/** One configured social sign-in entry, disabled ones included, for 社交绑定. */
export interface SocialProvider {
  enabled: boolean;
  id: number;
  name: string;
  remark: string;
  providerType: string;
  sort: number;
}
export const listSocialProvidersApi = () => apiGet<SocialProvider[]>('/auth/social-providers');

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

