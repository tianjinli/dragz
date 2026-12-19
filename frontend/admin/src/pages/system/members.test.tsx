import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { StrictMode, type ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('@/api/lifecycle', () => ({
  createInvite: vi.fn(),
  listInvites: vi.fn().mockResolvedValue([]),
  listMembers: vi.fn().mockResolvedValue([]),
  removeMember: vi.fn(),
  revokeInvite: vi.fn(),
  updateMember: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  getMailStatusApi: vi.fn().mockResolvedValue({ configured: true }),
  listDepartmentOptionsApi: vi.fn().mockResolvedValue([]),
  listPositionOptionsApi: vi.fn().mockResolvedValue({ items: [], total: 0 }),
  listRoleOptionsApi: vi.fn().mockResolvedValue([]),
  storageFileContentUrl: (id: number) => `/api/system/files/${id}/content`,
}));

vi.mock('@/stores/access', () => ({
  useAccessStore: (selector: (state: { userInfo: { userId: number } }) => unknown) =>
    selector({ userInfo: { userId: 1 } }),
  hasAccessByCodes: () => true,
}));

vi.mock('react-router-dom', () => ({
  useNavigate: () => vi.fn(),
  useLocation: () => ({ pathname: '/system/members/index', search: '', state: null, key: 'default' }),
}));

vi.mock('@/stores/system-config', () => ({
  DEFAULT_INVITE_TTL_HOURS: 72,
  useSystemConfigStore: (selector: (state: { values: Record<string, unknown> }) => unknown) =>
    selector({ values: {} }),
}));

vi.mock('@/components/ListPagePanel', () => ({
  ListPagePanel: ({
    toolbar,
    children,
  }: {
    toolbar?: { actions?: ReactNode; search?: ReactNode };
    children?: ReactNode;
  }) => (
    <div>
      {toolbar?.search}
      {toolbar?.actions}
      {children}
    </div>
  ),
}));

vi.mock('@/components/TablePanel', () => ({
  TablePanel: () => <div data-testid="member-table" />,
}));

import { MemberPage } from './members';

describe('MemberPage invite form', () => {
  afterEach(cleanup);

  it('shows 有效期 with the hour unit after the input', async () => {
    render(
      <StrictMode>
        <MemberPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '邀请成员' }));
    const dialog = await screen.findByRole('dialog');

    const ttlInput = document.getElementById('ttlHours') as HTMLInputElement;
    await waitFor(() => expect(ttlInput).toHaveValue('72'));
    const ttlField = ttlInput.closest('.ant-form-item') as HTMLElement;
    expect(ttlField.querySelector('label')).toHaveTextContent('有效期');
    expect(within(ttlField).getByText('小时')).toBeInTheDocument();
    expect(ttlField).not.toHaveTextContent('有效期（小时）');
    expect(dialog.querySelectorAll('.form-label-hint-icon')).toHaveLength(0);
  });

  it('shows always-visible email help under the email field', async () => {
    render(
      <StrictMode>
        <MemberPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '邀请成员' }));
    const dialog = await screen.findByRole('dialog');

    const emailInput = document.getElementById('email') as HTMLInputElement;
    const emailField = emailInput.closest('.ant-form-item') as HTMLElement;
    expect(within(emailField).getByText('已注册用户登录后即可接受邀请，未注册用户可在邀请页面创建账号。')).toBeInTheDocument();
    expect(dialog.querySelectorAll('.form-label-hint-icon')).toHaveLength(0);
    expect(emailInput.placeholder).toBe('');
    expect(within(dialog).queryByPlaceholderText(/@/)).toBeNull();
  });
});
