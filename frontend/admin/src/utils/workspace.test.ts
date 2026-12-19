import { describe, expect, it } from 'vitest';
import type { AdminUserInfo } from '@/types';
import { needsWorkspace, workspaceHomePath } from './workspace';

function user(partial: Partial<AdminUserInfo>): AdminUserInfo {
  return {
    avatar: '',
    departmentName: '',
    email: '',
    homePath: '/analytics',
    isSuperAdmin: false,
    mobile: '',
    mustChangePassword: false,
    passwordMinLength: 8,
    permissions: [],
    nickname: '',
    roleNames: [],
    roles: [],
    tenantId: 0,
    tenants: [],
    userId: '1',
    username: 'alice',
    ...partial,
  };
}

describe('workspace helpers', () => {
  it('treats empty tenants as needing a workspace', () => {
    expect(needsWorkspace(user({ tenants: [] }))).toBe(true);
    expect(needsWorkspace({ ...user({}), tenants: undefined as unknown as [] })).toBe(true);
  });

  it('lets super admins stay without a membership', () => {
    expect(needsWorkspace(user({ isSuperAdmin: true, tenants: [] }))).toBe(false);
  });

  it('routes orphan accounts to the no-workspace page', () => {
    expect(workspaceHomePath(user({ tenants: [] }))).toBe('/auth/no-workspace');
    expect(workspaceHomePath(user({ tenants: [{ id: 2, code: 'acme', name: 'Acme' }] }))).toBe(
      '/analytics',
    );
  });
});
