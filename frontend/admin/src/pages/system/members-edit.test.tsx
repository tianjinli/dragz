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
    displayName: 'Alice',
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
    displayName: 'Bob',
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

  it('preselects tenant admin and status switches from the member row', async () => {
    render(
      <StrictMode>
        <MemberPage />
      </StrictMode>,
    );
    const edits = await screen.findAllByRole('button', { name: '编辑' });
    fireEvent.click(edits[0]);
    let dialog = await screen.findByRole('dialog');
    let switches = dialog.querySelectorAll('.ant-switch') as NodeListOf<HTMLElement>;
    // 租户管理员开关 + 状态开关
    expect(switches).toHaveLength(2);
    await waitFor(() => {
      expect(switches[0]).toHaveClass('ant-switch-checked');
      expect(switches[1]).not.toHaveClass('ant-switch-checked');
    });

    // Close and reopen a different member: switches must follow the new row.
    fireEvent.click(within(dialog).getByRole('button', { name: '关闭' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    fireEvent.click(edits[1]);
    dialog = await screen.findByRole('dialog');
    switches = dialog.querySelectorAll('.ant-switch') as NodeListOf<HTMLElement>;
    await waitFor(() => {
      expect(switches[0]).not.toHaveClass('ant-switch-checked');
      expect(switches[1]).toHaveClass('ant-switch-checked');
    });

    // Toggling both and saving must send the visible values, not the previous row's.
    fireEvent.click(switches[0]);
    fireEvent.click(switches[1]);
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() =>
      expect(updateMember).toHaveBeenCalledWith(
        8,
        expect.objectContaining({ isTenantAdmin: true, status: 0 }),
      ),
    );
  });
});
