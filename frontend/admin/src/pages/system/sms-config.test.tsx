import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  createResourceApi: vi.fn(),
  deleteResourceApi: vi.fn(),
  listResourceApi: vi.fn(),
  setDefaultSmsConfigApi: vi.fn(),
  unsetDefaultSmsConfigApi: vi.fn(),
  updateResourceApi: vi.fn(),
  updateResourceEnabledApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  createResourceApi: apiMocks.createResourceApi,
  deleteResourceApi: apiMocks.deleteResourceApi,
  getResourceApi: vi.fn(),
  listResourceApi: apiMocks.listResourceApi,
  setDefaultSmsConfigApi: apiMocks.setDefaultSmsConfigApi,
  unsetDefaultSmsConfigApi: apiMocks.unsetDefaultSmsConfigApi,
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

import { SmsConfigPage } from './sms-config';

describe('SmsConfigPage', () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('lists gateways', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 1,
        name: '主短信',
        provider: 'aliyun',
        accessKey: 'ak',
        secretKey: 'sk',
        signName: '平台签名',
        templateId: 'SMS_001',
        region: 'cn-hangzhou',
        endpoint: '',
        isDefault: true,
        enabled: true,
      },
    ]);

    render(
      <StrictMode>
        <SmsConfigPage />
      </StrictMode>,
    );

    const row = await screen.findByTestId('row-1');
    expect(row).toHaveTextContent('主短信');
    expect(within(row).getByText('阿里云')).toBeInTheDocument();
    expect(row).toHaveTextContent('平台签名');
    expect(within(row).getByRole('img', { name: '默认' })).toBeInTheDocument();
    // A default gateway keeps its status switch and delete icon disabled.
    expect(within(row).getByRole('switch')).toBeDisabled();
    expect(within(row).getByRole('button', { name: '删除' })).toBeDisabled();

    // Zero defaults is reachable: the default row offers an explicit demote.
    fireEvent.click(within(row).getByRole('button', { name: '取消默认' }));
    await waitFor(() =>
      expect(apiMocks.unsetDefaultSmsConfigApi).toHaveBeenCalledWith(1),
    );
  });

  it('shows the access key column left of the default column', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 11,
        name: '列顺序',
        provider: 'aliyun',
        accessKey: 'AK_COLUMN_ORDER',
        secretKey: 'sk',
        signName: '签名',
        templateId: '',
        region: '',
        endpoint: '',
        isDefault: true,
        enabled: true,
      },
    ]);

    render(
      <StrictMode>
        <SmsConfigPage />
      </StrictMode>,
    );

    const row = await screen.findByTestId('row-11');
    const cells = Array.from(row.children).map((cell) => ({
      text: cell.textContent ?? '',
      hasDefaultMark: cell.querySelector('[aria-label="默认"]') !== null,
    }));
    const keyIndex = cells.findIndex((cell) => cell.text.includes('AK_COLUMN_ORDER'));
    const defaultIndex = cells.findIndex((cell) => cell.hasDefaultMark);
    expect(keyIndex).toBeGreaterThanOrEqual(0);
    expect(defaultIndex).toBeGreaterThanOrEqual(0);
    expect(keyIndex).toBeLessThan(defaultIndex);
  });

  it('disables the default action for a disabled gateway', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 2,
        name: '停用短信',
        provider: 'tencent',
        accessKey: 'ak',
        secretKey: 'sk',
        signName: '',
        templateId: '',
        region: '',
        endpoint: '',
        isDefault: false,
        enabled: false,
      },
    ]);

    render(
      <StrictMode>
        <SmsConfigPage />
      </StrictMode>,
    );

    await screen.findByTestId('row-2');
    expect(screen.getByRole('button', { name: '设为默认' })).toBeDisabled();
    expect(screen.queryByRole('button', { name: '取消默认' })).toBeNull();
  });

  it('creates an SMS config through the entity endpoint', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);
    apiMocks.createResourceApi.mockResolvedValue({ id: 3 });

    render(
      <StrictMode>
        <SmsConfigPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText('API 访问 ID')).toBeInTheDocument();
    expect(within(dialog).getByText('API 访问密钥')).toBeInTheDocument();
    expect(document.getElementById('secretKey')).toHaveAttribute('type', 'password');
    fireEvent.change(document.getElementById('name') as HTMLInputElement, {
      target: { value: '腾讯云短信' },
    });
    fireEvent.change(document.getElementById('accessKey') as HTMLInputElement, {
      target: { value: 'secret-id' },
    });
    fireEvent.change(document.getElementById('secretKey') as HTMLInputElement, {
      target: { value: 'secret-key' },
    });
    fireEvent.change(document.getElementById('signName') as HTMLInputElement, {
      target: { value: '平台签名' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));

    await waitFor(() =>
      expect(apiMocks.createResourceApi).toHaveBeenCalledWith(
        '/system/sms-configs',
        expect.objectContaining({
          name: '腾讯云短信',
          signName: '平台签名',
          provider: 'aliyun',
          accessKey: 'secret-id',
          secretKey: 'secret-key',
          enabled: true,
        }),
      ),
    );
  });

  it('shows saved values when editing and submits the full record', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 1,
        name: '主短信',
        provider: 'aliyun',
        accessKey: 'ak',
        secretKey: 'sk',
        signName: '平台签名',
        templateId: 'SMS_001',
        region: 'cn-hangzhou',
        endpoint: 'https://sms.example.com',
        isDefault: false,
        enabled: true,
      },
    ]);
    apiMocks.updateResourceApi.mockResolvedValue(undefined);

    render(
      <StrictMode>
        <SmsConfigPage />
      </StrictMode>,
    );

    const row = await screen.findByTestId('row-1');
    fireEvent.click(within(row).getByRole('button', { name: '修改' }));
    const dialog = await screen.findByRole('dialog');
    expect(document.getElementById('name')).toHaveValue('主短信');
    expect(document.getElementById('accessKey')).toHaveValue('ak');
    expect(document.getElementById('secretKey')).toHaveValue('sk');
    expect(document.getElementById('secretKey')).toHaveAttribute('type', 'password');
    expect(document.getElementById('signName')).toHaveValue('平台签名');
    // templateId 不再出现在网关表单：它已迁移到短信模板场景页。
    expect(document.getElementById('templateId')).toBeNull();
    expect(document.getElementById('region')).toHaveValue('cn-hangzhou');
    // endpoint 仅自定义网关可见：阿里云编辑抽屉不再渲染该输入框，
    // 存量覆盖值由后端保留。
    expect(document.getElementById('endpoint')).toBeNull();
    expect(within(dialog).getByText('阿里云')).toBeInTheDocument();

    fireEvent.change(document.getElementById('signName') as HTMLInputElement, {
      target: { value: '新签名' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));

    await waitFor(() =>
      expect(apiMocks.updateResourceApi).toHaveBeenCalledWith(
        '/system/sms-configs',
        1,
        expect.objectContaining({
          name: '主短信',
          provider: 'aliyun',
          accessKey: 'ak',
          secretKey: 'sk',
          signName: '新签名',
          region: 'cn-hangzhou',
          isDefault: false,
          enabled: true,
        }),
      ),
    );
  });

  it('promotes a non-default gateway to default', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 2,
        name: '备用短信',
        provider: 'tencent',
        accessKey: 'ak',
        secretKey: 'sk',
        signName: '',
        templateId: '',
        region: '',
        endpoint: '',
        isDefault: false,
        enabled: true,
      },
    ]);
    apiMocks.setDefaultSmsConfigApi.mockResolvedValue(undefined);

    render(
      <StrictMode>
        <SmsConfigPage />
      </StrictMode>,
    );

    const row = await screen.findByTestId('row-2');
    fireEvent.click(within(row).getByRole('button', { name: '设为默认' }));
    await waitFor(() =>
      expect(apiMocks.setDefaultSmsConfigApi).toHaveBeenCalledWith(2),
    );
  });

  it('deletes a non-default gateway after confirmation', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 3,
        name: '待删除短信',
        provider: 'custom',
        accessKey: 'ak',
        secretKey: 'sk',
        signName: '',
        templateId: '',
        region: '',
        endpoint: 'https://sms.example.com',
        isDefault: false,
        enabled: true,
      },
    ]);
    apiMocks.deleteResourceApi.mockResolvedValue(undefined);

    render(
      <StrictMode>
        <SmsConfigPage />
      </StrictMode>,
    );

    const row = await screen.findByTestId('row-3');
    fireEvent.click(within(row).getByRole('button', { name: '删除' }));
    fireEvent.click(await screen.findByRole('button', { name: /确\s*定/ }));
    await waitFor(() =>
      expect(apiMocks.deleteResourceApi).toHaveBeenCalledWith(
        '/system/sms-configs',
        3,
      ),
    );
  });

  it('toggles the enabled status on a non-default gateway', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 4,
        name: '可切换短信',
        provider: 'aliyun',
        accessKey: 'ak',
        secretKey: 'sk',
        signName: '',
        templateId: '',
        region: '',
        endpoint: '',
        isDefault: false,
        enabled: true,
      },
    ]);
    apiMocks.updateResourceEnabledApi.mockResolvedValue(undefined);

    render(
      <StrictMode>
        <SmsConfigPage />
      </StrictMode>,
    );

    const row = await screen.findByTestId('row-4');
    const toggle = within(row).getByRole('switch');
    expect(toggle).not.toBeDisabled();
    fireEvent.click(toggle);
    await waitFor(() =>
      expect(apiMocks.updateResourceEnabledApi).toHaveBeenCalledWith(
        '/system/sms-configs',
        4,
        false,
      ),
    );
  });

  it('requires name and credentials before creating', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);

    render(
      <StrictMode>
        <SmsConfigPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));

    expect(await screen.findByText('请输入配置名称')).toBeInTheDocument();
    expect(
      screen.getByText('请输入API 访问 ID'),
    ).toBeInTheDocument();
    expect(
      screen.getByText('请输入API 访问密钥'),
    ).toBeInTheDocument();
    expect(screen.getByText('请输入短信签名')).toBeInTheDocument();
    expect(apiMocks.createResourceApi).not.toHaveBeenCalled();
  });

  it('submits tencent provider with required appId and optional region', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);
    apiMocks.createResourceApi.mockResolvedValue({ id: 5 });

    render(
      <StrictMode>
        <SmsConfigPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const dialog = await screen.findByRole('dialog');
    const tencentOption = await within(dialog).findByText('腾讯云');
    fireEvent.click(tencentOption.closest('label') ?? tencentOption);
    fireEvent.change(document.getElementById('name') as HTMLInputElement, {
      target: { value: '腾讯短信' },
    });
    fireEvent.change(document.getElementById('accessKey') as HTMLInputElement, {
      target: { value: 'secret-id' },
    });
    fireEvent.change(document.getElementById('secretKey') as HTMLInputElement, {
      target: { value: 'secret-key' },
    });
    fireEvent.change(document.getElementById('signName') as HTMLInputElement, {
      target: { value: '腾讯签名' },
    });
    // appId 仅腾讯云显示且必填；endpoint 仅自定义网关显示。
    expect(document.getElementById('appId')).not.toBeNull();
    fireEvent.change(document.getElementById('appId') as HTMLInputElement, {
      target: { value: '1400000000' },
    });
    expect(document.getElementById('endpoint')).toBeNull();
    fireEvent.change(document.getElementById('region') as HTMLInputElement, {
      target: { value: 'ap-guangzhou' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));

    await waitFor(() =>
      expect(apiMocks.createResourceApi).toHaveBeenCalledWith(
        '/system/sms-configs',
        expect.objectContaining({
          name: '腾讯短信',
          provider: 'tencent',
          accessKey: 'secret-id',
          secretKey: 'secret-key',
          signName: '腾讯签名',
          appId: '1400000000',
          region: 'ap-guangzhou',
          enabled: true,
        }),
      ),
    );
  });

  it('shows a required endpoint and hides region for custom gateways', async () => {
    apiMocks.listResourceApi.mockResolvedValue([]);
    apiMocks.createResourceApi.mockResolvedValue({ id: 7 });

    render(
      <StrictMode>
        <SmsConfigPage />
      </StrictMode>,
    );

    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const dialog = await screen.findByRole('dialog');
    // 静态 options 异步注册后才渲染为 Segmented，用 findByText 等待就绪。
    const customOption = await within(dialog).findByText('自定义');
    fireEvent.click(customOption.closest('label') ?? customOption);
    fireEvent.change(document.getElementById('name') as HTMLInputElement, {
      target: { value: '自建网关' },
    });
    fireEvent.change(document.getElementById('accessKey') as HTMLInputElement, {
      target: { value: 'ak' },
    });
    fireEvent.change(document.getElementById('secretKey') as HTMLInputElement, {
      target: { value: 'sk' },
    });
    // region 对自定义网关隐藏；endpoint 必填，缺省时阻断提交。
    expect(document.getElementById('region')).toBeNull();
    expect(document.getElementById('appId')).toBeNull();
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    expect(await screen.findByText('请输入接入点')).toBeInTheDocument();
    expect(apiMocks.createResourceApi).not.toHaveBeenCalled();

    fireEvent.change(document.getElementById('signName') as HTMLInputElement, {
      target: { value: '自建签名' },
    });
    fireEvent.change(document.getElementById('endpoint') as HTMLInputElement, {
      target: { value: 'https://relay.example.com/sms?token=x' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() =>
      expect(apiMocks.createResourceApi).toHaveBeenCalledWith(
        '/system/sms-configs',
        expect.objectContaining({
          name: '自建网关',
          provider: 'custom',
          signName: '自建签名',
          endpoint: 'https://relay.example.com/sms?token=x',
          enabled: true,
        }),
      ),
    );
  });

  it('renders tencent and custom provider tags', async () => {
    apiMocks.listResourceApi.mockResolvedValue([
      {
        id: 5,
        name: '腾讯短信',
        provider: 'tencent',
        accessKey: 'ak',
        secretKey: 'sk',
        signName: '',
        templateId: '',
        region: '',
        endpoint: '',
        isDefault: false,
        enabled: true,
      },
      {
        id: 6,
        name: '自定义短信',
        provider: 'custom',
        accessKey: 'ak',
        secretKey: 'sk',
        signName: '',
        templateId: '',
        region: '',
        endpoint: 'https://sms.example.com',
        isDefault: false,
        enabled: true,
      },
    ]);

    render(
      <StrictMode>
        <SmsConfigPage />
      </StrictMode>,
    );

    const tencentRow = await screen.findByTestId('row-5');
    const customRow = await screen.findByTestId('row-6');
    expect(within(tencentRow).getByText('腾讯云')).toBeInTheDocument();
    expect(within(customRow).getByText('自定义')).toBeInTheDocument();
  });
});
