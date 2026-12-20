import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  apiGet: vi.fn(),
  apiPost: vi.fn(),
  apiPut: vi.fn(),
  rawPost: vi.fn(),
}));

vi.mock('./request', () => ({
  apiGet: mocks.apiGet,
  apiPost: mocks.apiPost,
  apiPut: mocks.apiPut,
  rawClient: { post: mocks.rawPost },
}));

import {
  changePasswordApi,
  exchangeOAuthApi,
  getAccessCodesApi,
  getMenusApi,
  getTenantContextApi,
  getUserInfoApi,
  issueCaptchaApi,
  loginApi,
  loginChallengeApi,
  logoutApi,
  publicAuthProvidersApi,
  refreshTokenApi,
  sendContactCodeApi,
  startOAuthApi,
  switchTenantApi,
  updateEmailApi,
  updateMobileApi,
  updateProfileApi,
  uploadAvatarApi,
  verifyPasswordApi,
} from './auth';

describe('auth api endpoints', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('posts credentials and tenant switches', () => {
    const credentials = { username: 'admin', password: 'secret', deviceId: 'd1' };
    loginApi(credentials);
    expect(mocks.apiPost).toHaveBeenCalledWith('/auth/login', credentials);

    switchTenantApi(2);
    expect(mocks.apiPost).toHaveBeenCalledWith('/auth/switch-tenant', { tenantId: 2 });
  });

  it('reads the pre-login captcha and challenge policy', () => {
    issueCaptchaApi();
    expect(mocks.apiGet).toHaveBeenCalledWith('/auth/captcha');

    loginChallengeApi('admin');
    expect(mocks.apiGet).toHaveBeenCalledWith('/auth/login-challenge', { params: { username: 'admin' } });
  });

  it('reads profile, codes and menus', () => {
    getAccessCodesApi();
    getMenusApi();
    getUserInfoApi();

    expect(mocks.apiGet).toHaveBeenNthCalledWith(1, '/auth/codes');
    expect(mocks.apiGet).toHaveBeenNthCalledWith(2, '/auth/menus');
    expect(mocks.apiGet).toHaveBeenNthCalledWith(3, '/auth/profile');
  });

  it('updates the profile with a PUT body', () => {
    const data = { nickname: 'Neo', gender: 1 };
    updateProfileApi(data);
    expect(mocks.apiPut).toHaveBeenCalledWith('/auth/profile', data);
  });

  it('uploads the avatar as multipart form data', () => {
    const file = new Blob(['img-bytes'], { type: 'image/png' });
    uploadAvatarApi(file);

    expect(mocks.apiPost).toHaveBeenCalledTimes(1);
    const [url, form] = mocks.apiPost.mock.calls[0];
    expect(url).toBe('/auth/avatar');
    expect(form).toBeInstanceOf(FormData);
    // jsdom wraps the appended blob in a File entry; compare the bytes.
    const stored = form.get('file') as File;
    expect(stored.type).toBe('image/png');
    expect(stored.size).toBe(file.size);
  });

  it('sends contact codes and updates email/mobile/password', () => {
    sendContactCodeApi({ channel: 'email', target: 'a@b.c' });
    expect(mocks.apiPost).toHaveBeenCalledWith('/auth/contact/send-code', { channel: 'email', target: 'a@b.c' });

    updateEmailApi({ code: '123', email: 'a@b.c' });
    expect(mocks.apiPut).toHaveBeenCalledWith('/auth/email', { code: '123', email: 'a@b.c' });

    updateMobileApi({ code: '123', mobile: '13800000000' });
    expect(mocks.apiPut).toHaveBeenCalledWith('/auth/mobile', { code: '123', mobile: '13800000000' });

    changePasswordApi({ oldPassword: 'old', newPassword: 'new' });
    expect(mocks.apiPost).toHaveBeenCalledWith('/auth/change-password', { oldPassword: 'old', newPassword: 'new' });

    verifyPasswordApi({ password: 'pw' });
    expect(mocks.apiPost).toHaveBeenCalledWith('/auth/verify-password', { password: 'pw' });
  });

  it('reads public providers and tenant context', () => {
    publicAuthProvidersApi();
    expect(mocks.apiGet).toHaveBeenCalledWith('/auth/providers');

    getTenantContextApi();
    expect(mocks.apiGet).toHaveBeenCalledWith('/auth/tenant-context');
  });

  it('starts OAuth with a return path and exchanges the code', () => {
    startOAuthApi(3);
    expect(mocks.apiGet).toHaveBeenCalledWith('/auth/oauth/3/start', {
      params: { returnPath: '/auth/oauth-callback' },
    });

    startOAuthApi(3, '/custom/callback');
    expect(mocks.apiGet).toHaveBeenLastCalledWith('/auth/oauth/3/start', {
      params: { returnPath: '/custom/callback' },
    });

    exchangeOAuthApi('code-1');
    expect(mocks.apiPost).toHaveBeenCalledWith('/auth/oauth/exchange', { code: 'code-1' });
  });

  it('refresh and logout ride the raw client on the public refresh cookie', async () => {
    mocks.rawPost.mockResolvedValue({
      data: { code: 0, data: { accessToken: 'tok', expiresIn: 900 } },
    });

    const refreshed = await refreshTokenApi();
    expect(mocks.rawPost).toHaveBeenCalledWith('/auth/refresh');
    expect(refreshed).toEqual({ accessToken: 'tok', expiresIn: 900 });

    await logoutApi();
    expect(mocks.rawPost).toHaveBeenLastCalledWith('/auth/logout');
  });
});
