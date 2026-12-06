import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { StrictMode, type ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { useAccessStore } from '@/stores/access';

const apiMocks = vi.hoisted(() => ({
  listOperationLogOptionsApi: vi.fn(),
  listOperationLogsApi: vi.fn(),
  listSessionsApi: vi.fn(),
  reload: vi.fn(),
  revokeSessionsBatchApi: vi.fn(),
  revokeUserSessionsApi: vi.fn(),
  detailRow: null as Record<string, unknown> | null,
}));

const formatDateTimeMock = vi.hoisted(() =>
  vi.fn((value: string | number | Date) => `fmt:${String(value)}`),
);

vi.mock('antd', async (importOriginal) => {
  const actual = await importOriginal<typeof import('antd')>();
  const messageApi = {
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    warning: vi.fn(),
  };
  return {
    ...actual,
    App: Object.assign(
      ({ children }: { children?: React.ReactNode }) => <>{children}</>,
      { useApp: () => ({ message: messageApi, modal: {}, notification: {} }) },
    ),
  };
});

vi.mock('@/api/system', () => ({
  listLoginLogsApi: vi.fn(),
  listOperationLogOptionsApi: apiMocks.listOperationLogOptionsApi,
  listOperationLogsApi: apiMocks.listOperationLogsApi,
  listSessionsApi: apiMocks.listSessionsApi,
  revokeSessionsBatchApi: apiMocks.revokeSessionsBatchApi,
  revokeUserSessionsApi: apiMocks.revokeUserSessionsApi,
}));

vi.mock('@/utils/format-time', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/utils/format-time')>();
  return {
    ...actual,
    formatDateTime: formatDateTimeMock,
  };
});

vi.mock('@/components/DataTablePage', () => ({
  DataTablePage: ({
    title,
    loadData,
    actions = [],
    columns = [],
    extra,
    searchFilters = [],
    hideKeyword,
  }: {
    title: string;
    loadData: (query: {
      keyword: string;
      page: number;
      pageSize: number;
      filters: Record<string, unknown>;
    }) => unknown;
    actions?: Array<{
      label: string;
      confirmTitle?: (row: { id: number; userId: number; username: string }) => string;
      confirmDescription?: string;
      hidden?: (row: { id: number; userId: number; username: string }) => boolean;
      onClick: (row: { id: number; userId: number; username: string }, reload: () => Promise<void>) => unknown;
    }>;
    columns?: Array<{ title?: string }>;
    extra?: ReactNode;
    searchFilters?: Array<{ key: string; label: string; type?: string }>;
    hideKeyword?: boolean;
  }) => {
    void loadData({ keyword: '', page: 1, pageSize: 20, filters: {} });
    const row = (apiMocks.detailRow ?? { id: 9, userId: 7, username: 'admin' }) as {
      id: number;
      userId: number;
      username: string;
    };
    return (
      <div>
        <h1>{title}</h1>
        {hideKeyword ? <span>hide-keyword</span> : null}
        {searchFilters.map((filter) => (
          <span key={filter.key}>
            filter-{filter.key}
            {filter.type ? `-${filter.type}` : ''}
          </span>
        ))}
        <div data-testid="column-titles">
          {columns.map((column, index) => (
            <span key={index}>{column.title}</span>
          ))}
        </div>
        {extra}
        {actions
          .filter((action) => !action.hidden?.(row))
          .map((action) => (
            <button
              key={action.label}
              type="button"
              data-confirm-title={action.confirmTitle?.(row)}
              data-confirm-description={action.confirmDescription}
              onClick={() => void action.onClick(row, apiMocks.reload)}
            >
              {action.label}
            </button>
          ))}
      </div>
    );
  },
}));

vi.mock('@/components/TablePanel', () => ({
  TablePanel: ({
    dataSource = [],
    rowSelection,
    columns = [],
    tableLayout,
    scroll,
  }: {
    dataSource?: Array<Record<string, unknown>>;
    rowSelection?: {
      onChange?: (keys: number[]) => void;
      getCheckboxProps?: (row: Record<string, unknown>) => { disabled?: boolean };
    };
    tableLayout?: string;
    scroll?: { x?: unknown };
    columns?: Array<{
      dataIndex?: string;
      key?: string;
      ellipsis?: unknown;
      render?: (value: unknown, row: Record<string, unknown>) => unknown;
      onCell?: () => { style?: { whiteSpace?: string } };
      onHeaderCell?: () => { style?: { whiteSpace?: string } };
    }>;
  }) => {
    const expiryColumn = columns.find((column) => column.dataIndex === 'expiresAt');
    const allNowrap = columns.every(
      (column) =>
        column.ellipsis === false &&
        column.onCell?.().style?.whiteSpace === 'nowrap' &&
        column.onHeaderCell?.().style?.whiteSpace === 'nowrap',
    );
    return (
      <div
        data-table-layout={tableLayout ?? ''}
        data-scroll-x={String(scroll?.x ?? '')}
        data-all-nowrap={allNowrap ? '1' : '0'}
      >
        <button
          type="button"
          onClick={() =>
            rowSelection?.onChange?.(
              dataSource
                .filter((row) => !rowSelection.getCheckboxProps?.(row)?.disabled)
                .map((row) => Number(row.id)),
            )
          }
        >
          select-all
        </button>
        {dataSource.map((row) => (
          <div key={String(row.id)}>
            <span>token-{String(row.id)}</span>
            {rowSelection?.getCheckboxProps?.(row)?.disabled ? (
              <span>locked-{String(row.id)}</span>
            ) : null}
            {expiryColumn?.render ? (
              <span data-nowrap={expiryColumn.onCell?.().style?.whiteSpace === 'nowrap' ? '1' : '0'}>
                {String(expiryColumn.render(row.expiresAt, row) ?? '')}
              </span>
            ) : null}
          </div>
        ))}
      </div>
    );
  },
}));

import {
  isCurrentSession,
  OnlineUserPage,
  OperationLogPage,
  selectableTokenKeys,
} from './security';

describe('token selection guards', () => {
  const rows = [
    { id: 11, isCurrent: true },
    { id: 12, isCurrent: false },
  ] as never;

  it('treats currentSessionId and isCurrent as locked', () => {
    expect(isCurrentSession({ id: 11 } as never, 11)).toBe(true);
    expect(isCurrentSession({ id: 11, isCurrent: true } as never, 0)).toBe(true);
    expect(isCurrentSession({ id: 12 } as never, 11)).toBe(false);
  });

  it('strips the current session from select-all keys', () => {
    expect(selectableTokenKeys([11, 12], rows, 11)).toEqual([12]);
    expect(selectableTokenKeys(['11', '12'], rows, 0)).toEqual([12]);
  });
});

describe('OnlineUserPage', () => {
  beforeEach(() => {
    useAccessStore.setState({
      userInfo: {
        userId: '1',
        username: 'me',
        nickname: 'Me',
        homePath: '/',
        isSuperAdmin: false,
        mustChangePassword: false,
        passwordMinLength: 8,
        roles: [],
        permissions: [],
      } as never,
    });
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('force-logouts another account and reloads the grouped list', async () => {
    apiMocks.listSessionsApi.mockResolvedValue({ items: [], total: 0 });
    apiMocks.revokeUserSessionsApi.mockResolvedValue(undefined);
    apiMocks.reload.mockResolvedValue(undefined);

    render(
      <StrictMode>
        <OnlineUserPage />
      </StrictMode>,
    );

    expect(screen.getByText('hide-keyword')).toBeTruthy();
    expect(screen.getByText('filter-username')).toBeTruthy();
    expect(screen.getByText('filter-ip')).toBeTruthy();
    expect(screen.getByText('filter-loginAt-dateRange')).toBeTruthy();
    await waitFor(() =>
      expect(apiMocks.listSessionsApi).toHaveBeenCalledWith(
        expect.objectContaining({
          page: 1,
          pageSize: 20,
          username: '',
          ip: '',
        }),
      ),
    );

    expect(screen.getByRole('button', { name: '强制下线' })).toHaveAttribute(
      'data-confirm-title',
      '确定强制下线「admin」吗？',
    );
    expect(screen.getByRole('button', { name: '强制下线' })).toHaveAttribute(
      'data-confirm-description',
      '该用户的会话将被撤销，需要重新登录。',
    );

    fireEvent.click(screen.getByRole('button', { name: '强制下线' }));

    await waitFor(() => expect(apiMocks.revokeUserSessionsApi).toHaveBeenCalledWith(7));
    await waitFor(() => expect(apiMocks.reload).toHaveBeenCalledTimes(1));
  });

  it('hides force logout for the current account', () => {
    useAccessStore.setState({
      userInfo: {
        userId: '7',
        username: 'admin',
        nickname: 'Admin',
        homePath: '/',
        isSuperAdmin: true,
        mustChangePassword: false,
        passwordMinLength: 8,
        roles: [],
        permissions: [],
      } as never,
    });
    apiMocks.listSessionsApi.mockResolvedValue({ items: [], total: 0 });

    render(
      <StrictMode>
        <OnlineUserPage />
      </StrictMode>,
    );

    expect(screen.queryByRole('button', { name: '强制下线' })).toBeNull();
    expect(screen.getByRole('button', { name: '令牌列表' })).toBeTruthy();
  });

  it('opens the token drawer, formats expiry, skips the current session, and batch-deletes the rest', async () => {
    apiMocks.listSessionsApi.mockImplementation(async (params?: { userId?: number }) => {
      if (params?.userId === 7) {
        return {
          items: [
            {
              id: 11,
              userId: 7,
              ip: '10.0.0.1',
              userAgent: 'Chrome/157.0.0.0',
              expiresAt: '2026-12-06T10:00:00Z',
              isCurrent: true,
            },
            {
              id: 12,
              userId: 7,
              ip: '10.0.0.2',
              userAgent: 'Edg/157.0.0.0',
              expiresAt: '2026-12-07T10:00:00Z',
              isCurrent: false,
            },
          ],
          total: 2,
          currentSessionId: 11,
        };
      }
      return { items: [], total: 0 };
    });
    apiMocks.revokeSessionsBatchApi.mockResolvedValue({ success: true, revoked: 1 });

    render(
      <StrictMode>
        <OnlineUserPage />
      </StrictMode>,
    );

    fireEvent.click(screen.getByRole('button', { name: '令牌列表' }));

    await waitFor(() =>
      expect(apiMocks.listSessionsApi).toHaveBeenCalledWith(
        expect.objectContaining({ userId: 7 }),
      ),
    );
    await waitFor(() => expect(screen.getByText('token-11')).toBeTruthy());
    expect(screen.getByText('locked-11')).toBeTruthy();
    expect(screen.queryByText('locked-12')).toBeNull();
    expect(screen.getByText('fmt:2026-12-06T10:00:00Z')).toBeTruthy();
    expect(screen.getByText('fmt:2026-12-07T10:00:00Z')).toBeTruthy();
    expect(formatDateTimeMock).toHaveBeenCalled();
    const table = screen.getByText('token-11').closest('[data-all-nowrap]');
    expect(table?.getAttribute('data-all-nowrap')).toBe('1');
    expect(table?.getAttribute('data-table-layout')).toBe('auto');
    expect(table?.getAttribute('data-scroll-x')).toBe('true');
    expect(screen.getAllByText((_, node) => node?.getAttribute('data-nowrap') === '1').length).toBeGreaterThan(0);
    const drawerPanel = document.querySelector('.ant-drawer-content-wrapper') as HTMLElement | null;
    expect(drawerPanel?.style.width === '800px' || drawerPanel?.style.maxWidth === '800px' || drawerPanel?.getAttribute('style')?.includes('800')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'select-all' }));
    fireEvent.click(screen.getByRole('button', { name: '批量强退' }));

    await waitFor(() =>
      expect(apiMocks.revokeSessionsBatchApi).toHaveBeenCalledWith([12]),
    );
    expect(apiMocks.revokeSessionsBatchApi.mock.calls[0][0]).not.toContain(11);
  });

  it('locks the current session when only currentSessionId is returned', async () => {
    apiMocks.listSessionsApi.mockImplementation(async (params?: { userId?: number }) => {
      if (params?.userId === 7) {
        return {
          items: [
            { id: 21, userId: 7, ip: '10.0.0.1', expiresAt: '2026-12-06T10:00:00Z' },
            { id: 22, userId: 7, ip: '10.0.0.2', expiresAt: '2026-12-07T10:00:00Z' },
          ],
          total: 2,
          currentSessionId: 21,
        };
      }
      return { items: [], total: 0 };
    });
    apiMocks.revokeSessionsBatchApi.mockResolvedValue({ success: true, revoked: 1 });

    render(
      <StrictMode>
        <OnlineUserPage />
      </StrictMode>,
    );

    fireEvent.click(screen.getByRole('button', { name: '令牌列表' }));
    await waitFor(() => expect(screen.getByText('token-21')).toBeTruthy());
    expect(screen.getByText('locked-21')).toBeTruthy();
    expect(screen.queryByText('locked-22')).toBeNull();

    fireEvent.click(screen.getByRole('button', { name: 'select-all' }));
    fireEvent.click(screen.getByRole('button', { name: '批量强退' }));

    await waitFor(() =>
      expect(apiMocks.revokeSessionsBatchApi).toHaveBeenCalledWith([22]),
    );
  });
});

describe('OperationLogPage', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
    apiMocks.detailRow = null;
  });

  it('shows the localized module/action/ip/location/duration/result columns', async () => {
    apiMocks.listOperationLogOptionsApi.mockResolvedValue({
      modules: [{ value: 'system.user', label: '用户管理' }],
      actions: [{ value: 'create', label: '新增' }],
    });
    apiMocks.listOperationLogsApi.mockResolvedValue({ items: [], total: 0 });

    render(
      <StrictMode>
        <OperationLogPage />
      </StrictMode>,
    );

    await waitFor(() => {
      const titles = screen.getByTestId('column-titles').textContent ?? '';
      for (const title of [
        '操作时间',
        '账号',
        '所属模块',
        '操作类型',
        'IP 地址',
        'IP 归属地',
        '耗时(ms)',
        '结果',
      ]) {
        expect(titles).toContain(title);
      }
      expect(titles).not.toContain('操作对象');
      expect(screen.getByText('filter-module-select')).toBeTruthy();
      expect(screen.getByText('filter-action-select')).toBeTruthy();
      expect(screen.getByText('filter-ip')).toBeTruthy();
      expect(screen.getByText('filter-success-select')).toBeTruthy();
    });
  });

  it('opens detail without operation content and ends with the result tag', async () => {
    apiMocks.detailRow = {
      id: 12,
      userId: 7,
      username: 'alice',
      createdAt: '2026-03-06T01:00:00Z',
      moduleLabel: '用户管理',
      actionLabel: '修改',
      operationContent: '编辑用户',
      permission: 'system:user:update',
      path: '/api/system/users/7',
      method: 'PUT',
      before: {},
      after: { nickname: 'Alice' },
      userAgent:
        'Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/157.0.0.0 Safari/537.36',
      success: true,
      statusCode: 200,
      ip: '10.0.0.8',
      location: '中国 广东 深圳',
    };
    apiMocks.listOperationLogOptionsApi.mockResolvedValue({ modules: [], actions: [] });
    apiMocks.listOperationLogsApi.mockResolvedValue({ items: [], total: 0 });

    render(
      <StrictMode>
        <OperationLogPage />
      </StrictMode>,
    );

    fireEvent.click(screen.getByRole('button', { name: '操作详情' }));

    await waitFor(() => {
      expect(screen.queryByText('操作内容')).toBeNull();
      expect(screen.queryByText('编辑用户')).toBeNull();
      expect(screen.queryByText('操作对象')).toBeNull();
      expect(screen.getByText('用户管理')).toBeTruthy();
      expect(screen.getByText('修改')).toBeTruthy();
      expect(screen.getByText('变更后')).toBeTruthy();
      expect(screen.queryByText('变更前')).toBeNull();
      expect(screen.getByText('10.0.0.8')).toBeTruthy();
      expect(screen.getByText('中国 广东 深圳')).toBeTruthy();
      expect(screen.getByText('成功')).toBeTruthy();
      expect(screen.getByText('技术信息')).toBeTruthy();
      expect(screen.queryByText('system:user:update')).toBeNull();
    });

    fireEvent.click(screen.getByText('技术信息'));
    await waitFor(() => {
      expect(screen.getByText('system:user:update')).toBeTruthy();
      expect(screen.getByText(/Chrome 157/)).toBeTruthy();
    });
  });
});
