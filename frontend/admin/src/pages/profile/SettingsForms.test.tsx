import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { message } from 'antd';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AdminUserInfo } from '@/types';
import { BasicSettings } from './BasicSettings';
import { PasswordForm } from './PasswordForm';

const mocks = vi.hoisted(() => ({
  listDictionaryValuesApi: vi.fn(),
  updateProfileApi: vi.fn(),
  changePasswordApi: vi.fn(),
  loadAccess: vi.fn(),
  logout: vi.fn(),
  navigate: vi.fn(),
}));

vi.mock('@/api/auth', () => ({
  updateProfileApi: mocks.updateProfileApi,
  changePasswordApi: mocks.changePasswordApi,
}));

vi.mock('@/api/system', () => ({
  listDictionaryValuesApi: mocks.listDictionaryValuesApi,
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: Object.assign(
    (selector: (state: { loadAccess: typeof mocks.loadAccess }) => unknown) =>
      selector({ loadAccess: mocks.loadAccess }),
    { getState: () => ({ logout: mocks.logout, loadAccess: mocks.loadAccess }) },
  ),
}));

vi.mock('react-router-dom', () => ({ useNavigate: () => mocks.navigate }));

vi.mock('antd', async (importOriginal) => {
  const actual = await importOriginal<typeof import('antd')>();
  return {
    ...actual,
    message: { ...actual.message, error: vi.fn(), success: vi.fn() },
  };
});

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
  passwordChangedAt: null,
  passwordMinLength: 8,
  permissions: [],
  realName: '张三',
  roleNames: ['管理员'],
  roles: ['admin'],
  status: 1,
  tenantId: 1,
  tenants: [],
  userId: 'U-1001',
  username: 'alice',
} as AdminUserInfo;

async function settleValidation() {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 50));
  });
}

async function fillPasswordForm(container: HTMLElement, confirm = 'NewPass9!x') {
  fireEvent.change(container.querySelector<HTMLInputElement>('#oldPassword')!, {
    target: { value: 'OldPass1!' },
  });
  fireEvent.change(container.querySelector<HTMLInputElement>('#newPassword')!, {
    target: { value: 'NewPass9!x' },
  });
  fireEvent.change(container.querySelector<HTMLInputElement>('#confirm')!, {
    target: { value: confirm },
  });
  // The submit bar appears via Form.useWatch, which resolves a tick later.
  await waitFor(() =>
    expect(screen.getByRole('button', { name: '修改密码' })).toBeInTheDocument(),
  );
}

describe('profile settings forms', () => {
  beforeEach(() => {
    mocks.updateProfileApi.mockReset().mockResolvedValue(undefined);
    mocks.listDictionaryValuesApi.mockReset().mockResolvedValue({
      displayType: 'segmented',
      items: [
        { id: 5, label: '男', value: 'male' },
        { id: 6, label: '女', value: 'female' },
        { id: 7, label: '未知', value: 'unknown' },
      ],
    });
    mocks.changePasswordApi.mockReset().mockResolvedValue({ reloginRequired: true, success: true });
    mocks.loadAccess.mockReset().mockResolvedValue(undefined);
    mocks.logout.mockReset().mockResolvedValue(undefined);
    mocks.navigate.mockReset();
    vi.mocked(message.success).mockClear();
    vi.mocked(message.error).mockClear();
  });

  afterEach(cleanup);

  it('blocks invalid profile saves', async () => {
    const onDirty = vi.fn();
    const { container } = render(
      <BasicSettings onDirty={onDirty} user={user} />,
    );
    await waitFor(() => expect(onDirty).toHaveBeenCalledWith(false));
    onDirty.mockClear();

    // Untouched form: the button is there but unusable.
    expect(screen.getByRole('button', { name: '更新资料' })).toBeDisabled();

    fireEvent.change(container.querySelector<HTMLInputElement>('#realName')!, {
      target: { value: '张三改' },
    });
    fireEvent.change(container.querySelector<HTMLInputElement>('#email')!, {
      target: { value: 'not-an-email' },
    });
    fireEvent.change(container.querySelector<HTMLInputElement>('#mobile')!, {
      target: { value: '123' },
    });

    await waitFor(() => expect(onDirty).toHaveBeenCalledWith(true));
    await waitFor(() =>
      expect(screen.getByRole('button', { name: '更新资料' })).toBeEnabled(),
    );
    fireEvent.click(screen.getByRole('button', { name: '更新资料' }));
    await settleValidation();

    expect(mocks.updateProfileApi).not.toHaveBeenCalled();
  });

  it('saves valid profile values and resets dirty state', async () => {
    const onDirty = vi.fn();
    const { container } = render(
      <BasicSettings onDirty={onDirty} user={user} />,
    );
    onDirty.mockClear();

    fireEvent.change(container.querySelector<HTMLInputElement>('#realName')!, {
      target: { value: '张三改' },
    });
    fireEvent.change(container.querySelector<HTMLInputElement>('#email')!, {
      target: { value: 'new@example.com' },
    });
    fireEvent.change(container.querySelector<HTMLInputElement>('#mobile')!, {
      target: { value: '13900139000' },
    });
    // The button unlocks once the watched values differ from the profile.
    await waitFor(() =>
      expect(screen.getByRole('button', { name: '更新资料' })).toBeEnabled(),
    );
    fireEvent.click(screen.getByRole('button', { name: '更新资料' }));

    await waitFor(() =>
      expect(mocks.updateProfileApi).toHaveBeenCalledWith({
        email: 'new@example.com',
        gender: 0,
        mobile: '13900139000',
        realName: '张三改',
      }),
    );
    expect(mocks.loadAccess).toHaveBeenCalledTimes(1);
    expect(onDirty).toHaveBeenCalledWith(false);
    expect(message.success).toHaveBeenCalled();
  });

  it('renders the gender control the user_sex dictionary type asks for', async () => {
    const { container } = render(<BasicSettings onDirty={vi.fn()} user={user} />);

    await waitFor(() => expect(mocks.listDictionaryValuesApi).toHaveBeenCalledWith('user_sex'));
    // displayType=segmented → antd Segmented with the dictionary labels.
    await waitFor(() => expect(container.querySelector('.ant-segmented')).not.toBeNull());
    expect(screen.getByText('男')).toBeInTheDocument();
    expect(screen.getByText('女')).toBeInTheDocument();
    expect(screen.getByText('未知')).toBeInTheDocument();
  });

  it('switches the gender control to a dropdown when the dictionary says so', async () => {
    mocks.listDictionaryValuesApi.mockResolvedValue({
      displayType: 'dropdown',
      items: [
        { id: 5, label: '男', value: 'male' },
        { id: 6, label: '女', value: 'female' },
        { id: 7, label: '未知', value: 'unknown' },
      ],
    });
    const { container } = render(<BasicSettings onDirty={vi.fn()} user={user} />);

    await waitFor(() => expect(container.querySelector('.ant-select')).not.toBeNull());
    fireEvent.mouseDown(screen.getByLabelText('性别'));
    expect(await screen.findByTitle('男')).toBeInTheDocument();
  });

  it('has no reset control and keeps the label beside its field', async () => {
    const { container } = render(<BasicSettings onDirty={vi.fn()} user={user} />);

    expect(screen.queryByRole('button', { name: /重\s*置/ })).toBeNull();
    expect(screen.queryByText('未保存')).toBeNull();
    // Horizontal form: label and control live in the same row element.
    const row = container.querySelector('.ant-form-item-row');
    expect(row?.querySelector('.ant-form-item-label')).not.toBeNull();
    expect(row?.querySelector('.ant-form-item-control')).not.toBeNull();
  });

  it('disables the update button once the values match the profile again', async () => {
    const { container } = render(<BasicSettings onDirty={vi.fn()} user={user} />);
    const realName = container.querySelector<HTMLInputElement>('#realName')!;

    fireEvent.change(realName, { target: { value: '张三改' } });
    await waitFor(() =>
      expect(screen.getByRole('button', { name: '更新资料' })).toBeEnabled(),
    );

    fireEvent.change(realName, { target: { value: '张三' } });
    await waitFor(() =>
      expect(screen.getByRole('button', { name: '更新资料' })).toBeDisabled(),
    );
  });

  it('disables the submit button until the password form has input', async () => {
    const { container } = render(<PasswordForm user={user} />);

    expect(screen.getByRole('button', { name: '修改密码' })).toBeDisabled();

    fireEvent.change(container.querySelector<HTMLInputElement>('#oldPassword')!, {
      target: { value: 'x' },
    });
    await waitFor(() =>
      expect(screen.getByRole('button', { name: '修改密码' })).toBeEnabled(),
    );
  });

  it('shows a placeholder in every password field and disables the button when they are empty again', async () => {
    const { container } = render(<PasswordForm user={user} />);
    const oldField = container.querySelector<HTMLInputElement>('#oldPassword')!;
    const newField = container.querySelector<HTMLInputElement>('#newPassword')!;
    const confirmField = container.querySelector<HTMLInputElement>('#confirm')!;

    expect(oldField.placeholder).toBe('请输入当前登录密码');
    expect(newField.placeholder).toBe('请输入新密码');
    expect(confirmField.placeholder).toBe('请再次输入新密码');

    fireEvent.change(oldField, { target: { value: 'OldPass1!' } });
    await waitFor(() =>
      expect(screen.getByRole('button', { name: '修改密码' })).toBeEnabled(),
    );

    fireEvent.change(oldField, { target: { value: '' } });
    await waitFor(() =>
      expect(screen.getByRole('button', { name: '修改密码' })).toBeDisabled(),
    );
  });

  it('shows password strength and rejects mismatched confirmation', async () => {
    const { container } = render(<PasswordForm user={user} />);
    expect(container.querySelector('.settings-strength')).toBeNull();

    fireEvent.change(container.querySelector<HTMLInputElement>('#newPassword')!, {
      target: { value: 'NewPass9!x' },
    });
    await waitFor(() =>
      expect(container.querySelector('.settings-strength')).toBeInTheDocument(),
    );
    expect(container.querySelectorAll('.settings-strength-segment')).toHaveLength(4);

    await fillPasswordForm(container, 'Different9!');
    fireEvent.click(screen.getByRole('button', { name: '修改密码' }));
    await settleValidation();

    expect(mocks.changePasswordApi).not.toHaveBeenCalled();
  });

  it('logs out and redirects when a server response requires relogin', async () => {
    const { container } = render(<PasswordForm user={user} />);
    await fillPasswordForm(container);
    fireEvent.click(screen.getByRole('button', { name: '修改密码' }));

    await waitFor(() =>
      expect(mocks.changePasswordApi).toHaveBeenCalledWith({
        newPassword: 'NewPass9!x',
        oldPassword: 'OldPass1!',
      }),
    );
    await waitFor(() => expect(mocks.logout).toHaveBeenCalledTimes(1));
    expect(mocks.navigate).toHaveBeenCalledWith('/auth/login', { replace: true });
    expect(mocks.loadAccess).not.toHaveBeenCalled();
  });

  it('stays in place and clears fields when relogin is not required', async () => {
    mocks.changePasswordApi.mockResolvedValue({ reloginRequired: false, success: true });
    const { container } = render(<PasswordForm user={user} />);
    await fillPasswordForm(container);
    fireEvent.click(screen.getByRole('button', { name: '修改密码' }));

    await waitFor(() => expect(mocks.loadAccess).toHaveBeenCalledTimes(1));
    expect(mocks.logout).not.toHaveBeenCalled();
    expect(mocks.navigate).not.toHaveBeenCalled();
    await waitFor(() =>
      expect(container.querySelector<HTMLInputElement>('#oldPassword')!.value).toBe(''),
    );
  });
});
