import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { AdminUserInfo } from '@/types';
import { PasswordSettings } from './PasswordSettings';

vi.mock('@/api/auth', () => ({
  changePasswordApi: vi.fn(),
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: Object.assign(
    (selector: (state: { loadAccess: () => void }) => unknown) => selector({ loadAccess: vi.fn() }),
    { getState: () => ({ logout: vi.fn(), loadAccess: vi.fn() }) },
  ),
}));

vi.mock('react-router-dom', () => ({ useNavigate: () => vi.fn() }));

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
  realName: '张三',
  roleNames: ['管理员'],
  roles: ['admin'],
  status: 1,
  tenantId: 1,
  tenants: [],
  userId: 'U-1001',
  username: 'alice',
} as AdminUserInfo;

describe('profile password settings', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(cleanup);

  it('is the password form alone, titled 密码设置', () => {
    render(<PasswordSettings user={user} />);

    expect(screen.getByRole('heading', { name: '密码设置' })).toBeInTheDocument();
    expect(screen.getByText('当前密码')).toBeInTheDocument();
    // Untouched form: the submit button is present but unusable.
    expect(screen.getByRole('button', { name: '修改密码' })).toBeDisabled();
  });

  it('puts the policy in a hint icon instead of a paragraph', () => {
    render(<PasswordSettings user={user} />);

    expect(screen.queryByText(/至少 8 个字符/)).toBeNull();
    // Same disclosure icon the user create/edit drawer uses for its password hint.
    expect(screen.getByRole('button', { name: '字段说明' })).toBeInTheDocument();
  });

  it('no longer renders the account security summary', () => {
    render(<PasswordSettings user={user} />);

    expect(screen.queryByText('alice@example.com')).toBeNull();
    expect(screen.queryByText('13800138000')).toBeNull();
    expect(screen.queryByText('账户安全')).toBeNull();
    expect(screen.queryByText('安全状态')).toBeNull();
  });
});
