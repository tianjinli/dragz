import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ResourceRecord } from '@/api/system';
import i18n from '@/i18n';

const apiMocks = vi.hoisted(() => ({
  listOAuthAuditsApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  listOAuthAuditsApi: apiMocks.listOAuthAuditsApi,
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

type CapturedColumn = {
  title?: ReactNode;
  dataIndex?: string;
  key?: string;
  width?: number;
  ellipsis?: unknown;
  render?: (value: unknown, row: ResourceRecord) => ReactNode;
};

const tableMocks = vi.hoisted(() => ({
  columns: [] as CapturedColumn[],
}));

vi.mock('@/components/TablePanel', () => ({
  TablePanel: ({
    columns,
    dataSource,
  }: {
    columns: CapturedColumn[];
    dataSource: ResourceRecord[];
  }) => {
    tableMocks.columns = columns;
    return (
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
                const value = column.dataIndex ? row[column.dataIndex] : undefined;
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
    );
  },
}));

import { OAuthAuditPage } from './oauth-audit';

describe('OAuthAuditPage', () => {
  beforeEach(() => {
    void i18n.changeLanguage('zh-CN');
    tableMocks.columns = [];
    apiMocks.listOAuthAuditsApi.mockResolvedValue({
      items: [
        {
          id: 1,
          event: 'login',
          providerType: 'github',
          username: 'admin',
          externalUserId: 'gh-1',
          success: true,
          userAgent: 'Mozilla/5.0 (Linux; Android 16; Pixel 10 Build/AP3A) Chrome/157.0.0.0 Mobile Safari/537.36',
          deviceName: '',
          createdAt: '2026-12-01T10:20:30+08:00',
        },
        {
          id: 2,
          event: 'bind',
          providerType: 'wecom',
          username: 'editor',
          externalUserId: 'wc-2',
          success: true,
          userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15',
          deviceName: '',
          createdAt: '2026-12-02T10:20:30+08:00',
        },
        {
          id: 3,
          event: 'unbind',
          providerType: 'github',
          username: 'viewer',
          externalUserId: 'gh-3',
          success: false,
          failureReason: 'oauth_audit.reason.not_bound',
          userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/157.0.0.0 Safari/537.36',
          deviceName: '',
          createdAt: '2026-12-03T10:20:30+08:00',
        },
      ],
      total: 3,
      page: 1,
      pageSize: 20,
    });
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('omits the generic keyword search box but offers the account / social account filter', async () => {
    render(<OAuthAuditPage />);
    await waitFor(() => expect(apiMocks.listOAuthAuditsApi).toHaveBeenCalled());

    expect(screen.queryByPlaceholderText('关键词')).not.toBeInTheDocument();

    fireEvent.change(screen.getByPlaceholderText('账号 / 社交账号'), {
      target: { value: 'gh-1' },
    });
    fireEvent.click(screen.getByRole('button', { name: '搜索' }));

    await waitFor(() =>
      expect(apiMocks.listOAuthAuditsApi).toHaveBeenLastCalledWith(
        expect.objectContaining({ keyword: 'gh-1' }),
      ),
    );
  });

  it('renders each event with its own tag color', async () => {
    render(<OAuthAuditPage />);
    expect(await screen.findByText('登录')).toBeInTheDocument();

    const loginTag = screen.getByText('登录');
    const bindTag = screen.getByText('绑定');
    const unbindTag = screen.getByText('解绑');
    expect(loginTag.className).toContain('ant-tag-blue');
    expect(bindTag.className).toContain('ant-tag-green');
    expect(unbindTag.className).toContain('ant-tag-orange');
  });

  it('parses the device from userAgent like the login log page', async () => {
    render(<OAuthAuditPage />);
    expect(await screen.findByText('Pixel 10')).toBeInTheDocument();
    expect(screen.getByText('iPhone')).toBeInTheDocument();
    expect(screen.getByText('PC')).toBeInTheDocument();
  });

  it('shows the full timestamp by default', async () => {
    render(<OAuthAuditPage />);
    expect(await screen.findByText('2026-12-01 10:20:30')).toBeInTheDocument();

    const timeColumn = tableMocks.columns.find((column) => column.dataIndex === 'createdAt');
    expect(timeColumn).toBeDefined();
    expect(timeColumn?.width).toBe(180);
    expect(timeColumn?.ellipsis).toBe(false);
  });
});
