import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { Popconfirm } from 'antd';
import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  createJobApi: vi.fn(),
  deleteJobApi: vi.fn(),
  getJobRunnerStatusApi: vi.fn(),
  listJobLogsApi: vi.fn(),
  listJobsApi: vi.fn(),
  reload: vi.fn(),
  runJobApi: vi.fn(),
  updateJobApi: vi.fn(),
  renderedRows: [] as Array<Record<string, unknown>>,
  renderedLogRows: [] as Array<Record<string, unknown>>,
  lastLoadData: null as ((query: {
    keyword: string;
    page: number;
    pageSize: number;
    filters: Record<string, unknown>;
  }) => Promise<unknown>) | null,
  lastColumns: [] as Array<{ title?: string; dataIndex?: string }>,
  lastActions: [] as Array<{ label: string; confirmName?: (row: Record<string, unknown>) => string }>,
  lastLogLoadData: null as ((query: {
    keyword: string;
    page: number;
    pageSize: number;
    filters: Record<string, unknown>;
  }) => Promise<unknown>) | null,
  lastLogColumns: [] as Array<{
    title?: string;
    dataIndex?: string;
    width?: number;
    ellipsis?: boolean;
    onCell?: () => { style?: React.CSSProperties };
  }>,
  lastLogSearchFilters: [] as Array<{ key: string; label: string; rangeKeys?: [string, string] }>,
  lastLogHideKeyword: false as boolean,
}));

const routerMocks = vi.hoisted(() => ({
  navigate: vi.fn(),
  searchParams: new URLSearchParams(),
}));

const tabsMocks = vi.hoisted(() => ({
  retitles: vi.fn(),
}));

vi.mock('@/stores/tabs', () => ({
  useTabsStore: (selector: (state: { tabs: unknown[]; retitles: typeof tabsMocks.retitles }) => unknown) =>
    selector({ tabs: [], retitles: tabsMocks.retitles }),
}));

vi.mock('react-router-dom', () => ({
  useNavigate: () => routerMocks.navigate,
  useSearchParams: () => [routerMocks.searchParams, vi.fn()],
}));

vi.mock('@/api/system', () => ({
  createJobApi: apiMocks.createJobApi,
  deleteJobApi: apiMocks.deleteJobApi,
  getJobRunnerStatusApi: apiMocks.getJobRunnerStatusApi,
  listJobLogsApi: apiMocks.listJobLogsApi,
  listJobsApi: apiMocks.listJobsApi,
  runJobApi: apiMocks.runJobApi,
  updateJobApi: apiMocks.updateJobApi,
}));

vi.mock('@/components/DataTablePage', () => ({
  DataTablePage: ({
    title,
    listTitle,
    loadData,
    columns = [],
    actions = [],
    extra,
    searchFilters = [],
    hideKeyword = false,
    showAllActions = false,
  }: {
    title: string;
    listTitle?: string;
    loadData: (query: { keyword: string; page: number; pageSize: number; filters: Record<string, unknown> }) => Promise<unknown>;
    columns?: Array<{
      title?: string;
      dataIndex?: string;
      width?: number;
      ellipsis?: boolean;
      onCell?: () => { style?: React.CSSProperties };
      onHeaderCell?: () => { style?: React.CSSProperties };
      render?: (value: unknown, row: Record<string, unknown>) => unknown;
    }>;
    actions?: Array<{
      label: string;
      danger?: boolean;
      confirmName?: (row: Record<string, unknown>) => string;
      onClick: (row: Record<string, unknown>, reload: () => Promise<void>) => unknown;
    }>;
    extra?: React.ReactNode;
    searchFilters?: Array<{ key: string; label: string; rangeKeys?: [string, string] }>;
    hideKeyword?: boolean;
    showAllActions?: boolean;
  }) => {
    void loadData({ keyword: '', page: 1, pageSize: 20, filters: {} });
    const isLogPage = searchFilters.some((filter) => filter.key === 'startedAt');
    if (!isLogPage) {
      apiMocks.lastLoadData = loadData;
      apiMocks.lastColumns = columns;
      apiMocks.lastActions = actions;
    } else {
      apiMocks.lastLogLoadData = loadData;
      apiMocks.lastLogColumns = columns;
      apiMocks.lastLogSearchFilters = searchFilters;
      apiMocks.lastLogHideKeyword = hideKeyword;
    }
    const rows = isLogPage
      ? apiMocks.renderedLogRows as Array<Record<string, unknown>>
      : apiMocks.renderedRows as Array<Record<string, unknown>>;
    return (
      <div
        data-testid={isLogPage ? 'job-log-page' : 'job-list-page'}
        data-hide-keyword={hideKeyword ? 'true' : 'false'}
        data-show-all-actions={showAllActions ? 'true' : 'false'}
      >
        <h2>{listTitle ?? title}</h2>
        <div data-testid="job-search-filters">
          {searchFilters.map((filter) => <span key={filter.key}>{filter.label}</span>)}
        </div>
        <div>{extra}</div>
        {actions.map((action) => action.danger ? (
          <Popconfirm
            key={action.label}
            title="确定删除吗？"
            okText="确定"
            cancelText="取消"
            onConfirm={() => void action.onClick(rows[0], apiMocks.reload)}
          >
            <button aria-label={action.label}>{action.label}</button>
          </Popconfirm>
        ) : (
          <button key={action.label} onClick={() => void action.onClick(rows[0], apiMocks.reload)}>
            {action.label}
          </button>
        ))}
        {rows.map((row, rowIndex) => (
          <div key={rowIndex} data-testid={`${isLogPage ? 'log-row' : 'row'}-${rowIndex}`}>
            {columns.map((column, index) => (
              <span key={index} data-testid={`${isLogPage ? 'log' : 'row'}-cell-${rowIndex}-${index}`}>
                {column.render
                  ? column.render(column.dataIndex ? row[column.dataIndex] : undefined, row)
                  : String(column.dataIndex ? row[column.dataIndex] ?? '' : '')}
              </span>
            ))}
          </div>
        ))}
      </div>
    );
  },
}));

import { JobLogPage } from './job-logs';

const baseJobRow = {
  id: 9,
  name: '清理历史审计日志',
  handler: 'cleanup.audit_logs',
  cronExpression: '30 3 * * 0',
  payload: { days: 30 },
  timeoutSeconds: 120,
  maxRetries: 3,
  enabled: true,
  lastRunAt: '2026-09-14T10:00:01.500+08:00',
  nextRunAt: '2026-09-20T03:30:00+08:00',
  triggerType: 'manual',
  success: true,
  attempt: 1,
  startedAt: '2026-09-14T10:00:00+08:00',
  finishedAt: '2026-09-14T10:00:01.500+08:00',
  output: 'affected 3 records',
  errorMessage: '',
};

const runnerStatus = {
  available: true,
  workers: 2,
  queues: [
    { name: 'platform', pending: 1, active: 2, retry: 1, archived: 0, scheduled: 0 },
  ],
};

describe('JobPage', () => {
  beforeEach(() => {
    apiMocks.listJobsApi.mockReset().mockResolvedValue({ handlers: [baseJobRow.handler], items: [] });
    apiMocks.getJobRunnerStatusApi.mockReset().mockResolvedValue(runnerStatus);
    apiMocks.listJobLogsApi.mockReset().mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 20 });
    apiMocks.createJobApi.mockReset().mockResolvedValue({ id: 10 });
    apiMocks.updateJobApi.mockReset().mockResolvedValue(undefined);
    apiMocks.deleteJobApi.mockReset().mockResolvedValue(undefined);
    apiMocks.runJobApi.mockReset().mockResolvedValue(undefined);
    apiMocks.reload.mockReset().mockResolvedValue(undefined);
    routerMocks.navigate.mockReset();
    routerMocks.searchParams = new URLSearchParams('jobId=9&v=1');
    tabsMocks.retitles.mockReset();
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
    apiMocks.renderedRows = [];
    apiMocks.renderedLogRows = [];
    apiMocks.lastLoadData = null;
    apiMocks.lastColumns = [];
    apiMocks.lastActions = [];
    apiMocks.lastLogLoadData = null;
    apiMocks.lastLogColumns = [];
    apiMocks.lastLogSearchFilters = [];
    apiMocks.lastLogHideKeyword = false;
  });

  it('renders failure, running and scheduled log states on the log page', async () => {
    apiMocks.renderedLogRows = [
      { ...baseJobRow, triggerType: 'scheduled', success: false, errorMessage: 'boom' },
      { ...baseJobRow, success: null, finishedAt: null, output: '' },
    ];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });
    apiMocks.listJobLogsApi.mockResolvedValue({ items: apiMocks.renderedLogRows, total: 2, page: 1, pageSize: 20 });

    render(<StrictMode><JobLogPage /></StrictMode>);

    expect(await screen.findByText('失败')).toBeInTheDocument();
    expect(screen.getByText('运行中')).toBeInTheDocument();
    expect(screen.getByText('定时')).toBeInTheDocument();
    expect(screen.getByTestId('job-log-page')).toBeInTheDocument();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    const errorInfo = screen.getByLabelText('错误');
    fireEvent.mouseEnter(errorInfo);
    expect(await screen.findByText('boom')).toBeInTheDocument();
    expect(screen.getAllByText('—').length).toBeGreaterThan(0);
    // Output column: empty value shows an em dash placeholder.
    expect(screen.getByTestId('log-cell-1-7')).toHaveTextContent('—');
    expect(screen.getByTestId('log-cell-0-7')).toHaveTextContent('affected 3 records');
    expect(
      screen.getByTestId('log-cell-0-7').querySelector('.table-panel-ellipsis-tip'),
    ).toHaveTextContent('affected 3 records');
  });

  it('keeps only execution status and time range filters on the log page', async () => {
    apiMocks.renderedLogRows = [baseJobRow];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });
    render(<StrictMode><JobLogPage /></StrictMode>);

    const logPage = await screen.findByTestId('job-log-page');
    expect(logPage).toHaveAttribute('data-hide-keyword', 'true');
    expect(within(logPage).getByText('执行状态')).toBeInTheDocument();
    expect(within(logPage).getByText('执行时间段')).toBeInTheDocument();
    expect(apiMocks.lastLogSearchFilters.map((filter) => filter.key)).toEqual(['status', 'startedAt']);
    expect(apiMocks.lastLogSearchFilters[1].rangeKeys).toEqual(['startedAtFrom', 'startedAtTo']);
    expect(apiMocks.lastLogColumns.map((column) => column.title)).toEqual([
      '触发方式', '处理器参数', '状态', '尝试', '开始时间', '结束时间', '耗时(ms)', '输出',
    ]);
    expect(screen.getByText('{"days":30}')).toBeInTheDocument();
    expect(screen.getByRole('heading', {
      name: `「${baseJobRow.name} (${baseJobRow.handler})」日志列表`,
    })).toBeInTheDocument();
    expect(tabsMocks.retitles).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: '返回任务列表' })).not.toBeInTheDocument();
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();

    const started = apiMocks.lastLogColumns.find((column) => column.dataIndex === 'startedAt')!;
    const finished = apiMocks.lastLogColumns.find((column) => column.dataIndex === 'finishedAt')!;
    expect(started).toMatchObject({ width: 220, ellipsis: false });
    expect(finished).toMatchObject({ width: 220, ellipsis: false });
    expect(started.onCell?.().style).toEqual({ whiteSpace: 'nowrap' });
    expect(finished.onCell?.().style).toEqual({ whiteSpace: 'nowrap' });
    expect(started.onHeaderCell?.().style).toEqual({ whiteSpace: 'nowrap' });
    expect(finished.onHeaderCell?.().style).toEqual({ whiteSpace: 'nowrap' });

    for (const title of ['触发方式', '处理器参数', '状态', '尝试', '耗时(ms)', '输出']) {
      const column = apiMocks.lastLogColumns.find((item) => item.title === title)!;
      expect(column.width).toBeUndefined();
      expect(column.ellipsis).toBe(false);
      expect(column.onHeaderCell?.().style).toEqual({ whiteSpace: 'nowrap' });
    }
    const output = apiMocks.lastLogColumns.find((column) => column.dataIndex === 'output')!;
    expect(output.onCell).toBeUndefined();

    await apiMocks.lastLogLoadData!({
      keyword: '',
      page: 1,
      pageSize: 20,
      filters: {
        status: 'false',
        startedAtFrom: '2026-09-01T00:00:00.000Z',
        startedAtTo: '2026-09-30T23:59:59.999Z',
      },
    });
    expect(apiMocks.listJobLogsApi).toHaveBeenLastCalledWith(9, expect.objectContaining({
      success: 'false',
      startedAtFrom: '2026-09-01T00:00:00.000Z',
      startedAtTo: '2026-09-30T23:59:59.999Z',
    }));
  });
});
