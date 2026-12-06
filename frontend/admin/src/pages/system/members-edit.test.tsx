import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { StrictMode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('@/api/lifecycle', () => ({
  createInvite: vi.fn(),
  listInvites: vi.fn().mockResolvedValue([]),
  listMembers: vi.fn().mockResolvedValue([{
    userId: 7,
    username: 'alice',
    nickname: 'Alice',
    email: 'alice@example.com',
    mobile: '',
    departmentId: 2,
    isTenantAdmin: true,
    status: 0,
    roleCodes: ['tenant_admin'],
    positionIds: [3],
    createdAt: '2026-01-01T00:00:00Z',
  }, {
    userId: 8,
    username: 'bob',
    nickname: 'Bob',
    email: 'bob@example.com',
    mobile: '',
    departmentId: 2,
    isTenantAdmin: false,
    status: 1,
    roleCodes: ['staff'],
    positionIds: [],
    createdAt: '2026-01-02T00:00:00Z',
  }]),
  removeMember: vi.fn(),
  revokeInvite: vi.fn(),
  updateMember: vi.fn().mockResolvedValue(undefined),
}));

vi.mock('@/api/system', () => ({
  listDepartmentsApi: vi.fn().mockResolvedValue([]),
  listPositionsApi: vi.fn().mockResolvedValue({ items: [], total: 0 }),
  listRolesApi: vi.fn().mockResolvedValue([
    { id: 5, code: 'tenant_admin', name: '租户管理员' },
    { id: 6, code: 'staff', name: '普通成员' },
  ]),
}));

vi.mock('@/stores/access', () => ({
  useAccessStore: (selector: (state: { userInfo: { userId: number } }) => unknown) =>
    selector({ userInfo: { userId: 1 } }),
}));

vi.mock('@/stores/system-config', () => ({
  DEFAULT_INVITE_TTL_HOURS: 72,
  useSystemConfigStore: (selector: (state: { values: Record<string, unknown> }) => unknown) =>
    selector({ values: {} }),
}));

vi.mock('@/components/ListPagePanel', () => ({
  ListPagePanel: ({ children }: { children?: ReactNode }) => <div>{children}</div>,
}));

vi.mock('@/components/TablePanel', () => ({
  TablePanel: ({
    columns,
    dataSource,
  }: {
    columns: Array<{ key?: string; render?: (value: unknown, row: unknown) => ReactNode }>;
    dataSource: unknown[];
  }) => {
    const actions = columns.find((column) => column.key === 'actions');
    return (
      <div>
        {dataSource.map((row, index) => (
          <div key={index}>{actions?.render?.(undefined, row)}</div>
        ))}
      </div>
    );
  },
}));

import { updateMember } from '@/api/lifecycle';
import { MemberPage } from './members';

describe('MemberPage edit drawer', () => {
  afterEach(cleanup);

  it('preselects the tenant admin switch from the member row', async () => {
    render(
      <StrictMode>
        <MemberPage />
      </StrictMode>,
    );
    const edits = await screen.findAllByRole('button', { name: '编辑' });
    fireEvent.click(edits[0]);
    let dialog = await screen.findByRole('dialog');
    expect(screen.getByText('租户管理员')).toBeInTheDocument();
    expect(
      screen.getByText(
        '授予本租户的全部管理权限',
      ),
    ).toBeInTheDocument();
    expect(within(dialog).queryByRole('button', { name: '字段说明' })).not.toBeInTheDocument();
    let tenantSwitch = screen.getByRole('switch', { name: '租户管理员' });
    await waitFor(() => {
      expect(tenantSwitch).toHaveAttribute('aria-checked', 'true');
    });

    // Close and reopen a different member: switches must follow the new row.
    fireEvent.click(within(dialog).getByRole('button', { name: '关闭' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    fireEvent.click(edits[1]);
    dialog = await screen.findByRole('dialog');
    tenantSwitch = screen.getByRole('switch', { name: '租户管理员' });
    await waitFor(() => {
      expect(tenantSwitch).toHaveAttribute('aria-checked', 'false');
    });
    expect(
      screen.getByText('授予本租户的全部管理权限'),
    ).toBeInTheDocument();

    fireEvent.click(tenantSwitch);
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() =>
      expect(updateMember).toHaveBeenCalledWith(
        8,
        expect.objectContaining({ isTenantAdmin: true }),
      ),
    );
    expect(updateMember).toHaveBeenCalledWith(
      8,
      expect.not.objectContaining({ status: expect.anything() }),
    );
  });
});
