import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { StrictMode, type ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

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
    searchFilters?: Array<{ key: string; label: string; type?: string; placeholder?: string }>;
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
          <span key={filter.key} data-placeholder={filter.placeholder}>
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

import { OperationLogPage } from './operation-logs';

describe('OperationLogPage', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
    apiMocks.detailRow = null;
  });

  it('shows the localized module/action/ip/location/duration/result columns', async () => {
    apiMocks.listOperationLogOptionsApi.mockResolvedValue({
      modules: [{ value: 'system.user', label: '用户管理' }],
      actions: [{ value: 'create', label: '新增记录' }],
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
      expect(screen.getByText('filter-module-select').getAttribute('data-placeholder')).toBe('全部模块');
      expect(screen.queryByText('filter-action-select')).toBeNull();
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
      actionLabel: '修改记录',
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
      expect(screen.getByText('修改记录')).toBeTruthy();
      expect(screen.getByText('变更后')).toBeTruthy();
      expect(screen.queryByText('变更前')).toBeNull();
      expect(screen.getByText('10.0.0.8')).toBeTruthy();
      expect(screen.getByText('中国 广东 深圳')).toBeTruthy();
      expect(screen.getByText('成功')).toBeTruthy();
      expect(screen.getByText('技术信息')).toBeTruthy();
      // 技术信息默认展开，method/权限码/浏览器无需点击即可见。
      expect(screen.getByText('system:user:update')).toBeTruthy();
      expect(screen.getByText(/Chrome 157/)).toBeTruthy();
    });

    // 点击头部可收起。
    fireEvent.click(screen.getByText('技术信息'));
    await waitFor(() => {
      expect(screen.queryByText('system:user:update')).toBeNull();
    });
  });
});
