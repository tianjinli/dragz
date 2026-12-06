import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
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

import { JobLogPage, JobPage } from './tools';

const baseJobRow = {
  id: 9,
  name: '清理历史审计日志',
  handler: 'cleanup.audit_logs',
  cronExpression: '30 3 * * 0',
  payload: { days: 30 },
  timeoutSeconds: 120,
  maxRetries: 3,
  status: 1,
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

async function chooseSelect(label: string, option: string) {
  const select = await screen.findByLabelText(label);
  fireEvent.mouseDown(select);
  const node = await waitFor(() => {
    const match = Array.from(document.querySelectorAll<HTMLElement>('.ant-select-item-option'))
      .find((item) => item.title === option || item.textContent === option);
    expect(match).toBeDefined();
    return match as HTMLElement;
  });
  fireEvent.click(node);
}

async function fillValidJob() {
  fireEvent.change(await screen.findByLabelText('任务名称'), { target: { value: '夜间归档' } });
  await chooseSelect('处理器', baseJobRow.handler);
  fireEvent.change(await screen.findByLabelText('Cron 表达式'), { target: { value: '0 2 * * *' } });
  fireEvent.change(await screen.findByLabelText('参数 JSON'), { target: { value: '{"days": 7}' } });
}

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

  it('runs a job immediately and opens its log tab', async () => {
    apiMocks.renderedRows = [baseJobRow];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });

    render(
      <StrictMode>
        <JobPage />
      </StrictMode>,
    );

    fireEvent.click(screen.getByRole('button', { name: '立即执行' }));

    await waitFor(() => expect(apiMocks.runJobApi).toHaveBeenCalledWith(9));
    await waitFor(() => expect(apiMocks.reload).toHaveBeenCalled());
    expect(routerMocks.navigate).toHaveBeenCalledWith(
      expect.stringMatching(/^\/operations\/job-logs\?jobId=9&v=\d+$/),
    );
    expect(screen.getByTestId('job-list-page')).toBeInTheDocument();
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
    // Output column: empty value renders nothing (single-line truncation handled by the cell).
    expect(screen.getByTestId('log-cell-1-7')).toBeEmptyDOMElement();
    expect(screen.getByTestId('log-cell-0-7')).toHaveTextContent('affected 3 records');
  });

  it('creates a job with defaults and the entered configuration', async () => {
    render(<StrictMode><JobPage /></StrictMode>);

    fireEvent.click(await screen.findByRole('button', { name: '新建任务' }));
    await screen.findByRole('dialog');
    const timeoutField = document
      .getElementById('timeoutSeconds')!
      .closest('.ant-form-item') as HTMLElement;
    expect(within(timeoutField).getByText('超时时间')).toBeInTheDocument();
    expect(within(timeoutField).getByText('秒')).toBeInTheDocument();
    expect(document.getElementById('timeoutSeconds')).toHaveValue('60');
    expect(document.getElementById('maxRetries')).toHaveValue('1');
    expect(document.getElementById('payload')).toHaveValue('{}');
    expect(within(screen.getByRole('dialog')).queryByRole('switch')).not.toBeInTheDocument();

    await fillValidJob();
    fireEvent.change(document.getElementById('timeoutSeconds')!, { target: { value: '90' } });
    fireEvent.change(document.getElementById('maxRetries')!, { target: { value: '2' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(apiMocks.createJobApi).toHaveBeenCalledWith({
      name: '夜间归档',
      handler: baseJobRow.handler,
      cronExpression: '0 2 * * *',
      payload: { days: 7 },
      timeoutSeconds: 90,
      maxRetries: 2,
      status: 1,
    }));
    expect(await screen.findByText('任务已保存')).toBeInTheDocument();
  });

  it('loads an existing job for editing and saves changes', async () => {
    apiMocks.renderedRows = [baseJobRow];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });
    render(<StrictMode><JobPage /></StrictMode>);

    fireEvent.click(screen.getByRole('button', { name: '编辑' }));
    await screen.findByRole('dialog');

    expect(await screen.findByLabelText('任务名称')).toHaveValue(baseJobRow.name);
    expect(screen.getByLabelText('Cron 表达式')).toHaveValue(baseJobRow.cronExpression);
    expect(screen.getByLabelText('参数 JSON')).toHaveValue(JSON.stringify(baseJobRow.payload, null, 2));
    expect(document.getElementById('timeoutSeconds')).toHaveValue('120');
    expect(document.getElementById('maxRetries')).toHaveValue('3');

    fireEvent.change(screen.getByLabelText('任务名称'), { target: { value: '清理审计日志（90 天）' } });
    fireEvent.change(screen.getByLabelText('参数 JSON'), { target: { value: '{"days": 90}' } });
    fireEvent.change(document.getElementById('maxRetries')!, { target: { value: '0' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(apiMocks.updateJobApi).toHaveBeenCalledWith(9, {
      name: '清理审计日志（90 天）',
      handler: baseJobRow.handler,
      cronExpression: baseJobRow.cronExpression,
      payload: { days: 90 },
      timeoutSeconds: 120,
      maxRetries: 0,
      status: 1,
    }));
    expect(apiMocks.createJobApi).not.toHaveBeenCalled();
  });

  it('rejects invalid cron fields and non-object payload', async () => {
    render(<StrictMode><JobPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新建任务' }));
    await screen.findByRole('dialog');

    fireEvent.change(await screen.findByLabelText('任务名称'), { target: { value: '非法任务' } });
    await chooseSelect('处理器', baseJobRow.handler);
    fireEvent.change(screen.getByLabelText('Cron 表达式'), { target: { value: '0 2 * *' } });
    fireEvent.change(screen.getByLabelText('参数 JSON'), { target: { value: '[]' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    expect(await screen.findByText('Cron 表达式必须包含 5 段')).toBeInTheDocument();
    expect(await screen.findByText('参数必须是有效的 JSON 对象')).toBeInTheDocument();
    expect(apiMocks.createJobApi).not.toHaveBeenCalled();
  }, 120000);

  it('fills the cron field from presets', async () => {
    render(<StrictMode><JobPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新建任务' }));
    await screen.findByRole('dialog');

    const picker = screen.getByRole('button', { name: '选择 Cron 表达式' });
    expect(picker).not.toHaveAttribute('title');
    expect(screen.getByLabelText('Cron 表达式').closest('.ant-input-affix-wrapper')).toContainElement(picker);
    fireEvent.click(picker);
    fireEvent.click(await screen.findByRole('button', { name: /每天 03:00/ }));
    expect(screen.getByLabelText('Cron 表达式')).toHaveValue('0 3 * * *');
  }, 90000);

  it('ignores timeout and retry input outside the allowed ranges', async () => {
    render(<StrictMode><JobPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新建任务' }));
    await screen.findByRole('dialog');

    await fillValidJob();
    fireEvent.change(document.getElementById('timeoutSeconds')!, { target: { value: '0' } });
    fireEvent.change(document.getElementById('maxRetries')!, { target: { value: '11' } });
    fireEvent.submit(document.getElementById('timeoutSeconds')!.closest('form')!);

    await waitFor(() => expect(apiMocks.createJobApi).toHaveBeenCalledWith(
      expect.objectContaining({ timeoutSeconds: 60, maxRetries: 1 }),
    ));
  });

  it('requires confirmation before deleting and refreshes after confirmation', async () => {
    apiMocks.renderedRows = [baseJobRow];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });
    render(<StrictMode><JobPage /></StrictMode>);

    fireEvent.click(screen.getByRole('button', { name: '删除' }));
    expect(apiMocks.deleteJobApi).not.toHaveBeenCalled();
    fireEvent.click(await screen.findByRole('button', { name: /确\s*定/ }));

    await waitFor(() => expect(apiMocks.deleteJobApi).toHaveBeenCalledWith(9));
    await waitFor(() => expect(apiMocks.reload).toHaveBeenCalled());
    expect(await screen.findByText('任务已删除')).toBeInTheDocument();
  });

  it('renders platform queue status without blocking the job list', async () => {
    apiMocks.renderedRows = [baseJobRow];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });
    render(<StrictMode><JobPage /></StrictMode>);

    expect(await screen.findByText(/Runner 在线/)).toHaveTextContent('Worker 2');
    expect(screen.getByText(/平台/)).toHaveTextContent('待处理 1 / 运行中 2 / 重试 1');
    expect(screen.getByTestId('row-0')).toHaveTextContent(baseJobRow.name);
    expect(apiMocks.getJobRunnerStatusApi).toHaveBeenCalled();
  });

  it('lays out the drawer vertically and surfaces cron help text', async () => {
    apiMocks.listJobsApi.mockResolvedValue({
      handlers: ['outbox.publish', baseJobRow.handler],
      items: [],
    });
    render(<StrictMode><JobPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新建任务' }));
    await screen.findByRole('dialog');

    expect(document.querySelector('form')).toHaveClass('ant-form-vertical');
    expect(screen.getByRole('button', { name: '选择 Cron 表达式' })).toBeInTheDocument();
    expect(screen.queryByLabelText('任务编码')).not.toBeInTheDocument();
    expect(screen.getByLabelText('任务名称', { selector: 'input' })).toBeInTheDocument();
    expect(screen.getByLabelText('处理器')).toBeInTheDocument();
    expect(screen.queryByPlaceholderText('请输入任务名称')).toBeNull();
    expect(screen.getByText('例如：0 3 * * *')).toBeInTheDocument();
    expect(screen.getByText('例如：{"key": "value"}')).toBeInTheDocument();
    expect(screen.queryByPlaceholderText('请输入超时秒数')).toBeNull();
    expect(screen.queryByPlaceholderText('请输入重试次数')).toBeNull();
    expect(within(screen.getByRole('dialog')).queryByRole('switch')).not.toBeInTheDocument();
  });

  it('builds a cron expression from the visual custom editor', async () => {
    render(<StrictMode><JobPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新建任务' }));
    await screen.findByRole('dialog');

    fireEvent.click(screen.getByRole('button', { name: '选择 Cron 表达式' }));
    fireEvent.click(await screen.findByRole('button', { name: '自定义表达式' }));

    expect(screen.getByRole('tab', { name: '分钟' })).toHaveTextContent('*');
    // 日/周 tab 的额外类型与常规类型在同一个 Segmented（同一行），不再单独换行。
    fireEvent.click(screen.getByRole('tab', { name: '日' }));
    const typeGroup = screen.getByText('本月最后一日').closest('.ant-segmented') as HTMLElement;
    expect(within(typeGroup).getByText('任意值')).toBeInTheDocument();
    expect(within(typeGroup).getByText('不指定')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('tab', { name: '小时' }));
    fireEvent.click(screen.getByText('范围').closest('label') as HTMLElement);
    expect(screen.queryByPlaceholderText('起始值')).toBeNull();
    expect(screen.queryByPlaceholderText('结束值')).toBeNull();
    fireEvent.click(screen.getByText('间隔').closest('label') as HTMLElement);
    expect(screen.queryByPlaceholderText('步长')).toBeNull();
    fireEvent.click(screen.getByText('指定').closest('label') as HTMLElement);
    const specificSelect = document.querySelector(
      '.ant-modal .ant-select',
    ) as HTMLElement;
    expect(specificSelect).not.toBeNull();

    fireEvent.mouseDown(specificSelect);
    const option = await waitFor(() => {
      const match = Array.from(document.querySelectorAll<HTMLElement>('.ant-select-item-option'))
        .find((item) => item.textContent === '2');
      expect(match).toBeDefined();
      return match as HTMLElement;
    });
    fireEvent.click(option);
    fireEvent.click(screen.getAllByRole('button', { name: /确\s*定/ }).at(-1)!);

    expect(screen.getByLabelText('Cron 表达式')).toHaveValue('* 2 * * *');
  }, 120000);

  it('shows Runner offline when status loading fails and still renders jobs', async () => {
    apiMocks.renderedRows = [baseJobRow];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });
    apiMocks.getJobRunnerStatusApi.mockRejectedValue(new Error('unavailable'));
    render(<StrictMode><JobPage /></StrictMode>);

    expect(await screen.findByText(/Runner 离线/)).toBeInTheDocument();
    expect(screen.getByTestId('row-0')).toHaveTextContent(baseJobRow.name);
    expect(apiMocks.listJobsApi).toHaveBeenCalled();
  });

  it('uses the requested search fields, columns and icon-only create button', async () => {
    apiMocks.renderedRows = [baseJobRow];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });
    render(<StrictMode><JobPage /></StrictMode>);

    const page = await screen.findByTestId('job-list-page');
    expect(page).toHaveAttribute('data-hide-keyword', 'true');
    expect(page).toHaveAttribute('data-show-all-actions', 'true');
    expect(within(page).getByText('任务名称')).toBeInTheDocument();
    expect(within(page).getByText('处理器')).toBeInTheDocument();
    expect(within(page).getByText('状态')).toBeInTheDocument();
    expect(apiMocks.lastColumns.map((column) => column.title)).toEqual([
      '任务名称', '处理器', 'Cron 表达式', '处理器参数', '状态', '执行时间',
    ]);
    expect(apiMocks.lastActions.map((action) => action.label)).toEqual([
      '立即执行', '执行日志', '编辑', '删除',
    ]);
    const deleteAction = apiMocks.lastActions.find((action) => action.label === '删除');
    expect(deleteAction?.confirmName?.({ name: '数据清理任务' })).toBe('数据清理任务');

    const create = screen.getByRole('button', { name: '新建任务' });
    expect(create.textContent).toBe('');
    expect(create.querySelector('svg')).not.toBeNull();
  });

  it('filters jobs by name only', async () => {
    const other = {
      ...baseJobRow,
      id: 10,
      name: '夜间归档',
      handler: 'other.handler',
      cronExpression: '0 2 * * *',
    };
    apiMocks.listJobsApi.mockResolvedValue({
      handlers: [baseJobRow.handler, other.handler],
      items: [baseJobRow, other],
    });
    render(<StrictMode><JobPage /></StrictMode>);
    await waitFor(() => expect(apiMocks.lastLoadData).not.toBeNull());

    const loadData = apiMocks.lastLoadData!;
    const query = (name: string) => ({
      keyword: '',
      page: 1,
      pageSize: 20,
      filters: { name },
    });
    await expect(loadData(query('审计'))).resolves.toEqual([baseJobRow]);
    await expect(loadData(query('归档'))).resolves.toEqual([other]);
    await expect(loadData(query('cleanup_audit_logs'))).resolves.toEqual([]);
    await expect(loadData(query('30 3'))).resolves.toEqual([]);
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

  it('opens the execution log tab from the log icon', async () => {
    apiMocks.renderedRows = [baseJobRow];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });
    render(<StrictMode><JobPage /></StrictMode>);

    fireEvent.click(await screen.findByRole('button', { name: '执行日志' }));

    expect(routerMocks.navigate).toHaveBeenCalledWith(
      expect.stringMatching(/^\/operations\/job-logs\?jobId=9&v=\d+$/),
    );
    expect(screen.getByTestId('job-list-page')).toBeInTheDocument();
  });
});
