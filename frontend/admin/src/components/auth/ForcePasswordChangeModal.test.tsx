import { App as AntApp } from 'antd';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ForcePasswordChangeModal } from './ForcePasswordChangeModal';

const mocks = vi.hoisted(() => ({
  changePasswordApi: vi.fn(),
  logout: vi.fn(),
  loadAccess: vi.fn(),
  navigate: vi.fn(),
  setUserInfo: vi.fn(),
  accessState: { userInfo: null as null | Record<string, unknown> },
}));

vi.mock('@/api/auth', () => ({ changePasswordApi: mocks.changePasswordApi }));
vi.mock('@/stores/auth', () => ({
  useAuthStore: {
    getState: () => ({ logout: mocks.logout, loadAccess: mocks.loadAccess }),
  },
}));
vi.mock('@/stores/access', () => ({
  useAccessStore: Object.assign(
    (selector: (state: { userInfo: unknown }) => unknown) => selector(mocks.accessState),
    { getState: () => ({ userInfo: mocks.accessState.userInfo, setUserInfo: mocks.setUserInfo }) },
  ),
}));
vi.mock('react-router-dom', () => ({ useNavigate: () => mocks.navigate }));

function renderModal() {
  return render(
    <AntApp>
      <ForcePasswordChangeModal />
    </AntApp>,
  );
}

describe('ForcePasswordChangeModal', () => {
  beforeEach(() => {
    mocks.accessState.userInfo = {
      mustChangePassword: true,
      passwordMinLength: 8,
      username: 'admin',
    };
    mocks.changePasswordApi.mockReset().mockResolvedValue({ reloginRequired: true, success: true });
    mocks.logout.mockReset().mockResolvedValue(undefined);
    mocks.loadAccess.mockReset().mockResolvedValue(undefined);
    mocks.setUserInfo.mockReset();
    mocks.navigate.mockReset();
  });

  afterEach(cleanup);

  it('cannot be dismissed while the initial password is pending', () => {
    renderModal();
    expect(screen.getByText('首次登录需要修改密码')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '确认修改' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '取消' })).not.toBeInTheDocument();
    expect(document.querySelector('.ant-modal-close')).toBeNull();
  });

  it('shows password rules as always-visible help under the new password field', () => {
    renderModal();
    const newPasswordItem = document.querySelector<HTMLInputElement>('#newPassword')!.closest('.ant-form-item') as HTMLElement;
    expect(within(newPasswordItem).queryByRole('button', { name: '字段说明' })).toBeNull();
    expect(newPasswordItem.querySelector('.ant-form-item-extra')?.textContent).toContain('8-64');
  });

  it('is hidden once the flag is cleared', () => {
    mocks.accessState.userInfo = { mustChangePassword: false, passwordMinLength: 8, username: 'admin' };
    renderModal();
    expect(screen.queryByText('首次登录需要修改密码')).not.toBeInTheDocument();
  });

  it('submits the new password and returns to login with the new credentials', async () => {
    renderModal();
    // Modal renders through a portal, outside the render container.
    fireEvent.change(document.querySelector<HTMLInputElement>('#oldPassword')!, { target: { value: 'OldPass1!' } });
    fireEvent.change(document.querySelector<HTMLInputElement>('#newPassword')!, { target: { value: 'NewPass9!x' } });
    fireEvent.change(document.querySelector<HTMLInputElement>('#confirm')!, { target: { value: 'NewPass9!x' } });
    fireEvent.click(screen.getByRole('button', { name: '确认修改' }));

    await waitFor(() =>
      expect(mocks.changePasswordApi).toHaveBeenCalledWith({
        newPassword: 'NewPass9!x',
        oldPassword: 'OldPass1!',
      }),
    );
    await waitFor(() => expect(mocks.logout).toHaveBeenCalledTimes(1));
    expect(mocks.navigate).toHaveBeenCalledWith('/auth/login', { replace: true });
    expect(mocks.loadAccess).not.toHaveBeenCalled();
    // Clear the local flag before logout so a late 40302 cannot restore it.
    expect(mocks.setUserInfo).toHaveBeenCalledWith({
      mustChangePassword: false,
      passwordMinLength: 8,
      username: 'admin',
    });
  });

  it('keeps the modal open and shows the server error when the change fails', async () => {
    mocks.changePasswordApi.mockRejectedValue(new Error('当前密码不正确'));
    renderModal();
    fireEvent.change(document.querySelector<HTMLInputElement>('#oldPassword')!, { target: { value: 'WrongPass1!' } });
    fireEvent.change(document.querySelector<HTMLInputElement>('#newPassword')!, { target: { value: 'NewPass9!x' } });
    fireEvent.change(document.querySelector<HTMLInputElement>('#confirm')!, { target: { value: 'NewPass9!x' } });
    fireEvent.click(screen.getByRole('button', { name: '确认修改' }));

    await waitFor(() => expect(screen.getByText('当前密码不正确')).toBeInTheDocument());
    expect(screen.getByText('首次登录需要修改密码')).toBeInTheDocument();
    expect(mocks.logout).not.toHaveBeenCalled();
    expect(mocks.navigate).not.toHaveBeenCalled();
  });
});
