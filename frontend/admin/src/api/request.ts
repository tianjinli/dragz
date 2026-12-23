import axios, { AxiosError, type AxiosRequestConfig, type InternalAxiosRequestConfig } from 'axios';
import { message } from 'antd';
import i18n from '@/i18n';
import { useAccessStore } from '@/stores/access';
import { useLocaleStore } from '@/stores/locale';
import { usePreferencesStore } from '@/stores/preferences';
import type { ApiEnvelope } from '@/types';
import { acquireAccessToken } from '@/utils/auth-sync';

const baseURL = import.meta.env.VITE_GLOB_API_URL || '/api';
/** Business code for "initial password must be changed" (backend CodePasswordChangeRequired). */
const CODE_PASSWORD_CHANGE_REQUIRED = 40302;
/** Business code for "not a member of the claimed tenant" (backend CodeTenantForbidden). */
const CODE_TENANT_FORBIDDEN = 40320;

export const rawClient = axios.create({ baseURL, timeout: 30_000, withCredentials: true });
export const requestClient = axios.create({ baseURL, timeout: 30_000, withCredentials: true });

/**
 * Request config plus the flags this layer understands. `silent` suppresses the
 * global error toast for optional reads whose caller already has a fallback.
 */
export type ApiRequestConfig = AxiosRequestConfig & { silent?: boolean };

type RetriableConfig = InternalAxiosRequestConfig & {
  _retried?: boolean;
  /**
   * Suppress the global error toast for this request. Used by optional reads
   * (e.g. an optional resource that may not exist) whose caller already
   * has a fallback and must not nag the operator.
   */
  silent?: boolean;
};

let isRefreshing = false;
let refreshTokenQueue: Array<(token: string | null) => void> = [];
let loginExpiredDispatched = false;
let notFoundHandler: ((url?: string) => void) | null = null;
const recentErrorKeys = new Map<string, number>();
const pendingGetRequests = new Map<string, Promise<unknown>>();

/**
 * A 404 on a plugin-owned route means the server stopped serving that plugin
 * while this tab still thinks it is enabled. The plugin-sync layer registers a
 * throttled handler here to reconcile enablement without creating a dependency
 * cycle between the HTTP client and the stores.
 */
export function registerNotFoundHandler(handler: (url?: string) => void) {
  notFoundHandler = handler;
}

function isSuccess(code: number) {
  return code === 0;
}

function isPublicAuthEndpoint(url?: string) {
  if (!url) return false;
  return (
    url.startsWith('/auth/login') ||
    url.startsWith('/auth/captcha') ||
    url.startsWith('/auth/login-challenge') ||
    url.startsWith('/auth/refresh') ||
    url.startsWith('/auth/providers') ||
    url.startsWith('/auth/oauth/') ||
    url.startsWith('/auth/tenant-context') ||
    // Signup and invite previews are resolved before any session exists. A 401
    // here would send the interceptor into a refresh loop that can never win.
    url.startsWith('/auth/signup-status') ||
    url.startsWith('/auth/register') ||
    url.startsWith('/auth/invites/')
  );
}

/** Refresh/bootstrap 401s and login failures stay silent here: callers surface their own errors. */
function shouldSilentPublicAuthError(status?: number, url?: string) {
  // LoginPage renders every login failure itself (lock countdown, captcha refresh,
  // keeping typed credentials). Letting the interceptor also toast would show two.
  // The OAuth bind page likewise shows its own authToast over the submit button.
  if (url === '/auth/login' || url === '/auth/tenant-context' || url === '/auth/oauth/bind') return true;
  // The signup and invite pages own their error display: an invalid or expired
  // invite is an expected outcome there, not an unexpected request failure.
  if (url?.startsWith('/auth/register') || url?.startsWith('/auth/invites/')) return true;
  return status === 401 && isPublicAuthEndpoint(url);
}

function showErrorOnce(text: string) {
  const now = Date.now();
  const last = recentErrorKeys.get(text) || 0;
  if (now - last < 1500) return;
  recentErrorKeys.set(text, now);
  void message.error({ content: text, key: `req-err:${text}` });
}

function stableStringify(value: unknown): string {
  if (value === null || typeof value !== 'object') return JSON.stringify(value);
  if (Array.isArray(value)) return `[${value.map(stableStringify).join(',')}]`;
  const object = value as Record<string, unknown>;
  return `{${Object.keys(object).sort().map((key) => `${JSON.stringify(key)}:${stableStringify(object[key])}`).join(',')}}`;
}

function getRequestKey(url: string, config?: AxiosRequestConfig) {
  const params = config?.params === undefined ? '' : stableStringify(config.params);
  return `${url}?${params}`;
}

function flushRefreshQueue(token: string | null) {
  const queue = refreshTokenQueue;
  refreshTokenQueue = [];
  queue.forEach((resolve) => resolve(token));
}

function dispatchLoginExpiredOnce() {
  if (loginExpiredDispatched) return;
  loginExpiredDispatched = true;
  const { preferences } = usePreferencesStore.getState();
  window.dispatchEvent(new CustomEvent('admin:login-expired', { detail: preferences.app.loginExpiredMode }));
  window.setTimeout(() => {
    loginExpiredDispatched = false;
  }, 2000);
}

async function refreshAccessToken(): Promise<string | null> {
  try {
    // Share the refresh across tabs: /auth/refresh rotates the cookie strictly
    // and revokes the family on reuse, so concurrent calls log users out.
    const acquired = await acquireAccessToken(async () => {
      const response = await rawClient.post<ApiEnvelope<{ accessToken: string }>>('/auth/refresh');
      return response.data.data.accessToken;
    });
    if (acquired.fromPeer) useAccessStore.getState().adoptAccessToken(acquired.token);
    else useAccessStore.getState().setAccessToken(acquired.token);
    return acquired.token;
  } catch {
    const mode = usePreferencesStore.getState().preferences.app.loginExpiredMode;
    // Modal mode keeps the session so the inline re-login can succeed; page mode clears immediately.
    if (mode !== 'modal') useAccessStore.getState().clear();
    dispatchLoginExpiredOnce();
    return null;
  }
}

requestClient.interceptors.request.use((config) => {
  const token = useAccessStore.getState().accessToken;
  if (token) config.headers.Authorization = `Bearer ${token}`;
  config.headers['Accept-Language'] = useLocaleStore.getState().locale;
  return config;
});

requestClient.interceptors.response.use(
  (response) => {
    if (response.config.responseType === 'blob') return response;
    const envelope = response.data as ApiEnvelope<unknown>;
    if (envelope && typeof envelope.code === 'number') {
      if (isSuccess(envelope.code)) return envelope.data as never;
      const text = envelope.message || i18n.t('requestFailed');
      if (!(response.config as RetriableConfig).silent) showErrorOnce(text);
      return Promise.reject(new Error(text));
    }
    return response.data;
  },
  async (error: AxiosError<ApiEnvelope<unknown>>) => {
    const original = error.config as RetriableConfig | undefined;
    const status = error.response?.status;
    const enableRefresh = usePreferencesStore.getState().preferences.app.enableRefreshToken;

    const businessCode = error.response?.data?.code;
    // Membership can disappear while an access token still claims that tenant
    // (member removed). Refresh re-derives another membership — or fails when
    // the tenant-scoped refresh row was revoked, which surfaces login-expired.
    const shouldRefreshSession =
      original &&
      !original._retried &&
      !isPublicAuthEndpoint(original.url) &&
      enableRefresh &&
      (status === 401 || businessCode === CODE_TENANT_FORBIDDEN);

    if (shouldRefreshSession) {
      original._retried = true;

      if (isRefreshing) {
        const token = await new Promise<string | null>((resolve) => {
          refreshTokenQueue.push(resolve);
        });
        if (!token) return Promise.reject(error);
        if (businessCode === CODE_TENANT_FORBIDDEN) {
          window.location.reload();
          return Promise.reject(error);
        }
        original.headers.Authorization = `Bearer ${token}`;
        return requestClient.request(original);
      }

      isRefreshing = true;
      const token = await refreshAccessToken();
      isRefreshing = false;
      flushRefreshQueue(token);

      if (!token) {
        showErrorOnce(error.response?.data?.message || error.message || i18n.t('requestFailed'));
        return Promise.reject(error);
      }

      // Tenant claim changed (or cleared). Reload so menus/profile match the
      // new membership set instead of retrying under a stale shell.
      if (businessCode === CODE_TENANT_FORBIDDEN) {
        window.location.reload();
        return Promise.reject(error);
      }

      original.headers.Authorization = `Bearer ${token}`;
      return requestClient.request(original);
    }

    if (status === 404 && original?.url && !isPublicAuthEndpoint(original.url)) {
      notFoundHandler?.(original.url);
    }

    const text = error.response?.data?.message || error.message || i18n.t('requestFailed');
    const code = businessCode;
    if (code === CODE_PASSWORD_CHANGE_REQUIRED) {
      // The backend may set the flag after this tab loaded its profile (e.g.
      // an admin reset the password). Reflect it in the store so the global
      // modal opens, and keep the message inside the modal instead of a toast.
      const access = useAccessStore.getState();
      if (access.userInfo && !access.userInfo.mustChangePassword) {
        access.setUserInfo({ ...access.userInfo, mustChangePassword: true });
      }
    } else if (!original?.silent && !shouldSilentPublicAuthError(status, original?.url)) {
      showErrorOnce(text);
    }
    return Promise.reject(error);
  },
);

export async function apiGet<T>(url: string, config?: ApiRequestConfig): Promise<T> {
  if (config?.responseType === 'blob') return requestClient.get(url, config) as Promise<T>;
  const key = getRequestKey(url, config);
  const pending = pendingGetRequests.get(key);
  if (pending) return pending as Promise<T>;
  const request = (requestClient.get(url, config) as Promise<T>).finally(() => {
    pendingGetRequests.delete(key);
  });
  pendingGetRequests.set(key, request);
  return request;
}

/**
 * Deduped GETs carry no language in their key, so an in-flight one would be
 * reused for the post-switch refetch and hand back text in the old language.
 */
export function dropPendingGetDedupes() {
  pendingGetRequests.clear();
}
export async function apiPost<T>(url: string, data?: unknown, config?: ApiRequestConfig): Promise<T> {
  return requestClient.post(url, data, config) as Promise<T>;
}
export async function apiPut<T>(url: string, data?: unknown, config?: ApiRequestConfig): Promise<T> {
  return requestClient.put(url, data, config) as Promise<T>;
}
export async function apiDelete<T>(url: string, config?: ApiRequestConfig): Promise<T> {
  return requestClient.delete(url, config) as Promise<T>;
}
