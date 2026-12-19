import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Invite } from '@/api/lifecycle';
import i18n from '@/i18n';

const apiMocks = vi.hoisted(() => ({
  listInvites: vi.fn(),
  revokeInvite: vi.fn(),
}));

vi.mock('@/api/lifecycle', () => ({
  listInvites: apiMocks.listInvites,
  revokeInvite: apiMocks.revokeInvite,
}));

vi.mock('@/components/Page', () => ({
  Page: ({ children }: { children: ReactNode }) => <main>{children}</main>,
}));

vi.mock('@/components/ListPagePanel', () => ({
  ListPagePanel: ({
    children,
    toolbar,
  }: {
    children: ReactNode;
    toolbar: { search: ReactNode };
  }) => (
    <section>
      {toolbar.search}
      {children}
    </section>
  ),
}));

vi.mock('@/components/TablePanel', () => ({
  TablePanel: ({
    columns,
    dataSource,
  }: {
    columns: Array<{
      title?: ReactNode;
      dataIndex?: string;
      key?: string;
      render?: (value: unknown, row: Invite) => ReactNode;
    }>;
    dataSource: Invite[];
  }) => (
    <table>
      <thead>
        <tr>
          {columns.map((column, index) => (
            <th key={column.key ?? column.dataIndex ?? index}>{column.title}</th>
          ))}
        </tr>
      </thead>
      <tbody>
        {dataSource.map((row) => (
          <tr key={row.id}>
            {columns.map((column, index) => {
              const value = column.dataIndex ? row[column.dataIndex as keyof Invite] : undefined;
              return (
                <td key={column.key ?? column.dataIndex ?? index}>
                  {column.render ? column.render(value, row) : String(value ?? '')}
                </td>
              );
            })}
          </tr>
        ))}
      </tbody>
    </table>
  ),
}));

import { InvitePage } from './invites';
import { useAccessStore } from '@/stores/access';

const baseInvite: Invite = {
  id: 42,
  tenantId: 990922,
  tenantName: 'test7',
  email: 'snailcoder@outlook.com',
  roleIds: [],
  positionIds: [],
  isTenantAdmin: false,
  status: 'accepted',
  invitedBy: 990902001,
  inviterName: 'probe b',
  expiresAt: '2026-12-16T14:21:23Z',
  acceptedAt: '2026-12-15T14:25:00Z',
  createdAt: '2026-12-15T14:21:23Z',
};

describe('InvitePage', () => {
  beforeEach(() => {
    void i18n.changeLanguage('zh-CN');
    useAccessStore.setState({ userInfo: null });
    apiMocks.listInvites.mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 20 });
  });

  afterEach(() => {
    cleanup();
    useAccessStore.setState({ userInfo: null });
    vi.clearAllMocks();
  });

  it('shows the tenant column for super admins viewing every tenant', async () => {
    useAccessStore.setState({ userInfo: { isSuperAdmin: true } as never });
    apiMocks.listInvites.mockResolvedValue({ items: [baseInvite], total: 1, page: 1, pageSize: 20 });

    render(<InvitePage />);

    expect(await screen.findByText('snailcoder@outlook.com')).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: '租户' })).toBeInTheDocument();
    expect(screen.getByText('test7')).toBeInTheDocument();
  });

  it('hides the tenant column for tenant-scoped callers', async () => {
    apiMocks.listInvites.mockResolvedValue({ items: [baseInvite], total: 1, page: 1, pageSize: 20 });

    render(<InvitePage />);

    expect(await screen.findByText('snailcoder@outlook.com')).toBeInTheDocument();
    expect(screen.queryByRole('columnheader', { name: '租户' })).not.toBeInTheDocument();
  });

  it('shows the inviter name column so a record can be traced back to who sent it', async () => {
    apiMocks.listInvites.mockResolvedValue({ items: [baseInvite], total: 1, page: 1, pageSize: 20 });

    render(<InvitePage />);

    expect(await screen.findByText('snailcoder@outlook.com')).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: '邀请人' })).toBeInTheDocument();
    expect(screen.getByText('probe b')).toBeInTheDocument();
  });

  it('searches by inviter name as well as invited email', async () => {
    render(<InvitePage />);
    await waitFor(() => expect(apiMocks.listInvites).toHaveBeenCalled());

    fireEvent.change(screen.getByPlaceholderText('邀请邮箱或邀请人'), {
      target: { value: 'probe b' },
    });
    fireEvent.click(screen.getByRole('button', { name: '查询' }));

    await waitFor(() =>
      expect(apiMocks.listInvites).toHaveBeenLastCalledWith(
        expect.objectContaining({ keyword: 'probe b', page: 1 }),
      ),
    );
  });
});
