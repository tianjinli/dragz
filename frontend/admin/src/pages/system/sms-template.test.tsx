import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { SmsTemplate, SmsTemplateContent } from '@/api/system';
import i18n from '@/i18n';

const apiMocks = vi.hoisted(() => ({
  getMailStatusApi: vi.fn(),
  getSmsTemplateContentApi: vi.fn(),
  listSmsTemplatesApi: vi.fn(),
  previewSmsTemplateApi: vi.fn(),
  resetSmsTemplateApi: vi.fn(),
  saveSmsTemplateContentApi: vi.fn(),
  setSmsTemplateEnabledApi: vi.fn(),
  testSmsTemplateApi: vi.fn(),
}));

vi.mock('@/api/system', () => apiMocks);
vi.mock('@/stores/access', () => ({ hasAccessByCodes: () => true }));
vi.mock('react-router-dom', () => ({
  useNavigate: () => vi.fn(),
  useLocation: () => ({ pathname: '/platform/config', search: '', state: null, key: 'default' }),
}));
vi.mock('@/components/Page', () => ({
  Page: ({ children }: { children: ReactNode }) => <main>{children}</main>,
}));
vi.mock('@/components/ListPagePanel', () => ({
  ListPagePanel: ({ children, title }: { children: ReactNode; title?: ReactNode }) => (
    <section>
      <h1>{title}</h1>
      {children}
    </section>
  ),
}));
vi.mock('@/components/FormDrawer', () => ({
  FormDrawer: ({
    children,
    okText,
    onOk,
    open,
  }: {
    children: ReactNode;
    okText?: string;
    onOk?: () => void | Promise<void>;
    open: boolean;
  }) =>
    open ? (
      <div role="dialog">
        <button type="button" onClick={() => void onOk?.()}>
          {okText ?? '保存'}
        </button>
        {children}
      </div>
    ) : null,
}));
vi.mock('@/components/TablePanel', () => ({
  TablePanel: ({
    columns,
    dataSource,
  }: {
    columns: Array<{
      dataIndex?: string;
      key?: string;
      render?: (value: unknown, row: SmsTemplate) => ReactNode;
      title?: ReactNode;
    }>;
    dataSource: SmsTemplate[];
  }) => (
    <table>
      <tbody>
        {dataSource.map((row) => (
          <tr key={row.code} data-testid={`row-${row.code}`}>
            {columns.map((column, index) => {
              const value = column.dataIndex
                ? (row[column.dataIndex as keyof SmsTemplate] as unknown)
                : undefined;
              return (
                <td key={String(column.key ?? column.dataIndex ?? index)}>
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

import { SmsTemplatePage } from './sms-template';

const templates: SmsTemplate[] = [
  {
    code: 'user_register_code',
    name: '注册验证码',
    category: 'security',
    disableLocked: true,
    enabled: true,
    providerTemplateId: 'SMS_001',
    langs: ['zh'],
    overridden: true,
    updatedAt: '2026-12-20T02:00:00Z',
    variables: [
      {
        name: 'code',
        label: { zh: '验证码', en: 'Verification code' },
        description: { zh: '一次性数字验证码', en: 'One-time code' },
      },
      {
        name: 'expire_minutes',
        label: { zh: '有效期', en: 'Validity' },
        description: { zh: '有效分钟数', en: 'Minutes the code stays valid' },
      },
    ],
  },
  {
    code: 'password_reset_code',
    name: '重置密码验证码',
    category: 'security',
    disableLocked: true,
    enabled: true,
    providerTemplateId: '',
    langs: [],
    overridden: false,
    updatedAt: null,
    variables: [],
  },
];

function contentFor(code: string, lang: string, overrides: Partial<SmsTemplateContent> = {}): SmsTemplateContent {
  return {
    code,
    lang,
    content: `${lang} body`,
    overridden: false,
    defaultContent: `${lang} body`,
    variables: [],
    ...overrides,
  };
}

describe('SmsTemplatePage', () => {
  beforeEach(() => {
    void i18n.changeLanguage('zh-CN');
    apiMocks.listSmsTemplatesApi.mockResolvedValue(templates);
    apiMocks.getSmsTemplateContentApi.mockImplementation((code: string, lang: string) =>
      Promise.resolve(
        contentFor(code, lang, {
          overridden: code === 'user_register_code' && lang === 'zh',
        }),
      ),
    );
    apiMocks.saveSmsTemplateContentApi.mockResolvedValue(undefined);
    apiMocks.setSmsTemplateEnabledApi.mockResolvedValue(undefined);
    apiMocks.resetSmsTemplateApi.mockResolvedValue(undefined);
    apiMocks.previewSmsTemplateApi.mockResolvedValue({
      code: 'user_register_code',
      lang: 'zh',
      content: '【Dragz 管理后台】注册验证码 123456，10 分钟内有效。',
    });
    apiMocks.testSmsTemplateApi.mockResolvedValue(undefined);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('lists scenes with provider template id, languages and locked switches', async () => {
    render(<SmsTemplatePage />);
    const row = await screen.findByTestId('row-user_register_code');
    expect(row).toHaveTextContent('注册验证码');
    expect(row).toHaveTextContent('SMS_001');
    expect(row).toHaveTextContent('账号安全');
    expect(row).toHaveTextContent('简体中文');
    expect(within(row).getByRole('switch')).toBeDisabled();
    expect(within(row).getByRole('switch')).toHaveTextContent('启用');

    const resetRow = screen.getByTestId('row-password_reset_code');
    expect(resetRow).toHaveTextContent('默认');
    expect(within(resetRow).getByRole('button', { name: '编辑' })).toBeEnabled();
    expect(within(resetRow).getByRole('switch')).toBeDisabled();
    expect(within(resetRow).getByRole('switch')).toHaveTextContent('启用');
  });

  it('toggles an unlocked scene status with enabled/disabled labels', async () => {
    const unlocked: SmsTemplate = {
      ...templates[1],
      code: 'mobile_change_code',
      name: '更换手机号验证码',
      disableLocked: false,
    };
    apiMocks.listSmsTemplatesApi
      .mockResolvedValueOnce([unlocked])
      .mockResolvedValueOnce([{ ...unlocked, enabled: false }]);

    render(<SmsTemplatePage />);
    const row = await screen.findByTestId('row-mobile_change_code');
    expect(within(row).getByRole('switch')).toBeEnabled();
    fireEvent.click(within(row).getByRole('switch'));

    await waitFor(() =>
      expect(apiMocks.setSmsTemplateEnabledApi).toHaveBeenCalledWith(
        'mobile_change_code',
        false,
      ),
    );
    await waitFor(() =>
      expect(within(row).getByRole('switch')).toHaveTextContent('停用'),
    );
  });

  it('edits the provider template id and language content, saving atomically', async () => {
    render(<SmsTemplatePage />);
    const row = await screen.findByTestId('row-user_register_code');
    fireEvent.click(within(row).getByRole('button', { name: '编辑' }));

    const dialog = await screen.findByRole('dialog');
    await waitFor(() =>
      expect(apiMocks.getSmsTemplateContentApi).toHaveBeenCalledWith('user_register_code', 'zh'),
    );
    expect(apiMocks.getSmsTemplateContentApi).toHaveBeenCalledWith('user_register_code', 'en');

    const providerInput = await within(dialog).findByLabelText('服务商模板 ID');
    expect(providerInput).toHaveValue('SMS_001');

    const contentInput = within(dialog).getByLabelText('短信内容');
    expect(contentInput).toHaveValue('zh body');

    // 服务商模板 ID 与内容一起改动：ID 附着在第一次保存上。
    fireEvent.change(providerInput, { target: { value: 'SMS_002' } });
    fireEvent.change(contentInput, { target: { value: '新的中文内容' } });
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));

    await waitFor(() => expect(apiMocks.saveSmsTemplateContentApi).toHaveBeenCalled());
    expect(apiMocks.saveSmsTemplateContentApi).toHaveBeenCalledWith('user_register_code', {
      lang: 'zh',
      content: '新的中文内容',
      providerTemplateId: 'SMS_002',
    });

    // 第二个语言未改动，不产生第二次保存。
    await waitFor(() => expect(apiMocks.listSmsTemplatesApi).toHaveBeenCalled());
    expect(apiMocks.saveSmsTemplateContentApi).toHaveBeenCalledTimes(1);
  });

  it('saves the provider template id alone when no content changed', async () => {
    render(<SmsTemplatePage />);
    const row = await screen.findByTestId('row-user_register_code');
    fireEvent.click(within(row).getByRole('button', { name: '编辑' }));

    const dialog = await screen.findByRole('dialog');
    const providerInput = await within(dialog).findByLabelText('服务商模板 ID');
    fireEvent.change(providerInput, { target: { value: 'SMS_009' } });
    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));

    await waitFor(() => expect(apiMocks.saveSmsTemplateContentApi).toHaveBeenCalled());
    expect(apiMocks.saveSmsTemplateContentApi).toHaveBeenCalledWith('user_register_code', {
      lang: 'zh',
      content: 'zh body',
      providerTemplateId: 'SMS_009',
    });
  });

  it('previews the rendered text and sends a test SMS after validation', async () => {
    render(<SmsTemplatePage />);
    const row = await screen.findByTestId('row-user_register_code');
    fireEvent.click(within(row).getByRole('button', { name: '预览' }));

    await waitFor(() =>
      expect(apiMocks.previewSmsTemplateApi).toHaveBeenCalledWith('user_register_code', 'zh'),
    );
    expect(await screen.findByText(/注册验证码 123456/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '发送测试' }));
    fireEvent.change(await screen.findByLabelText('测试手机号'), {
      target: { value: '123' },
    });
    fireEvent.click(await screen.findByRole('button', { name: /^发\s*送$/ }));
    await waitFor(() =>
      expect(screen.getByText('手机号格式不正确')).toBeInTheDocument(),
    );
    expect(apiMocks.testSmsTemplateApi).not.toHaveBeenCalled();

    fireEvent.change(await screen.findByLabelText('测试手机号'), {
      target: { value: '13800138000' },
    });
    fireEvent.click(await screen.findByRole('button', { name: /^发\s*送$/ }));
    await waitFor(() =>
      expect(apiMocks.testSmsTemplateApi).toHaveBeenCalledWith(
        'user_register_code',
        '13800138000',
        'zh',
      ),
    );
  });

  it('resets language overrides only after confirmation', async () => {
    render(<SmsTemplatePage />);
    const row = await screen.findByTestId('row-user_register_code');
    fireEvent.click(within(row).getByRole('button', { name: '恢复默认' }));
    const confirmButton = await screen.findByRole('button', { name: /确\s*定/ });
    expect(apiMocks.resetSmsTemplateApi).not.toHaveBeenCalled();
    fireEvent.click(confirmButton);
    await waitFor(() =>
      expect(apiMocks.resetSmsTemplateApi).toHaveBeenCalledWith('user_register_code'),
    );
  });
});
