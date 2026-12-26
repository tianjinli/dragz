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

  it('交换授权期间显示处理中状态，不出现确认按钮', () => {
    mocks.exchangeOAuthApi.mockReturnValueOnce(new Promise(() => undefined));
    mocks.search = '?code=exchange-code';
    const { container } = render(<OAuthCallbackPage />);
    expect(screen.getByText('正在处理授权结果')).toBeInTheDocument();
    expect(screen.getByText('正在完成授权，请稍候…')).toBeInTheDocument();
    expect(container.querySelector('.auth-oauth-result-card.is-processing')).not.toBeNull();
    expect(container.querySelector('.auth-oauth-result-progress')).not.toBeNull();
    expect(screen.queryByRole('button', { name: '确认返回' })).toBeNull();
    expect(mocks.navigate).not.toHaveBeenCalled();
  });

  it('个人中心发起的绑定（from=profile）成功后停留在结果页，展示去向并确认后跳回个人中心', async () => {
    mocks.search = '?from=profile&code=exchange-code';
    const { container } = render(<OAuthCallbackPage />);
    await waitFor(() => expect(mocks.exchangeOAuthApi).toHaveBeenCalledWith('exchange-code'));
    expect(await screen.findByText('授权成功')).toBeInTheDocument();
    expect(screen.getByText('社交账号授权已完成，点击下方按钮继续。')).toBeInTheDocument();
    expect(screen.getByText('个人中心')).toBeInTheDocument();
    expect(container.querySelector('.auth-oauth-result-card.is-success')).not.toBeNull();
    expect(mocks.navigate).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: '确认返回' }));
    expect(mocks.navigate).toHaveBeenCalledWith('/profile', { replace: true });
  });

  it('普通第三方登录成功后展示社交身份与登录账号，确认才跳到工作台', async () => {
    mocks.exchangeOAuthApi.mockResolvedValueOnce({
      accessToken: 'token',
      identity: {
        providerType: 'github',
        externalUsername: 'octocat',
        externalEmail: 'octo@example.com',
        username: 'admin',
        nickname: 'Admin',
      },
    });
    mocks.search = '?code=exchange-code';
    const { container } = render(<OAuthCallbackPage />);
    await waitFor(() => expect(mocks.exchangeOAuthApi).toHaveBeenCalledWith('exchange-code'));
    expect(await screen.findByText('授权成功')).toBeInTheDocument();
    expect(screen.getByText('社交身份')).toBeInTheDocument();
    expect(screen.getByText('GitHub')).toBeInTheDocument();
    expect(screen.getByText('octocat')).toBeInTheDocument();
    expect(screen.getByText('登录账号')).toBeInTheDocument();
    expect(screen.getByText('admin（Admin）')).toBeInTheDocument();
    expect(screen.getByText('工作台')).toBeInTheDocument();
    expect(container.querySelector('.auth-oauth-result-card.is-success')).not.toBeNull();
    expect(mocks.navigate).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: '确认返回' }));
    expect(mocks.navigate).toHaveBeenCalledWith('/analytics', { replace: true });
  });

  it('社交身份缺省外部用户名时回退到邮箱，昵称与账号同名时不重复显示', async () => {
    mocks.exchangeOAuthApi.mockResolvedValueOnce({
      accessToken: 'token',
      identity: {
        providerType: 'google',
        externalEmail: 'alice@example.com',
        username: 'alice',
        nickname: 'alice',
      },
    });
    mocks.search = '?code=exchange-code';
    render(<OAuthCallbackPage />);
    expect(await screen.findByText('alice@example.com')).toBeInTheDocument();
    expect(screen.getByText('Google')).toBeInTheDocument();
    expect(screen.getByText('alice')).toBeInTheDocument();
    expect(screen.queryByText('alice（alice）')).toBeNull();
  });

  it('结果中没有身份摘要时身份行显示占位，仍保留三行结构', async () => {
    mocks.search = '?code=exchange-code';
    const { container } = render(<OAuthCallbackPage />);
    expect(await screen.findByText('授权成功')).toBeInTheDocument();
    expect(container.querySelectorAll('.auth-oauth-result-detail-row')).toHaveLength(3);
    expect(container.querySelectorAll('.auth-oauth-result-identity-placeholder')).toHaveLength(2);
    expect(container.querySelector('.auth-oauth-result-destination')).not.toBeNull();
  });

  it('校验失败时展示服务端消息，确认后返回登录页', async () => {
    mocks.exchangeOAuthApi.mockRejectedValueOnce({
      response: { data: { code: 40112, message: '授权已过期，请重新登录' } },
    });
    mocks.search = '?code=expired-code';
    const { container } = render(<OAuthCallbackPage />);
    expect(await screen.findByText('授权已过期，请重新登录')).toBeInTheDocument();
    expect(screen.getByText('授权未完成，确认返回后可重新尝试。')).toBeInTheDocument();
    expect(screen.getByText('登录页')).toBeInTheDocument();
    expect(container.querySelector('.auth-oauth-result-card.is-error')).not.toBeNull();
    // Success and error share the same 3-row skeleton so the panel never jumps.
    expect(container.querySelectorAll('.auth-oauth-result-detail-row')).toHaveLength(3);
    expect(container.querySelectorAll('.auth-oauth-result-identity-placeholder')).toHaveLength(2);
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
