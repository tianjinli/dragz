import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { MailLog } from '@/api/system';
import i18n from '@/i18n';

const apiMocks = vi.hoisted(() => ({
  listMailLogsApi: vi.fn(),
  listDictionaryValuesApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  listMailLogsApi: apiMocks.listMailLogsApi,
  listDictionaryValuesApi: apiMocks.listDictionaryValuesApi,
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
      render?: (value: unknown, row: MailLog) => ReactNode;
    }>;
    dataSource: MailLog[];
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
              const value = column.dataIndex ? row[column.dataIndex as keyof MailLog] : undefined;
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

import { MailLogPage } from './mail-log';

describe('MailLogPage', () => {
  beforeEach(() => {
    void i18n.changeLanguage('zh-CN');
    apiMocks.listMailLogsApi.mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 20 });
    apiMocks.listDictionaryValuesApi.mockResolvedValue({
      displayType: 'dropdown',
      items: [
        { id: 1, label: '邀请邮件', value: 'invite' },
        { id: 2, label: '测试邮件', value: 'test' },
        { id: 3, label: '验证码邮件', value: 'verify' },
      ],
    });
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('renders one row per delivery attempt with source and status', async () => {
    apiMocks.listMailLogsApi.mockResolvedValue({
      items: [
        {
          id: 21,
          tenantId: 3,
          source: 'invite',
          recipient: 'new@example.com',
          subject: '邀请你加入 Dragz',
          content: '您已被邀请加入 Dragz，请点击下方链接接受邀请。',
          status: 'sent',
          error: '',
          createdAt: '2026-12-05T01:20:00Z',
        },
        {
          id: 20,
          tenantId: 0,
          source: 'test',
          recipient: 'ops@example.com',
          subject: '邮件配置测试',
          content: '这是一封来自 Dragz 管理后台的测试邮件。',
          status: 'failed',
          error: 'dial tcp 465: connection refused',
          createdAt: '2026-12-05T01:10:00Z',
        },
      ],
      total: 2,
      page: 1,
      pageSize: 20,
    });

    render(<MailLogPage />);

    expect(await screen.findByText('new@example.com')).toBeInTheDocument();
    for (const title of ['收件人', '主题', '内容', '来源', '状态', '创建时间']) {
      expect(screen.getByRole('columnheader', { name: title })).toBeInTheDocument();
    }
    expect(screen.queryByRole('columnheader', { name: '错误信息' })).not.toBeInTheDocument();
    expect(screen.getByText('您已被邀请加入 Dragz，请点击下方链接接受邀请。')).toBeInTheDocument();
    expect(screen.getByText('邀请邮件')).toBeInTheDocument();
    expect(screen.getByText('测试邮件')).toBeInTheDocument();
    expect(screen.getByText('已发送')).toBeInTheDocument();
    expect(screen.getByText('发送失败')).toBeInTheDocument();

    // 失败原因只在帮助图标的悬浮提示里出现。
    expect(screen.queryByText('dial tcp 465: connection refused')).not.toBeInTheDocument();
    const hint = document.querySelector('.mail-log-error-hint');
    expect(hint).toBeInTheDocument();
    fireEvent.mouseEnter(hint!);
    expect(await screen.findByRole('tooltip')).toHaveTextContent('dial tcp 465: connection refused');
  });

  it('renders source labels from the mail_source dictionary, not the i18n keys', async () => {
    apiMocks.listDictionaryValuesApi.mockResolvedValue({
      displayType: 'dropdown',
      items: [
        { id: 1, label: '字典-邀请', value: 'invite' },
        { id: 2, label: '字典-测试', value: 'test' },
      ],
    });
    apiMocks.listMailLogsApi.mockResolvedValue({
      items: [{ id: 1, tenantId: 0, source: 'invite', recipient: 'a@b.com', subject: 's', content: 'c', status: 'sent', error: '', createdAt: '2026-12-05T01:20:00Z' }],
      total: 1,
      page: 1,
      pageSize: 20,
    });

    render(<MailLogPage />);

    expect(await screen.findByText('字典-邀请')).toBeInTheDocument();
    expect(screen.queryByText('邀请邮件')).not.toBeInTheDocument();
    await waitFor(() =>
      expect(apiMocks.listDictionaryValuesApi).toHaveBeenCalledWith('mail_source'),
    );
  });

  it('sends keyword and status to the API and resets both', async () => {
    render(<MailLogPage />);
    await waitFor(() => expect(apiMocks.listMailLogsApi).toHaveBeenCalled());

    fireEvent.change(screen.getByPlaceholderText('收件人或主题'), {
      target: { value: 'example.com' },
    });

    const statusCombobox = screen.getByRole('combobox');
    fireEvent.mouseDown(statusCombobox);
    const failedOption = await screen.findByText('发送失败', {
      selector: '.ant-select-item-option-content',
    });
    fireEvent.click(failedOption);
    fireEvent.click(screen.getByRole('button', { name: '查询' }));

    await waitFor(() =>
      expect(apiMocks.listMailLogsApi).toHaveBeenLastCalledWith(
        expect.objectContaining({ keyword: 'example.com', status: 'failed', page: 1 }),
      ),
    );

    fireEvent.click(screen.getByRole('button', { name: '重置' }));
    await waitFor(() => {
      const lastParams = apiMocks.listMailLogsApi.mock.calls.at(-1)?.[0];
      expect(lastParams.status).toBeUndefined();
      expect(lastParams.keyword).toBeUndefined();
    });
  });
});
