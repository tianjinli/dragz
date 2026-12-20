import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getMailStatusApi, getSmsStatusApi } from '@/api/system';
import type { AdminUserInfo } from '@/types';
import { PasswordSettings } from './PasswordSettings';

const mocks = vi.hoisted(() => ({
  changePasswordApi: vi.fn(),
  sendContactCodeApi: vi.fn(),
  updateEmailApi: vi.fn(),
  updateMobileApi: vi.fn(),
  loadAccess: vi.fn(),
}));

vi.mock('@/api/auth', () => ({
  changePasswordApi: mocks.changePasswordApi,
  sendContactCodeApi: mocks.sendContactCodeApi,
  updateEmailApi: mocks.updateEmailApi,
  updateMobileApi: mocks.updateMobileApi,
}));

const mailStatus = vi.hoisted(() => ({ configured: true }));
const smsStatus = vi.hoisted(() => ({ configured: true }));
vi.mock('@/api/system', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/system')>()),
  getMailStatusApi: vi.fn(async () => ({ configured: mailStatus.configured })),
  getSmsStatusApi: vi.fn(async () => ({ configured: smsStatus.configured })),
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
    smsStatus.configured = true;
    vi.mocked(getSmsStatusApi)
      .mockReset()
      .mockImplementation(async () => ({ configured: smsStatus.configured }));
    mocks.sendContactCodeApi.mockResolvedValue({ expiresIn: 600, success: true });
    mocks.updateEmailApi.mockResolvedValue({ success: true });
    mocks.updateMobileApi.mockResolvedValue({ success: true });
    mocks.loadAccess.mockResolvedValue(undefined);
  });

  afterEach(cleanup);

  it('is titled 账号安全 and lists masked email, mobile and password', async () => {
    render(<PasswordSettings user={user} />);

    expect(screen.getByRole('heading', { name: '账号安全' })).toBeInTheDocument();
    expect(screen.getByText('a***e@example.com')).toBeInTheDocument();
    expect(screen.getByText('138****8000')).toBeInTheDocument();
    // SMS is configured (optimistic default), so no unconfigured hint and the
    // mobile edit control is enabled.
    expect(screen.queryByText('暂未开通短信服务，请联系管理员修改')).not.toBeInTheDocument();
    await waitFor(() => expect(screen.getByRole('button', { name: '修改手机号' })).not.toBeDisabled());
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

  it('disables the email edit button when mail is unconfigured', async () => {
    mailStatus.configured = false;
    render(<PasswordSettings user={user} />);

    expect(await screen.findByText('暂未开通邮件服务，请联系管理员修改')).toBeInTheDocument();
    const editEmail = screen.getByRole('button', { name: '修改邮箱' });
    expect(editEmail).toBeDisabled();
    expect(editEmail.className).toContain('is-disabled');
    fireEvent.click(editEmail);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.queryByText('邮件服务未配置')).toBeNull();
  });

  it('disables the mobile edit button when SMS is unconfigured', async () => {
    smsStatus.configured = false;
    render(<PasswordSettings user={user} />);

    expect(await screen.findByText('暂未开通短信服务，请联系管理员修改')).toBeInTheDocument();
    const editMobile = screen.getByRole('button', { name: '修改手机号' });
    expect(editMobile).toBeDisabled();
    expect(editMobile.className).toContain('is-disabled');
    fireEvent.click(editMobile);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('re-probes on dialog open and locks the mobile update after SMS is cancelled', async () => {
    // The page mounted while SMS was configured; an operator cancels the
    // gateway afterwards. The stale optimistic state still opens the dialog,
    // but the re-probe must disable sending and submitting inside it.
    render(<PasswordSettings user={user} />);
    await waitFor(() => expect(screen.getByRole('button', { name: '修改手机号' })).not.toBeDisabled());

    smsStatus.configured = false;
    fireEvent.click(screen.getByRole('button', { name: '修改手机号' }));
    const dialog = await screen.findByRole('dialog');

    expect(await within(dialog).findByText('暂未开通短信服务，请联系管理员修改')).toBeInTheDocument();
    await waitFor(() => expect(within(dialog).getByRole('button', { name: '获取验证码' })).toBeDisabled());
    await waitFor(() => expect(within(dialog).getByRole('button', { name: '确 定' })).toBeDisabled());
    fireEvent.change(within(dialog).getByLabelText('新手机号'), { target: { value: '13900139000' } });
    fireEvent.change(dialog.querySelector('input[autocomplete="one-time-code"]') as HTMLInputElement, {
      target: { value: '123456' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: '确 定' }));
    expect(mocks.updateMobileApi).not.toHaveBeenCalled();
  });

  it('opens the mobile edit dialog and sends the code to the new mobile via SMS', async () => {
    render(<PasswordSettings user={user} />);

    fireEvent.click(screen.getByRole('button', { name: '修改手机号' }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText('修改手机号')).toBeInTheDocument();
    const newMobile = within(dialog).getByLabelText('新手机号');
    expect(newMobile).toHaveValue('13800138000');

    fireEvent.change(newMobile, { target: { value: '13900139000' } });
    fireEvent.click(within(dialog).getByRole('button', { name: '获取验证码' }));

    await waitFor(() =>
      expect(mocks.sendContactCodeApi).toHaveBeenCalledWith({
        channel: 'mobile',
        target: '13900139000',
      }),
    );
  });

  it('shows 请输入新手机号 and blocks the code request when the new mobile is empty', async () => {
    render(<PasswordSettings user={user} />);

    fireEvent.click(screen.getByRole('button', { name: '修改手机号' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText('新手机号'), { target: { value: '' } });
    fireEvent.click(within(dialog).getByRole('button', { name: '获取验证码' }));

    expect(await within(dialog).findByText('请输入新手机号')).toBeInTheDocument();
    expect(mocks.sendContactCodeApi).not.toHaveBeenCalled();
  });

  it('submits the mobile update with the verification code', async () => {
    render(<PasswordSettings user={user} />);

    fireEvent.click(screen.getByRole('button', { name: '修改手机号' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText('新手机号'), { target: { value: '13900139000' } });
    fireEvent.change(dialog.querySelector('input[autocomplete="one-time-code"]') as HTMLInputElement, {
      target: { value: '123456' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: '确 定' }));

    await waitFor(() =>
      expect(mocks.updateMobileApi).toHaveBeenCalledWith({
        code: '123456',
        mobile: '13900139000',
      }),
    );
    expect(mocks.loadAccess).toHaveBeenCalled();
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
