import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { message } from 'antd';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AdminUserInfo } from '@/types';
import { BasicSettings } from './BasicSettings';
import { PasswordForm } from './PasswordForm';

const mocks = vi.hoisted(() => ({
  updateProfileApi: vi.fn(),
  changePasswordApi: vi.fn(),
  listDictionaryValuesApi: vi.fn(),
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
  nickname: '张三',
  roleNames: ['管理员'],
  roles: ['admin'],
  enabled: true,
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
    expect(screen.getByRole('button', { name: /确\s*定/ })).toBeInTheDocument(),
  );
}

describe('profile settings forms', () => {
  beforeEach(() => {
    mocks.updateProfileApi.mockReset().mockResolvedValue(undefined);
    mocks.changePasswordApi.mockReset().mockResolvedValue({ reloginRequired: true, success: true });
    mocks.listDictionaryValuesApi.mockReset().mockResolvedValue({
      displayType: 'segmented',
      items: [
        { id: 5, label: '男', value: 'male' },
        { id: 6, label: '女', value: 'female' },
        { id: 7, label: '保密', value: 'unknown' },
      ],
    });
    mocks.loadAccess.mockReset().mockResolvedValue(undefined);
    mocks.logout.mockReset().mockResolvedValue(undefined);
    mocks.navigate.mockReset();
    vi.mocked(message.success).mockClear();
    vi.mocked(message.error).mockClear();
  });

  afterEach(cleanup);

  it('blocks empty nickname saves', async () => {
    const onDirty = vi.fn();
    const { container } = render(
      <BasicSettings onDirty={onDirty} user={user} />,
    );
    await waitFor(() => expect(onDirty).toHaveBeenCalledWith(false));
    onDirty.mockClear();

    expect(screen.getByRole('button', { name: /保\s*存/ })).toBeDisabled();

    fireEvent.change(container.querySelector<HTMLInputElement>('#nickname')!, {
      target: { value: '   ' },
    });
    await waitFor(() => expect(onDirty).toHaveBeenCalledWith(true));
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /保\s*存/ })).toBeEnabled(),
    );
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));
    await settleValidation();

    expect(mocks.updateProfileApi).not.toHaveBeenCalled();
  });

  it('saves valid profile values and resets dirty state', async () => {
    const onDirty = vi.fn();
    const { container } = render(
      <BasicSettings onDirty={onDirty} user={user} />,
    );
    onDirty.mockClear();

    fireEvent.change(container.querySelector<HTMLInputElement>('#nickname')!, {
      target: { value: '张三改' },
    });
    fireEvent.change(container.querySelector<HTMLTextAreaElement>('#bio')!, {
      target: { value: '前端工程师' },
    });
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /保\s*存/ })).toBeEnabled(),
    );
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));

    await waitFor(() =>
      expect(mocks.updateProfileApi).toHaveBeenCalledWith({
        bio: '前端工程师',
        birthday: '',
        gender: 0,
        nickname: '张三改',
      }),
    );
    expect(mocks.loadAccess).toHaveBeenCalledTimes(1);
    expect(onDirty).toHaveBeenCalledWith(false);
    expect(message.success).toHaveBeenCalled();
  });

  it('renders gender options from the user_sex dictionary (secret label, not unknown)', async () => {
    const { container } = render(<BasicSettings onDirty={vi.fn()} user={user} />);

    await waitFor(() => expect(mocks.listDictionaryValuesApi).toHaveBeenCalledWith('user_sex'));
    await waitFor(() => expect(container.querySelector('.ant-segmented')).not.toBeNull());
    expect(screen.getByText('保密')).toBeInTheDocument();
    expect(screen.getByText('男')).toBeInTheDocument();
    expect(screen.getByText('女')).toBeInTheDocument();
    expect(screen.queryByText('未知')).not.toBeInTheDocument();
  });

  it('honours the dictionary display type for the gender control', async () => {
    mocks.listDictionaryValuesApi.mockResolvedValue({
      displayType: 'dropdown',
      items: [
        { id: 5, label: '男', value: 'male' },
        { id: 6, label: '女', value: 'female' },
        { id: 7, label: '保密', value: 'unknown' },
      ],
    });
    const { container } = render(<BasicSettings onDirty={vi.fn()} user={user} />);

    await waitFor(() => expect(container.querySelector('.ant-select')).not.toBeNull());
    fireEvent.mouseDown(screen.getByLabelText('性别'));
    expect(
      await screen.findByText('保密', { selector: '.ant-select-item-option-content' }),
    ).toBeInTheDocument();
  });

  it('saves the gender chosen from the segmented control', async () => {
    const { container } = render(<BasicSettings onDirty={vi.fn()} user={user} />);

    // antd Segmented renders its labels as radio inputs; click the label's input.
    const female = screen.getByRole('radio', { name: '女' });
    fireEvent.click(female);
    await waitFor(() => expect(container.querySelector('#gender .ant-segmented-item-selected')?.textContent).toBe('女'));
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /保\s*存/ })).toBeEnabled(),
    );
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));

    await waitFor(() =>
      expect(mocks.updateProfileApi).toHaveBeenCalledWith({
        bio: '',
        birthday: '',
        gender: 2,
        nickname: '张三',
      }),
    );
  });

  it('has no reset control and stacks the label above its field', async () => {
    const { container } = render(<BasicSettings onDirty={vi.fn()} user={user} />);

    expect(screen.queryByRole('button', { name: /重\s*置/ })).toBeNull();
    expect(screen.queryByText('未保存')).toBeNull();
    expect(container.querySelector('form')).toHaveClass('ant-form-vertical');
  });

  it('does not show a resting placeholder on the birthday field', async () => {
    const { container } = render(<BasicSettings onDirty={vi.fn()} user={user} />);
    await waitFor(() => expect(mocks.listDictionaryValuesApi).toHaveBeenCalledWith('user_sex'));

    const birthdayItem = screen.getByLabelText('生日').closest('.ant-form-item') as HTMLElement;
    const birthdayInput =
      birthdayItem.querySelector<HTMLInputElement>('input') ??
      container.querySelector<HTMLInputElement>('#birthday');
    expect(birthdayInput?.placeholder).toBe('');
  });

  it('does not show help text under the bio field', async () => {
    render(<BasicSettings onDirty={vi.fn()} user={user} />);
    await waitFor(() => expect(mocks.listDictionaryValuesApi).toHaveBeenCalledWith('user_sex'));

    const bioItem = screen.getByLabelText('简介').closest('.ant-form-item') as HTMLElement;
    expect(bioItem.querySelector('.ant-form-item-extra')).toBeNull();
    expect(screen.queryByText('介绍一下自己')).not.toBeInTheDocument();
  });

  it('disables the update button once the values match the profile again', async () => {
    const { container } = render(<BasicSettings onDirty={vi.fn()} user={user} />);
    const nickname = container.querySelector<HTMLInputElement>('#nickname')!;

    fireEvent.change(nickname, { target: { value: '张三改' } });
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /保\s*存/ })).toBeEnabled(),
    );

    fireEvent.change(nickname, { target: { value: '张三' } });
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /保\s*存/ })).toBeDisabled(),
    );
  });

  it('shows password rules as always-visible help under the new password field', () => {
    render(<PasswordForm onCancel={vi.fn()} user={user} />);

    const newPasswordItem = screen.getByLabelText('新密码', { selector: 'input' }).closest('.ant-form-item') as HTMLElement;
    expect(within(newPasswordItem).queryByRole('button', { name: '字段说明' })).toBeNull();
    expect(newPasswordItem.querySelector('.ant-form-item-extra')?.textContent).toContain('8-64');
  });

  it('disables the submit button until the password form has input', async () => {
    const { container } = render(<PasswordForm onCancel={vi.fn()} user={user} />);

    expect(screen.getByRole('button', { name: /确\s*定/ })).toBeDisabled();

    fireEvent.change(container.querySelector<HTMLInputElement>('#oldPassword')!, {
      target: { value: 'x' },
    });
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /确\s*定/ })).toBeEnabled(),
    );
  });

  it('keeps password fields blank and disables the button when they are empty again', async () => {
    const { container } = render(<PasswordForm onCancel={vi.fn()} user={user} />);
    const oldField = container.querySelector<HTMLInputElement>('#oldPassword')!;
    const newField = container.querySelector<HTMLInputElement>('#newPassword')!;
    const confirmField = container.querySelector<HTMLInputElement>('#confirm')!;

    expect(oldField.placeholder).toBe('');
    expect(newField.placeholder).toBe('');
    expect(confirmField.placeholder).toBe('');

    fireEvent.change(oldField, { target: { value: 'OldPass1!' } });
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /确\s*定/ })).toBeEnabled(),
    );

    fireEvent.change(oldField, { target: { value: '' } });
    await waitFor(() =>
      expect(screen.getByRole('button', { name: /确\s*定/ })).toBeDisabled(),
    );
  });

  it('shows password strength and rejects mismatched confirmation', async () => {
    const { container } = render(<PasswordForm onCancel={vi.fn()} user={user} />);
    expect(container.querySelector('.settings-strength')).toBeNull();

    fireEvent.change(container.querySelector<HTMLInputElement>('#newPassword')!, {
      target: { value: 'NewPass9!x' },
    });
    await waitFor(() =>
      expect(container.querySelector('.settings-strength')).toBeInTheDocument(),
    );
    expect(container.querySelectorAll('.settings-strength-segment')).toHaveLength(4);

    await fillPasswordForm(container, 'Different9!');
    fireEvent.click(screen.getByRole('button', { name: /确\s*定/ }));
    await settleValidation();

    expect(mocks.changePasswordApi).not.toHaveBeenCalled();
  });

  it('logs out and redirects when a server response requires relogin', async () => {
    const { container } = render(<PasswordForm onCancel={vi.fn()} user={user} />);
    await fillPasswordForm(container);
    fireEvent.click(screen.getByRole('button', { name: /确\s*定/ }));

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
    const { container } = render(<PasswordForm onCancel={vi.fn()} user={user} />);
    await fillPasswordForm(container);
    fireEvent.click(screen.getByRole('button', { name: /确\s*定/ }));

    await waitFor(() => expect(mocks.loadAccess).toHaveBeenCalledTimes(1));
    expect(mocks.logout).not.toHaveBeenCalled();
    expect(mocks.navigate).not.toHaveBeenCalled();
    await waitFor(() =>
      expect(container.querySelector<HTMLInputElement>('#oldPassword')!.value).toBe(''),
    );
  });
});
