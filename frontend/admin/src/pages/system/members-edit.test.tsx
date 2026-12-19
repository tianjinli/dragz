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
    enabled: false,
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
    enabled: true,
    roleCodes: ['staff'],
    positionIds: [],
    createdAt: '2026-01-02T00:00:00Z',
  }]),
  removeMember: vi.fn(),
  revokeInvite: vi.fn(),
  updateMember: vi.fn().mockResolvedValue(undefined),
}));

vi.mock('@/api/system', () => ({
  listDepartmentOptionsApi: vi.fn().mockResolvedValue([]),
  listPositionOptionsApi: vi.fn().mockResolvedValue({ items: [], total: 0 }),
  listRoleOptionsApi: vi.fn().mockResolvedValue([
    { id: 5, code: 'tenant_admin', name: '租户管理员' },
    { id: 6, code: 'staff', name: '普通成员' },
  ]),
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
import { listDepartmentOptionsApi, listPositionOptionsApi, listRoleOptionsApi } from '@/api/system';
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
        '权限来自内置「租户管理员」角色',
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
      screen.getByText('权限仅来自下方所选角色'),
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
      expect.not.objectContaining({ enabled: expect.anything() }),
    );
  });

  it('keeps disabled role, department and position references when editing', async () => {
    vi.mocked(listRoleOptionsApi).mockResolvedValue([
      { id: 5, code: 'tenant_admin', name: '租户管理员', enabled: false },
      { id: 6, code: 'staff', name: '普通成员', enabled: true },
    ]);
    vi.mocked(listPositionOptionsApi).mockResolvedValue({
      items: [{ id: 3, name: '专员', enabled: false }],
      total: 1,
    });
    vi.mocked(listDepartmentOptionsApi).mockResolvedValue([
      { id: 2, name: '停用部门', parentId: 0, enabled: false },
    ]);

    try {
      render(
        <StrictMode>
          <MemberPage />
        </StrictMode>,
      );
      const edits = await screen.findAllByRole('button', { name: '编辑' });
      fireEvent.click(edits[0]);
      const dialog = await screen.findByRole('dialog');
      // TreeSelect shows the current value inline; multi Selects may collapse
      // tags under maxTagCount="responsive" in jsdom, so assert via options.
      await waitFor(() =>
        expect(screen.getByText(/停用部门 · 已停用/)).toBeInTheDocument(),
      );
      const comboboxes = within(dialog).getAllByRole('combobox');
      fireEvent.mouseDown(comboboxes[0]);
      await waitFor(() =>
        expect(
          document.querySelector(
            '.ant-select-item-option-disabled[title="租户管理员 · 已停用"]',
          ),
        ).not.toBeNull(),
      );
      fireEvent.mouseDown(comboboxes[2]);
      await waitFor(() =>
        expect(
          document.querySelector(
            '.ant-select-item-option-disabled[title="专员 · 已停用"]',
          ),
        ).not.toBeNull(),
      );
      fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
      await waitFor(() =>
        expect(updateMember).toHaveBeenCalledWith(
          7,
          expect.objectContaining({
            roleIds: [5],
            departmentId: 2,
            positionIds: [3],
          }),
        ),
      );
    } finally {
      vi.mocked(listRoleOptionsApi).mockResolvedValue([
        { id: 5, code: 'tenant_admin', name: '租户管理员' },
        { id: 6, code: 'staff', name: '普通成员' },
      ]);
      vi.mocked(listPositionOptionsApi).mockResolvedValue({ items: [], total: 0 });
      vi.mocked(listDepartmentOptionsApi).mockResolvedValue([]);
    }
  });
});
