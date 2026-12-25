import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ResourceRecord } from '@/api/system';
import i18n from '@/i18n';

const apiMocks = vi.hoisted(() => ({
  listLoginLogsApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  listLoginLogsApi: apiMocks.listLoginLogsApi,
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
      render?: (value: unknown, row: ResourceRecord) => ReactNode;
    }>;
    dataSource: ResourceRecord[];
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
  ),
}));

import { LoginLogPage } from './login-logs';

describe('LoginLogPage', () => {
  beforeEach(() => {
    void i18n.changeLanguage('zh-CN');
    apiMocks.listLoginLogsApi.mockResolvedValue({ items: [], total: 0, page: 1, pageSize: 20 });
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('shows online-user fields and a focusable failure reason tooltip', async () => {
    apiMocks.listLoginLogsApi.mockResolvedValue({
      items: [
        {
          id: 11,
          username: 'admin',
          nickname: '管理员',
          loginMethod: 'password',
          ip: '10.0.0.8',
          location: '内网',
          userAgent: 'Mozilla/5.0 (Linux; Android 16; Pixel 10 Build/AP3A) Chrome/157.0.0.0 Mobile Safari/537.36',
          createdAt: '2026-11-29T08:30:00Z',
          success: false,
          failureReason: '密码错误',
        },
        {
          id: 12,
          username: 'editor',
          nickname: '编辑',
          loginMethod: 'oauth:wechat',
          ip: '8.8.8.8',
          location: '美国',
          userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0) Version/18.0 Mobile/15E148 Safari/604.1',
          createdAt: '2026-11-29T09:30:00Z',
          success: true,
          failureReason: '',
        },
      ],
      total: 2,
      page: 1,
      pageSize: 20,
    });

    render(<LoginLogPage />);

    expect(await screen.findByText('Pixel 10')).toBeInTheDocument();
    expect(screen.getByText('Chrome 157')).toBeInTheDocument();
    expect(screen.getByText('iPhone')).toBeInTheDocument();
    expect(screen.getByText('管理员')).toBeInTheDocument();
    expect(screen.getByText('账号密码')).toBeInTheDocument();
    expect(screen.getByText('微信扫码')).toBeInTheDocument();
    for (const title of ['账号', '昵称', '登录来源', 'IP 地址', 'IP 归属地', '设备', '浏览器', '登录时间', '结果']) {
      expect(screen.getByRole('columnheader', { name: title })).toBeInTheDocument();
    }
    expect(screen.getByText('失败')).toBeInTheDocument();
    expect(screen.getByText('成功')).toBeInTheDocument();

    const help = screen.getByLabelText('失败原因: 密码错误');
    expect(help).toHaveAttribute('tabindex', '0');
    expect(help).not.toHaveStyle({ color: 'var(--ant-color-error)' });
    expect(screen.getAllByLabelText(/^失败原因:/)).toHaveLength(1);
    fireEvent.mouseEnter(help);
    expect(await screen.findByRole('tooltip')).toHaveTextContent('密码错误');
    fireEvent.mouseLeave(help);
    await waitFor(() => expect(screen.queryByRole('tooltip')).not.toBeInTheDocument());
    fireEvent.focus(help);
    expect(await screen.findByRole('tooltip')).toHaveTextContent('密码错误');
  });

  it('applies account, IP and failed-result filters without dropping false', async () => {
    render(<LoginLogPage />);
    await waitFor(() => expect(apiMocks.listLoginLogsApi).toHaveBeenCalled());

    fireEvent.change(screen.getByPlaceholderText('账号'), { target: { value: 'admin' } });
    fireEvent.change(screen.getByPlaceholderText('IP 地址'), { target: { value: '10.' } });

    const resultCombobox = screen.getByRole('combobox', { name: '结果' });
    const resultSelect = resultCombobox.closest('.ant-select') as HTMLElement;
    // The range picker mirrors the field label into both placeholders; the label
    // is 登录时间段 (it was 登录时间 before the wording was made explicit).
    const dateInputs = screen.getAllByPlaceholderText('登录时间段');
    expect(dateInputs).toHaveLength(2);
    const startDate = dateInputs[0];
    // DataTablePage derives select placeholders via allFieldPlaceholder("结果"),
    // and antd v6 names the node .ant-select-selection-placeholder.
    expect(resultSelect.querySelector('[class*="placeholder"]')).toHaveTextContent(
      '全部结果',
    );
    expect(
      resultCombobox.compareDocumentPosition(startDate) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();

    fireEvent.mouseDown(resultCombobox);
    const failedOption = await screen.findByText('失败', {
      selector: '.ant-select-item-option-content',
    });
    fireEvent.click(failedOption);
    await waitFor(() => expect(resultSelect).toHaveTextContent('失败'));
    fireEvent.click(screen.getByRole('button', { name: '搜索' }));

    await waitFor(() =>
      expect(apiMocks.listLoginLogsApi).toHaveBeenLastCalledWith(
        expect.objectContaining({ username: 'admin', ip: '10.', success: false }),
      ),
    );

    fireEvent.click(screen.getByRole('button', { name: '重置' }));
    await waitFor(() => {
      const lastParams = apiMocks.listLoginLogsApi.mock.calls.at(-1)?.[0];
      expect(lastParams.success).toBeUndefined();
      expect(lastParams.username).toBe('');
    });
  });

  it('filters by login source using password and oauth provider options', async () => {
    render(<LoginLogPage />);
    await waitFor(() => expect(apiMocks.listLoginLogsApi).toHaveBeenCalled());

    const sourceCombobox = screen.getByRole('combobox', { name: '登录来源' });
    fireEvent.mouseDown(sourceCombobox);
    const optionTexts = Array.from(
      document.querySelectorAll('.ant-select-item-option-content'),
    ).map((node) => node.textContent);
    expect(optionTexts[0]).toBe('账号密码');
    expect(optionTexts).toContain('微信扫码');
    expect(optionTexts).toContain('GitHub');

    const wechatOption = await screen.findByText('微信扫码', {
      selector: '.ant-select-item-option-content',
    });
    fireEvent.click(wechatOption);
    fireEvent.click(screen.getByRole('button', { name: '搜索' }));

    await waitFor(() =>
      expect(apiMocks.listLoginLogsApi).toHaveBeenLastCalledWith(
        expect.objectContaining({ loginMethod: 'oauth:wechat' }),
      ),
    );
  });
});
