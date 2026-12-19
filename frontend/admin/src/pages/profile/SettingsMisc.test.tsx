import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getMailStatusApi } from '@/api/system';
import type { AdminUserInfo } from '@/types';
import { PasswordSettings } from './PasswordSettings';

const mocks = vi.hoisted(() => ({
  changePasswordApi: vi.fn(),
  sendContactCodeApi: vi.fn(),
  updateEmailApi: vi.fn(),
  loadAccess: vi.fn(),
}));

vi.mock('@/api/auth', () => ({
  changePasswordApi: mocks.changePasswordApi,
  sendContactCodeApi: mocks.sendContactCodeApi,
  updateEmailApi: mocks.updateEmailApi,
}));

const mailStatus = vi.hoisted(() => ({ configured: true }));
vi.mock('@/api/system', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/system')>()),
  getMailStatusApi: vi.fn(async () => ({ configured: mailStatus.configured })),
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: Object.assign(
    (selector: (state: { loadAccess: typeof mocks.loadAccess }) => unknown) =>
      selector({ loadAccess: mocks.loadAccess }),
    { getState: () => ({ logout: vi.fn(), loadAccess: mocks.loadAccess }) },
  ),
}));

vi.mock('react-router-dom', () => ({
  useNavigate: () => vi.fn(),
  useLocation: () => ({ pathname: '/profile', search: '', state: null, key: 'default' }),
}));

const user = {
  avatar: '',
  createdAt: '2026-01-01T00:00:00Z',
  departmentName: '研发部',
  email: 'alice@example.com',
  gender: 0,
  homePath: '/dashboard',
  isSuperAdmin: false,
  lastLoginAt: null,
  mobile: '13800138000',
  mustChangePassword: false,
  passwordChangedAt: '2026-01-03T00:00:00Z',
  passwordMinLength: 8,
  permissions: [],
  nickname: '张三',
  roleNames: ['管理员'],
  roles: ['admin'],
  enabled: true,
  tenantId: 1,
  tenants: [],
  userId: 'U-1001',
  username: 'alice',
} as AdminUserInfo;

describe('profile account security settings', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(getMailStatusApi)
      .mockReset()
      .mockImplementation(async () => ({ configured: mailStatus.configured }));
    mailStatus.configured = true;
    mocks.sendContactCodeApi.mockResolvedValue({ expiresIn: 600, success: true });
    mocks.updateEmailApi.mockResolvedValue({ success: true });
    mocks.loadAccess.mockResolvedValue(undefined);
  });

  afterEach(cleanup);

  it('is titled 账号安全 and lists masked email, mobile and password', () => {
    render(<PasswordSettings user={user} />);

    expect(screen.getByRole('heading', { name: '账号安全' })).toBeInTheDocument();
    expect(screen.getByText('a***e@example.com')).toBeInTheDocument();
    expect(screen.getByText('138****8000')).toBeInTheDocument();
    expect(screen.getByText('暂未开通短信服务，请联系管理员修改')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '修改手机号' })).toBeDisabled();
  });

  it('opens the email edit dialog from the pencil control', async () => {
    render(<PasswordSettings user={user} />);

    fireEvent.click(screen.getByRole('button', { name: '修改邮箱' }));
    expect(await screen.findByRole('dialog')).toBeInTheDocument();
    expect(screen.getByLabelText('新邮箱')).toBeInTheDocument();
    expect(screen.queryByText('name@company.com')).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: '获取验证码' })).toBeInTheDocument();
  });

  it('shows 请输入新邮件 when the new email field is empty', async () => {
    render(<PasswordSettings user={user} />);

    fireEvent.click(screen.getByRole('button', { name: '修改邮箱' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText('新邮箱'), { target: { value: '' } });
    fireEvent.click(within(dialog).getByRole('button', { name: '获取验证码' }));

    expect(await within(dialog).findByText('请输入新邮件')).toBeInTheDocument();
  });

  it('shows a hint and opens the mail-config guide when mail is unconfigured', async () => {
    mailStatus.configured = false;
    render(<PasswordSettings user={user} />);

    expect(await screen.findByText('暂未开通邮件服务，请联系管理员修改')).toBeInTheDocument();
    const editEmail = screen.getByRole('button', { name: '修改邮箱' });
    expect(editEmail).not.toBeDisabled();
    expect(editEmail.className).not.toContain('is-disabled');
    fireEvent.click(editEmail);
    expect(await screen.findByText('邮件服务未配置')).toBeInTheDocument();
    expect(screen.queryByLabelText('新邮箱')).toBeNull();
  });

  it('does not show the mail-unconfigured text in the dialog when mail becomes unconfigured after opening', async () => {
    vi.mocked(getMailStatusApi)
      .mockResolvedValueOnce({ configured: true })
      .mockResolvedValueOnce({ configured: false });
    render(<PasswordSettings user={user} />);

    fireEvent.click(screen.getByRole('button', { name: '修改邮箱' }));
    const dialog = await screen.findByRole('dialog');
    expect(
      within(dialog).queryByText('邮件服务未配置，请先在「配置管理 → 邮件配置」中添加默认账号'),
    ).toBeNull();
    expect(within(dialog).getByRole('button', { name: '获取验证码' })).toBeDisabled();
  });

  it('opens the password form in a modal', async () => {
    render(<PasswordSettings user={user} />);

    fireEvent.click(screen.getByRole('button', { name: '修改密码' }));
    await waitFor(() => expect(screen.getByText('当前密码')).toBeInTheDocument());
    const newPasswordItem = screen.getByLabelText('新密码', { selector: 'input' }).closest('.ant-form-item') as HTMLElement;
    expect(within(newPasswordItem).queryByRole('button', { name: '字段说明' })).toBeNull();
    expect(newPasswordItem.querySelector('.ant-form-item-extra')?.textContent).toContain('8-64');
  });
});
