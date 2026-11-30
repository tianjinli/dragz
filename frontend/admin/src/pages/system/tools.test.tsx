import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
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
    loadData,
    columns = [],
    actions = [],
    extra,
  }: {
    title: string;
    loadData: (query: { keyword: string; page: number; pageSize: number; filters: Record<string, unknown> }) => unknown;
    columns?: Array<{ dataIndex?: string; render?: (value: unknown, row: Record<string, unknown>) => unknown }>;
    actions?: Array<{
      label: string;
      danger?: boolean;
      onClick: (row: Record<string, unknown>, reload: () => Promise<void>) => unknown;
    }>;
    extra?: React.ReactNode;
  }) => {
    void loadData({ keyword: '', page: 1, pageSize: 20, filters: {} });
    const rows = title === ''
      ? apiMocks.renderedLogRows as Array<Record<string, unknown>>
      : apiMocks.renderedRows as Array<Record<string, unknown>>;
    return (
      <div>
        <h2>{title}</h2>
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
          <div key={rowIndex} data-testid={`${title ? 'row' : 'log-row'}-${rowIndex}`}>
            {columns.map((column, index) => (
              <span key={index}>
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

import { JobPage } from './tools';

const baseJobRow = {
  id: 9,
  name: '清理历史审计日志',
  code: 'cleanup_audit_logs',
  handler: 'maintenance.cleanup_audit_logs',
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
    { name: 'default', pending: 3, active: 1, retry: 2, archived: 0, scheduled: 0 },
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
  fireEvent.change(await screen.findByLabelText('任务编码'), { target: { value: 'nightly_archive' } });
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
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
    apiMocks.renderedRows = [];
    apiMocks.renderedLogRows = [];
  });

  it('runs a job immediately, refreshes the list and shows the log result', async () => {
    apiMocks.renderedRows = [baseJobRow];
    apiMocks.renderedLogRows = [baseJobRow];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });
    apiMocks.listJobLogsApi.mockResolvedValue({ items: [baseJobRow], total: 1, page: 1, pageSize: 20 });

    render(
      <StrictMode>
        <JobPage />
      </StrictMode>,
    );

    fireEvent.click(screen.getByRole('button', { name: '立即执行' }));

    await waitFor(() => expect(apiMocks.runJobApi).toHaveBeenCalledWith(9));
    await waitFor(() => expect(apiMocks.reload).toHaveBeenCalled());

    expect(await screen.findByText('成功')).toBeInTheDocument();
    expect(screen.getByText('手动')).toBeInTheDocument();
    expect(screen.getByText('1500')).toBeInTheDocument();
    expect(screen.getByText('affected 3 records')).toBeInTheDocument();
  });

  it('renders failure, running and scheduled log states', async () => {
    apiMocks.renderedRows = [baseJobRow];
    apiMocks.renderedLogRows = [
      { ...baseJobRow, triggerType: 'scheduled', success: false, errorMessage: 'boom' },
      { ...baseJobRow, success: null, finishedAt: null },
    ];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });
    apiMocks.listJobLogsApi.mockResolvedValue({ items: apiMocks.renderedLogRows, total: 2, page: 1, pageSize: 20 });

    render(
      <StrictMode>
        <JobPage />
      </StrictMode>,
    );

    fireEvent.click(screen.getByRole('button', { name: '执行日志' }));

    expect(await screen.findByText('失败')).toBeInTheDocument();
    expect(screen.getByText('运行中')).toBeInTheDocument();
    expect(screen.getByText('定时')).toBeInTheDocument();
    expect(screen.getByText('boom')).toBeInTheDocument();
    expect(screen.getAllByText('—').length).toBeGreaterThan(0);
  });

  it('creates a job with defaults and the entered configuration', async () => {
    render(<StrictMode><JobPage /></StrictMode>);

    fireEvent.click(await screen.findByRole('button', { name: '新建任务' }));
    await screen.findByRole('dialog');
    expect(document.getElementById('timeoutSeconds')).toHaveValue('60');
    expect(document.getElementById('maxRetries')).toHaveValue('1');
    expect(document.getElementById('payload')).toHaveValue('{}');
    expect(document.getElementById('status')?.closest('.ant-select')).toHaveTextContent('启用');

    await fillValidJob();
    fireEvent.change(document.getElementById('timeoutSeconds')!, { target: { value: '90' } });
    fireEvent.change(document.getElementById('maxRetries')!, { target: { value: '2' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() => expect(apiMocks.createJobApi).toHaveBeenCalledWith({
      name: '夜间归档',
      code: 'nightly_archive',
      handler: baseJobRow.handler,
      cronExpression: '0 2 * * *',
      payload: { days: 7 },
      timeoutSeconds: 90,
      maxRetries: 2,
      status: 1,
    }));
    expect(await screen.findByText('任务已保存')).toBeInTheDocument();
  });

  it('loads an existing job for editing, keeps code read-only and saves changes', async () => {
    apiMocks.renderedRows = [baseJobRow];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });
    render(<StrictMode><JobPage /></StrictMode>);

    fireEvent.click(screen.getByRole('button', { name: '编辑' }));
    await screen.findByRole('dialog');

    expect(await screen.findByLabelText('任务编码')).toHaveAttribute('readonly');
    expect(screen.getByLabelText('任务编码')).toHaveValue(baseJobRow.code);
    expect(screen.getByLabelText('任务名称')).toHaveValue(baseJobRow.name);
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
      code: baseJobRow.code,
      handler: baseJobRow.handler,
      cronExpression: baseJobRow.cronExpression,
      payload: { days: 90 },
      timeoutSeconds: 120,
      maxRetries: 0,
      status: 1,
    }));
    expect(apiMocks.createJobApi).not.toHaveBeenCalled();
  });

  it('rejects invalid job code, cron fields and non-object payload', async () => {
    render(<StrictMode><JobPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新建任务' }));
    await screen.findByRole('dialog');

    fireEvent.change(await screen.findByLabelText('任务名称'), { target: { value: '非法任务' } });
    fireEvent.change(screen.getByLabelText('任务编码'), { target: { value: 'Bad_code' } });
    await chooseSelect('处理器', baseJobRow.handler);
    fireEvent.change(screen.getByLabelText('Cron 表达式'), { target: { value: '0 2 * *' } });
    fireEvent.change(screen.getByLabelText('参数 JSON'), { target: { value: '[]' } });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    expect(await screen.findByText('请输入 3–128 位编码：小写字母开头，仅包含小写字母、数字、_、. 或 -')).toBeInTheDocument();
    expect(await screen.findByText('Cron 表达式必须包含 5 段')).toBeInTheDocument();
    expect(await screen.findByText('参数必须是有效的 JSON 对象')).toBeInTheDocument();
    expect(apiMocks.createJobApi).not.toHaveBeenCalled();
  });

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

  it('renders platform and tenant queue status without blocking the job list', async () => {
    apiMocks.renderedRows = [baseJobRow];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });
    render(<StrictMode><JobPage /></StrictMode>);

    expect(await screen.findByText(/Runner 在线/)).toHaveTextContent('Worker 2');
    expect(screen.getByText(/平台/)).toHaveTextContent('待处理 1 / 运行中 2 / 重试 1');
    expect(screen.getByText(/租户/)).toHaveTextContent('待处理 3 / 运行中 1 / 重试 2');
    expect(screen.getByTestId('row-0')).toHaveTextContent(baseJobRow.name);
    expect(apiMocks.getJobRunnerStatusApi).toHaveBeenCalled();
  });

  it('explains scheduler sync, overlap and the platform queue', async () => {
    apiMocks.listJobsApi.mockResolvedValue({
      handlers: ['outbox.publish', baseJobRow.handler],
      items: [],
    });
    render(<StrictMode><JobPage /></StrictMode>);
    fireEvent.click(await screen.findByRole('button', { name: '新建任务' }));

    expect(await screen.findByText(/数秒内同步到调度器/)).toBeInTheDocument();
    expect(screen.getByText(/不会再次入队/)).toBeInTheDocument();
    await chooseSelect('处理器', 'outbox.publish');
    expect(await screen.findByText(/不占当前租户的并发名额/)).toBeInTheDocument();
  });

  it('shows Runner offline when status loading fails and still renders jobs', async () => {
    apiMocks.renderedRows = [baseJobRow];
    apiMocks.listJobsApi.mockResolvedValue({ handlers: [baseJobRow.handler], items: [baseJobRow] });
    apiMocks.getJobRunnerStatusApi.mockRejectedValue(new Error('unavailable'));
    render(<StrictMode><JobPage /></StrictMode>);

    expect(await screen.findByText(/Runner 离线/)).toBeInTheDocument();
    expect(screen.getByTestId('row-0')).toHaveTextContent(baseJobRow.name);
    expect(apiMocks.listJobsApi).toHaveBeenCalled();
  });
});
