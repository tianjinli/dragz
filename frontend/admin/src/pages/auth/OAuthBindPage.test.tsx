import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { OAuthCallbackPage } from './AuthPages';

const mocks = vi.hoisted(() => ({
  bindOAuthApi: vi.fn(),
  authToastError: vi.fn(),
  loadAccess: vi.fn(),
  setAccessToken: vi.fn(),
  navigate: vi.fn(),
}));

vi.mock('@/api/auth', () => ({
  bindOAuthApi: mocks.bindOAuthApi,
  exchangeOAuthApi: vi.fn(),
  getTenantContextApi: vi.fn(),
  issueCaptchaApi: vi.fn(),
  loginChallengeApi: vi.fn(),
  publicAuthProvidersApi: vi.fn(),
  startOAuthApi: vi.fn(),
}));

vi.mock('@/components/auth/AuthToast', () => ({
  authToast: { error: mocks.authToastError, success: vi.fn(), clear: vi.fn() },
  AuthLoginActionSurface: ({ children }: { children: React.ReactNode }) => <div data-testid="auth-action-surface">{children}</div>,
}));

// Keep the real AuthTitle markup so we can assert the card/title structure the
// login page uses; only swap the layout shell and stores.
vi.mock('@/layout/AuthLayout', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/layout/AuthLayout')>();
  return {
    AuthLayout: ({ children }: { children: React.ReactNode }) => <div data-testid="auth-layout">{children}</div>,
    AuthTitle: actual.AuthTitle,
  };
});

vi.mock('@/stores/auth', () => ({
  useAuthStore: { getState: () => ({ loadAccess: mocks.loadAccess }) },
}));

vi.mock('@/stores/access', () => ({
  useAccessStore: { getState: () => ({ setAccessToken: mocks.setAccessToken, userInfo: { homePath: '/analytics' } }) },
}));

vi.mock('react-router-dom', () => ({
  useLocation: () => ({ search: '?bindToken=one-time-token' }),
  useNavigate: () => mocks.navigate,
}));

function fillAndSubmit() {
  fireEvent.change(screen.getByPlaceholderText('请输入用户名'), { target: { value: 'admin' } });
  fireEvent.change(screen.getByPlaceholderText('请输入密码'), { target: { value: 'wrong-pass' } });
  fireEvent.click(screen.getByTestId('oauth-bind-submit'));
}

describe('OAuthBindPanel 复用登录页表单样式', () => {
  beforeEach(() => {
    mocks.bindOAuthApi.mockResolvedValue({ accessToken: 'token' });
    mocks.loadAccess.mockResolvedValue(undefined);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('绑定页复用登录卡片、标题、表单与提交按钮的样式结构', () => {
    render(<OAuthCallbackPage />);
    expect(screen.getByTestId('auth-layout')).toBeInTheDocument();
    expect(document.querySelector('.auth-form-card')).toBeInTheDocument();
    expect(document.querySelector('.auth-form-card .auth-title')).toBeInTheDocument();
    expect(document.querySelector('.auth-form-card .auth-login-form')).toBeInTheDocument();
    const submit = screen.getByTestId('oauth-bind-submit');
    expect(submit).toHaveClass('auth-login-submit');
    expect(submit.closest('.auth-login-form .auth-login-action')).not.toBeNull();
    // Toast surface is the same one the login button uses.
    expect(screen.getByTestId('auth-action-surface')).toBeInTheDocument();
    expect(screen.getByPlaceholderText('请输入用户名')).toBeInTheDocument();
    expect(screen.getByPlaceholderText('请输入密码')).toBeInTheDocument();
  });

  it('绑定失败时用 authToast 显示服务端消息，不带“绑定失败：”前缀', async () => {
    mocks.bindOAuthApi.mockRejectedValueOnce({
      response: { data: { code: 40101, message: '用户名或密码错误' } },
    });
    render(<OAuthCallbackPage />);
    fillAndSubmit();
    await waitFor(() => expect(mocks.authToastError).toHaveBeenCalledWith('用户名或密码错误'));
    expect(mocks.authToastError).not.toHaveBeenCalledWith(expect.stringContaining('绑定失败'));
  });

  it('无服务端消息时回退到不带前缀的本地文案', async () => {
    mocks.bindOAuthApi.mockRejectedValueOnce(new Error('Network Error'));
    render(<OAuthCallbackPage />);
    fillAndSubmit();
    await waitFor(() => expect(mocks.authToastError).toHaveBeenCalledTimes(1));
    expect(mocks.authToastError).toHaveBeenCalledWith('账号或密码错误，或绑定凭据已过期');
  });
});
