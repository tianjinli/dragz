import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { message } from 'antd';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { SocialProvider } from '@/api/auth';
import { ConnectionsSettings } from './ConnectionsSettings';

const mocks = vi.hoisted(() => ({
  listMyIdentitiesApi: vi.fn(),
  startOAuthApi: vi.fn(),
  unbindIdentityApi: vi.fn(),
}));

vi.mock('@/api/auth', () => ({
  listMyIdentitiesApi: mocks.listMyIdentitiesApi,
  startOAuthApi: mocks.startOAuthApi,
  unbindIdentityApi: mocks.unbindIdentityApi,
}));

vi.mock('antd', async (importOriginal) => {
  const actual = await importOriginal<typeof import('antd')>();
  return {
    ...actual,
    message: { ...actual.message, error: vi.fn(), success: vi.fn() },
  };
});

const providers: SocialProvider[] = [
  {
    enabled: true,
    id: 1,
    name: '公司 GitHub',
    providerType: 'github',
    remark: '绑定后可用 GitHub 账号快捷登录',
    sort: 0,
  },
  { enabled: false, id: 2, name: '内部应用', providerType: 'wecom', remark: '', sort: 1 },
];

describe('ConnectionsSettings', () => {
  beforeEach(() => {
    mocks.listMyIdentitiesApi.mockReset().mockResolvedValue([
      {
        boundAt: '2026-01-02T03:04:05Z',
        externalEmail: 'alice@example.com',
        externalUsername: 'alice-gh',
        id: 11,
        lastLoginAt: '2026-01-03T03:04:05Z',
        providerId: 1,
        providerName: 'GitHub',
        providerType: 'github',
      },
    ]);
    mocks.startOAuthApi.mockReset().mockResolvedValue({ authorizationUrl: 'https://example.com/auth' });
    mocks.unbindIdentityApi.mockReset().mockResolvedValue(undefined);
    vi.mocked(message.success).mockClear();
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it('lists every configured provider with its bound state', async () => {
    render(<ConnectionsSettings providers={providers} />);

    expect(screen.getByRole('heading', { name: '社交绑定' })).toBeInTheDocument();
    await waitFor(() => expect(screen.getByText(/alice-gh/)).toBeInTheDocument());
    // Rows are titled by vendor type, never by the admin-chosen display name.
    expect(screen.getAllByText('GitHub').length).toBeGreaterThan(0);
    expect(screen.getAllByText('企业微信').length).toBeGreaterThan(0);
    expect(screen.queryByText('公司 GitHub')).toBeNull();
    expect(screen.queryByText('内部应用')).toBeNull();
    // Bound provider exposes 解绑, the unbound one exposes 绑定.
    expect(screen.getByRole('button', { name: '解绑' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '绑定' })).toBeInTheDocument();
  });

  it('renders the bound card with the badge beside the name and one meta line', async () => {
    render(<ConnectionsSettings providers={providers} />);

    await waitFor(() => expect(screen.getByText(/alice-gh/)).toBeInTheDocument());
    const card = screen.getByText(/alice-gh/).closest('li');
    expect(card).toHaveClass('settings-connection-row');
    const badge = card?.querySelector('.settings-connection-status');
    expect(badge).toHaveTextContent('已绑定');
    // The badge sits in the title row beside the vendor name.
    expect(badge?.closest('.settings-connection-title')).not.toBeNull();
    // Bound meta is a single "@account · 绑定于 …" line; no detail block.
    const meta = card?.querySelector('.settings-connection-meta');
    expect(meta?.textContent).toContain('@alice-gh');
    expect(meta?.textContent).toContain('绑定于');
    expect(card?.querySelector('.settings-connection-details')).toBeNull();
  });

  it('uses a fixed hint for unbound providers, ignoring the admin remark', async () => {
    // No identity for either provider: the configured remark must NOT leak
    // into the personal center; both rows show the generic bind hint.
    mocks.listMyIdentitiesApi.mockResolvedValue([]);
    render(<ConnectionsSettings providers={providers} />);

    await waitFor(() =>
      expect(screen.getByText('绑定后可使用 GitHub 账号快捷登录')).toBeInTheDocument(),
    );
    expect(screen.queryByText('绑定后可用 GitHub 账号快捷登录')).toBeNull();
  });

  it('shows the configured display name when hovering the vendor name', async () => {
    render(<ConnectionsSettings providers={providers} />);

    await waitFor(() => expect(screen.getByText(/alice-gh/)).toBeInTheDocument());
    const vendorName = screen.getAllByText('GitHub').find((el) => el.classList.contains('settings-connection-name'));
    expect(vendorName).toBeDefined();
    fireEvent.mouseEnter(vendorName as HTMLElement);
    expect(await screen.findByRole('tooltip')).toHaveTextContent('公司 GitHub');
  });

  it('disables the bind action when the provider is disabled', async () => {
    render(<ConnectionsSettings providers={providers} />);

    await waitFor(() => expect(screen.getByText(/alice-gh/)).toBeInTheDocument());
    expect(screen.getByText('该社交配置已停用，暂不可绑定')).toBeInTheDocument();
    const bind = screen.getByRole('button', { name: '绑定' });
    expect(bind).toBeDisabled();
    fireEvent.click(bind);
    expect(mocks.startOAuthApi).not.toHaveBeenCalled();
  });

  it('unbinds after confirmation and reloads the list', async () => {
    render(<ConnectionsSettings providers={providers} />);

    await waitFor(() => expect(screen.getByText(/alice-gh/)).toBeInTheDocument());
    fireEvent.click(screen.getByRole('button', { name: '解绑' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: /解\s*绑/ }));

    await waitFor(() => expect(mocks.unbindIdentityApi).toHaveBeenCalledWith(11));
    await waitFor(() => expect(mocks.listMyIdentitiesApi).toHaveBeenCalledTimes(2));
    expect(message.success).toHaveBeenCalled();
  });
});
