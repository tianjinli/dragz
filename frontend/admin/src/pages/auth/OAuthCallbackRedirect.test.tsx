import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { OAuthCallbackPage } from './AuthPages';

const mocks = vi.hoisted(() => ({
  exchangeOAuthApi: vi.fn(),
  setAccessToken: vi.fn(),
  loadAccess: vi.fn(),
  navigate: vi.fn(),
  search: '',
}));

vi.mock('@/api/auth', () => ({
  bindOAuthApi: vi.fn(),
  exchangeOAuthApi: mocks.exchangeOAuthApi,
  getTenantContextApi: vi.fn(),
  issueCaptchaApi: vi.fn(),
  loginChallengeApi: vi.fn(),
  publicAuthProvidersApi: vi.fn(),
  startOAuthApi: vi.fn(),
}));

vi.mock('@/components/auth/AuthToast', () => ({
  authToast: { error: vi.fn(), success: vi.fn(), clear: vi.fn() },
  AuthLoginActionSurface: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

vi.mock('@/layout/AuthLayout', () => ({
  AuthLayout: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  AuthTitle: () => <div />,
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: { getState: () => ({ loadAccess: mocks.loadAccess }) },
}));

vi.mock('@/stores/access', () => ({
  useAccessStore: {
    getState: () => ({
      setAccessToken: mocks.setAccessToken,
      userInfo: { homePath: '/analytics', tenants: [{ id: 1 }] },
    }),
  },
}));

vi.mock('react-router-dom', () => ({
  useLocation: () => ({ search: mocks.search }),
  useNavigate: () => mocks.navigate,
}));

describe('OAuthCallbackPage 授权结果需确认后返回', () => {
  beforeEach(() => {
    mocks.exchangeOAuthApi.mockReset().mockResolvedValue({ accessToken: 'token' });
    mocks.loadAccess.mockReset().mockResolvedValue(undefined);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('个人中心发起的绑定（from=profile）成功后停留在结果页，确认后跳回个人中心', async () => {
    mocks.search = '?from=profile&code=exchange-code';
    render(<OAuthCallbackPage />);
    await waitFor(() => expect(mocks.exchangeOAuthApi).toHaveBeenCalledWith('exchange-code'));
    expect(await screen.findByText('授权成功')).toBeInTheDocument();
    expect(mocks.navigate).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: '确认返回' }));
    expect(mocks.navigate).toHaveBeenCalledWith('/profile', { replace: true });
  });

  it('普通第三方登录成功后确认才跳到工作台', async () => {
    mocks.search = '?code=exchange-code';
    render(<OAuthCallbackPage />);
    await waitFor(() => expect(mocks.exchangeOAuthApi).toHaveBeenCalledWith('exchange-code'));
    expect(await screen.findByText('授权成功')).toBeInTheDocument();
    expect(mocks.navigate).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: '确认返回' }));
    expect(mocks.navigate).toHaveBeenCalledWith('/analytics', { replace: true });
  });

  it('校验失败时展示服务端消息，确认后返回登录页', async () => {
    mocks.exchangeOAuthApi.mockRejectedValueOnce({
      response: { data: { code: 40112, message: '授权已过期，请重新登录' } },
    });
    mocks.search = '?code=expired-code';
    render(<OAuthCallbackPage />);
    expect(await screen.findByText('授权已过期，请重新登录')).toBeInTheDocument();
    expect(mocks.navigate).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: '确认返回' }));
    expect(mocks.navigate).toHaveBeenCalledWith('/auth/login', { replace: true });
  });

  it('缺少授权码时展示错误并可确认返回个人中心', async () => {
    mocks.search = '?from=profile';
    render(<OAuthCallbackPage />);
    expect(await screen.findByText('缺少授权码')).toBeInTheDocument();
    expect(mocks.exchangeOAuthApi).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: '确认返回' }));
    expect(mocks.navigate).toHaveBeenCalledWith('/profile', { replace: true });
  });
});
