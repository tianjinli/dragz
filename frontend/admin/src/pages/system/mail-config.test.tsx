import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  createResourceApi: vi.fn(),
  listResourceApi: vi.fn(),
  setDefaultMailConfigApi: vi.fn(),
  testMailConfigApi: vi.fn(),
  unsetDefaultMailConfigApi: vi.fn(),
  updateResourceApi: vi.fn(),
  updateResourceEnabledApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  createResourceApi: apiMocks.createResourceApi,
  deleteResourceApi: vi.fn(),
  getResourceApi: vi.fn(),
  listResourceApi: apiMocks.listResourceApi,
  setDefaultMailConfigApi: apiMocks.setDefaultMailConfigApi,
  testMailConfigApi: apiMocks.testMailConfigApi,
  unsetDefaultMailConfigApi: apiMocks.unsetDefaultMailConfigApi,
  updateResourceApi: apiMocks.updateResourceApi,
  updateResourceEnabledApi: apiMocks.updateResourceEnabledApi,
  updateResourceStatusApi: apiMocks.updateResourceEnabledApi,
}));
vi.mock('@/stores/access', () => ({ hasAccessByCodes: () => true }));

const preferencesState = {
  preferences: {
    custom: { defaultTableSize: 20, enableFormFullscreen: false },
  },
};
vi.mock('@/stores/preferences', () => ({
  usePreferencesStore: Object.assign(
    (selector?: (state: typeof preferencesState) => unknown) =>
      selector ? selector(preferencesState) : preferencesState,
    { getState: () => preferencesState },
  ),
}));
class ResizeObserverMock {
  disconnect() {}
  observe() {}
  unobserve() {}
}
vi.stubGlobal('ResizeObserver', ResizeObserverMock);
vi.mock('@/components/TablePanel', () => ({
  TablePanel: ({
    columns,
    dataSource,
  }: {
    columns: Array<{
      dataIndex?: string;
      key?: string;
      render?: (value: unknown, row: Record<string, unknown>) => React.ReactNode;
      title?: React.ReactNode;
    }>;
    dataSource: Array<Record<string, unknown>>;
  }) => (
    <div>
      {dataSource.map((row) => (
        <div key={String(row.id)} data-testid={`row-${row.id}`}>
          {columns.map((column, index) => (
            <div key={String(column.key || column.dataIndex || index)}>
              {column.render
                ? column.render(column.dataIndex ? row[column.dataIndex] : undefined, row)
                : String(column.dataIndex ? (row[column.dataIndex] ?? '') : '')}
            </div>
          ))}
        </div>
      ))}
    </div>
  ),
}));
vi.mock('@/components/Page', () => ({
  Page: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

import { MailConfigPage } from './mail-config';

describe('MailConfigPage', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('lists SMTP accounts and tests the saved account with its sender address', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 1,
        name: '主 SMTP',
        smtpHost: 'smtp.example.com',
        smtpPort: 587,
        encryption: 'starttls',
        username: 'noreply@example.com',
        password: 'smtp-secret',
        senderName: '平台',
        senderEmail: 'sender@example.com',
        isDefault: true,
        enabled: true,
      },
    ]);
    apiMocks.testMailConfigApi.mockResolvedValue({ success: true });

    render(
      <StrictMode>
        <MailConfigPage />
      </StrictMode>,
    );

    const row = await screen.findByTestId('row-1');
    expect(row).toHaveTextContent('主 SMTP');
    expect(row).toHaveTextContent('smtp.example.com:587');
    expect(within(row).getByText('STARTTLS')).toBeInTheDocument();
    expect(within(row).getByRole('img', { name: '默认' })).toBeInTheDocument();
    expect(within(row).getAllByRole('switch')).toHaveLength(1);
    // A default account keeps its status switch and delete icon disabled.
    expect(within(row).getByRole('switch')).toBeDisabled();
    expect(within(row).getByRole('button', { name: '删除' })).toBeDisabled();

    fireEvent.click(screen.getByRole('button', { name: '测试邮件' }));
    await waitFor(() =>
      expect(apiMocks.testMailConfigApi).toHaveBeenCalledWith(1),
    );

    // Zero defaults is reachable: the default row offers an explicit demote.
    fireEvent.click(within(row).getByRole('button', { name: '取消默认' }));
    await waitFor(() =>
      expect(apiMocks.unsetDefaultMailConfigApi).toHaveBeenCalledWith(1),
    );
  });

  it('disables send actions for a disabled account', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 2,
        name: '停用 SMTP',
        smtpHost: 'smtp.example.com',
        smtpPort: 465,
        encryption: 'tls',
        username: 'noreply@example.com',
        password: '',
        senderName: '',
        senderEmail: '',
        isDefault: false,
        enabled: false,
      },
    ]);

    render(
      <StrictMode>
        <MailConfigPage />
      </StrictMode>,
    );

    await screen.findByTestId('row-2');
    expect(screen.getByRole('button', { name: '测试邮件' })).toBeDisabled();
    expect(screen.getByRole('button', { name: '设为默认' })).toBeDisabled();
    expect(screen.queryByRole('button', { name: '取消默认' })).toBeNull();
  });

  it('shows the upper fields when editing a saved account', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 1,
        name: '主 SMTP',
        smtpHost: 'smtp.example.com',
        smtpPort: 465,
        encryption: 'tls',
        username: 'noreply@example.com',
        password: 'smtp-secret',
        senderName: '平台',
        senderEmail: 'sender@example.com',
        isDefault: false,
        enabled: true,
      },
    ]);

    render(
      <StrictMode>
        <MailConfigPage />
      </StrictMode>,
    );

    const row = await screen.findByTestId('row-1');
    expect(within(row).queryByRole('img', { name: '默认' })).toBeNull();
    fireEvent.click(within(row).getByRole('button', { name: '修改' }));
    const dialog = await screen.findByRole('dialog');
    for (const label of [
      '配置名称',
      'SMTP 服务器',
      'SMTP 账号',
      'SMTP 密码',
      '发件人',
      '发件邮箱',
    ]) {
      expect(within(dialog).getByText(label)).toBeInTheDocument();
    }
    expect(within(dialog).queryByText('测试邮箱')).toBeNull();
    expect(document.getElementById('smtpHost')).toHaveValue('smtp.example.com');
    expect(document.getElementById('senderEmail')).toHaveValue('sender@example.com');
    expect(document.getElementById('password')).toHaveValue('smtp-secret');
  });

  it('creates a mail config through the entity endpoint', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);
    apiMocks.createResourceApi.mockResolvedValue({ id: 2 });

    render(
      <StrictMode>
        <MailConfigPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const dialog = await screen.findByRole('dialog');
    expect(document.getElementById('password')).toHaveAttribute('type', 'password');
    expect(within(dialog).queryByText('测试邮箱')).toBeNull();
    fireEvent.change(document.getElementById('name') as HTMLInputElement, {
      target: { value: '备份 SMTP' },
    });
    fireEvent.change(document.getElementById('smtpHost') as HTMLInputElement, {
      target: { value: 'smtp.backup.example.com' },
    });
    fireEvent.change(document.getElementById('smtpPort') as HTMLInputElement, {
      target: { value: '465' },
    });
    fireEvent.change(document.getElementById('username') as HTMLInputElement, {
      target: { value: 'noreply@example.com' },
    });
    fireEvent.change(document.getElementById('password') as HTMLInputElement, {
      target: { value: 'smtp-secret' },
    });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() =>
      expect(apiMocks.createResourceApi).toHaveBeenCalledWith(
        '/system/mail-configs',
        expect.objectContaining({
          name: '备份 SMTP',
          smtpHost: 'smtp.backup.example.com',
          smtpPort: 465,
          encryption: 'tls',
          username: 'noreply@example.com',
          password: 'smtp-secret',
          enabled: true,
        }),
      ),
    );
  });

  it('allows an empty SMTP password and submits an empty string', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);
    apiMocks.createResourceApi.mockResolvedValue({ id: 4 });

    render(
      <StrictMode>
        <MailConfigPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await screen.findByRole('dialog');
    fireEvent.change(document.getElementById('name') as HTMLInputElement, {
      target: { value: '无密码 SMTP' },
    });
    fireEvent.change(document.getElementById('smtpHost') as HTMLInputElement, {
      target: { value: 'smtp.example.com' },
    });
    fireEvent.change(document.getElementById('smtpPort') as HTMLInputElement, {
      target: { value: '465' },
    });
    fireEvent.change(document.getElementById('username') as HTMLInputElement, {
      target: { value: 'noreply@example.com' },
    });
    expect(document.getElementById('password')).toHaveValue('');

    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() =>
      expect(apiMocks.createResourceApi).toHaveBeenCalledWith(
        '/system/mail-configs',
        expect.objectContaining({ password: '' }),
      ),
    );
  });

  it('validates optional email fields only when they have content', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);

    render(
      <StrictMode>
        <MailConfigPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    await screen.findByRole('dialog');
    fireEvent.change(document.getElementById('name') as HTMLInputElement, {
      target: { value: '备份 SMTP' },
    });
    fireEvent.change(document.getElementById('smtpHost') as HTMLInputElement, {
      target: { value: 'smtp.backup.example.com' },
    });
    fireEvent.change(document.getElementById('smtpPort') as HTMLInputElement, {
      target: { value: '465' },
    });
    fireEvent.change(document.getElementById('username') as HTMLInputElement, {
      target: { value: 'noreply@example.com' },
    });
    fireEvent.change(document.getElementById('password') as HTMLInputElement, {
      target: { value: 'smtp-secret' },
    });
    fireEvent.change(document.getElementById('senderEmail') as HTMLInputElement, {
      target: { value: 'not-an-email' },
    });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));

    await waitFor(() =>
      expect(screen.getAllByText('请输入正确的邮箱地址')).toHaveLength(1),
    );
    expect(apiMocks.createResourceApi).not.toHaveBeenCalled();
  });

  it('tests the saved account without asking for a separate recipient', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      { id: 3, name: '未配置', smtpHost: 'smtp.example.com', senderEmail: 'sender@example.com', enabled: true },
    ]);
    apiMocks.testMailConfigApi.mockResolvedValue({ success: true });

    render(
      <StrictMode>
        <MailConfigPage />
      </StrictMode>,
    );

    const row = await screen.findByTestId('row-3');
    expect(within(row).getByRole('switch')).not.toBeDisabled();
    expect(within(row).getByRole('button', { name: '删除' })).not.toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: '测试邮件' }));
    await waitFor(() =>
      expect(apiMocks.testMailConfigApi).toHaveBeenCalledWith(3),
    );
  });
});
