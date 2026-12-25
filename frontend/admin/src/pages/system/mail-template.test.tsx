import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { MailTemplate, MailTemplateContent } from '@/api/system';
import i18n from '@/i18n';

const apiMocks = vi.hoisted(() => ({
  getMailStatusApi: vi.fn().mockResolvedValue({ configured: true }),
  getMailTemplateContentApi: vi.fn(),
  listMailTemplatesApi: vi.fn(),
  previewMailTemplateApi: vi.fn(),
  resetMailTemplateApi: vi.fn(),
  saveMailTemplateContentApi: vi.fn(),
  setMailTemplateEnabledApi: vi.fn(),
  testMailTemplateApi: vi.fn(),
}));

vi.mock('@/api/system', () => apiMocks);
vi.mock('@/stores/access', () => ({ hasAccessByCodes: () => true }));
vi.mock('react-router-dom', () => ({
  useNavigate: () => vi.fn(),
  useLocation: () => ({ pathname: '/system/config/index', search: '', state: null, key: 'default' }),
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
vi.mock('@/components/RichTextEditor', () => ({
  RichTextEditor: ({
    label,
    onChange,
    value,
  }: {
    label: string;
    onChange?: (value: string) => void;
    value?: string;
  }) => (
    <textarea
      aria-label={label}
      value={value ?? ''}
      onChange={(event) => onChange?.(event.target.value)}
    />
  ),
}));
vi.mock('@/components/TablePanel', () => ({
  TablePanel: ({
    columns,
    dataSource,
  }: {
    columns: Array<{
      dataIndex?: string;
      key?: string;
      render?: (value: unknown, row: MailTemplate) => ReactNode;
      title?: ReactNode;
    }>;
    dataSource: MailTemplate[];
  }) => (
    <table>
      <tbody>
        {dataSource.map((row) => (
          <tr key={row.code} data-testid={`row-${row.code}`}>
            {columns.map((column, index) => {
              const value = column.dataIndex
                ? (row[column.dataIndex as keyof MailTemplate] as unknown)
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

import { MailTemplatePage } from './mail-template';

const templates: MailTemplate[] = [
  {
    code: 'email_change_code',
    name: '邮箱验证码',
    category: 'security',
    disableLocked: true,
    enabled: true,
    langs: ['zh'],
    overridden: true,
    updatedAt: '2026-12-16T02:00:00Z',
    variables: [
      {
        name: 'code',
        label: { zh: '验证码', en: 'Verification code' },
        description: { zh: '一次性数字验证码', en: 'One-time code' },
      },
    ],
  },
  {
    code: 'tenant_member_invite',
    name: '租户用户邀请',
    category: 'member',
    disableLocked: false,
    enabled: true,
    langs: [],
    overridden: false,
    updatedAt: '2026-12-16T02:00:00Z',
    variables: [
      {
        name: 'invite_url',
        label: { zh: '邀请链接', en: 'Invite link' },
        description: { zh: '接受邀请的完整链接', en: 'Full link' },
        trusted: true,
      },
    ],
  },
  {
    code: 'user_register_code',
    name: '注册验证码',
    category: 'security',
    disableLocked: true,
    enabled: true,
    langs: [],
    overridden: false,
    updatedAt: null,
    variables: [],
  },
];

function contentFor(
  code: string,
  lang: string,
  overrides: Partial<MailTemplateContent> = {},
): MailTemplateContent {
  return {
    code,
    lang,
    subject: lang === 'zh' ? '默认主题' : 'Default subject',
    content: `<p>${lang} body</p>`,
    textContent: `${lang} text`,
    overridden: false,
    defaultSubject: lang === 'zh' ? '默认主题' : 'Default subject',
    defaultContent: `<p>${lang} body</p>`,
    defaultTextContent: `${lang} text`,
    variables: [],
    ...overrides,
  };
}

describe('MailTemplatePage', () => {
  beforeEach(() => {
    void i18n.changeLanguage('zh-CN');
    apiMocks.listMailTemplatesApi.mockResolvedValue(templates);
    apiMocks.getMailTemplateContentApi.mockImplementation((code: string, lang: string) =>
      Promise.resolve(
        contentFor(code, lang, {
          overridden: code === 'email_change_code' && lang === 'zh',
        }),
      ),
    );
    apiMocks.saveMailTemplateContentApi.mockResolvedValue(undefined);
    apiMocks.setMailTemplateEnabledApi.mockResolvedValue(undefined);
    apiMocks.resetMailTemplateApi.mockResolvedValue(undefined);
    apiMocks.previewMailTemplateApi.mockResolvedValue({
      code: 'email_change_code',
      lang: 'zh',
      subject: '预览主题',
      htmlBody: '<!DOCTYPE html><html><body><p>preview</p></body></html>',
      textBody: 'preview',
    });
    apiMocks.testMailTemplateApi.mockResolvedValue(undefined);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('lists templates with category, languages and locked switches', async () => {
    render(<MailTemplatePage />);
    const emailRow = await screen.findByTestId('row-email_change_code');
    expect(emailRow).toHaveTextContent('邮箱验证码');
    expect(emailRow).toHaveTextContent('账号安全');
    expect(emailRow).toHaveTextContent('简体中文');
    expect(within(emailRow).getByRole('switch')).toBeDisabled();
    expect(within(emailRow).getByRole('switch')).toHaveTextContent('启用');

    const inviteRow = screen.getByTestId('row-tenant_member_invite');
    expect(inviteRow).toHaveTextContent('租户用户');
    expect(inviteRow).toHaveTextContent('默认');
    expect(within(inviteRow).getByRole('switch')).toBeEnabled();
    expect(within(inviteRow).getByRole('switch')).toHaveTextContent('启用');

    const reservedRow = screen.getByTestId('row-user_register_code');
    expect(reservedRow).not.toHaveTextContent('预留');
    expect(within(reservedRow).getByRole('button', { name: '编辑' })).toBeEnabled();
    expect(within(reservedRow).getByRole('switch')).toBeDisabled();
  });

  it('toggles an unlocked template status with enabled/disabled labels', async () => {
    apiMocks.listMailTemplatesApi
      .mockResolvedValueOnce(templates)
      .mockResolvedValueOnce(
        templates.map((row) =>
          row.code === 'tenant_member_invite' ? { ...row, enabled: false } : row,
        ),
      );

    render(<MailTemplatePage />);
    const row = await screen.findByTestId('row-tenant_member_invite');
    fireEvent.click(within(row).getByRole('switch'));

    await waitFor(() =>
      expect(apiMocks.setMailTemplateEnabledApi).toHaveBeenCalledWith(
        'tenant_member_invite',
        false,
      ),
    );
    await waitFor(() =>
      expect(within(row).getByRole('switch')).toHaveTextContent('停用'),
    );
  });

  it('edits a language tab and saves the changed language', async () => {
    render(<MailTemplatePage />);
    const row = await screen.findByTestId('row-email_change_code');
    fireEvent.click(within(row).getByRole('button', { name: '编辑' }));

    const dialog = await screen.findByRole('dialog');
    await waitFor(() =>
      expect(apiMocks.getMailTemplateContentApi).toHaveBeenCalledWith('email_change_code', 'zh'),
    );
    expect(apiMocks.getMailTemplateContentApi).toHaveBeenCalledWith('email_change_code', 'en');

    const subjectInput = await within(dialog).findByLabelText('邮件主题');
    expect(subjectInput).toHaveValue('默认主题');

    fireEvent.click(within(dialog).getByRole('tab', { name: /English/ }));
    await waitFor(() => expect(subjectInput).toHaveValue('Default subject'));
    fireEvent.change(subjectInput, { target: { value: 'Custom subject' } });

    fireEvent.click(within(dialog).getByRole('button', { name: '保存' }));
    await waitFor(() =>
      expect(apiMocks.saveMailTemplateContentApi).toHaveBeenCalledWith('email_change_code', {
        lang: 'en',
        subject: 'Custom subject',
        content: '<p>en body</p>',
        textContent: 'en text',
      }),
    );
  });

  it('resets overrides only after confirmation', async () => {
    render(<MailTemplatePage />);
    const row = await screen.findByTestId('row-email_change_code');
    const resetButton = within(row).getByRole('button', { name: '恢复默认' });
    fireEvent.click(resetButton);

    const confirmButton = await screen.findByRole('button', { name: /确\s*定/ });
    expect(apiMocks.resetMailTemplateApi).not.toHaveBeenCalled();
    fireEvent.click(confirmButton);
    await waitFor(() =>
      expect(apiMocks.resetMailTemplateApi).toHaveBeenCalledWith('email_change_code'),
    );
  });

  it('resets one language from the editor after confirmation', async () => {
    render(<MailTemplatePage />);
    const row = await screen.findByTestId('row-email_change_code');
    fireEvent.click(within(row).getByRole('button', { name: '编辑' }));

    const dialog = await screen.findByRole('dialog');
    const resetButton = await within(dialog).findByRole('button', {
      name: '恢复该语言默认',
    });
    fireEvent.click(resetButton);

    const confirmButton = await screen.findByRole('button', { name: /确\s*定/ });
    expect(apiMocks.resetMailTemplateApi).not.toHaveBeenCalled();
    fireEvent.click(confirmButton);
    await waitFor(() =>
      expect(apiMocks.resetMailTemplateApi).toHaveBeenCalledWith('email_change_code', 'zh'),
    );
  });

  it('previews the rendered HTML in a sandboxed iframe and sends a test mail', async () => {
    render(<MailTemplatePage />);
    const row = await screen.findByTestId('row-email_change_code');
    fireEvent.click(within(row).getByRole('button', { name: '预览' }));

    await waitFor(() =>
      expect(apiMocks.previewMailTemplateApi).toHaveBeenCalledWith('email_change_code', 'zh'),
    );
    const iframe = await screen.findByTitle('邮件内容预览');
    // allow-same-origin 仅为父页面读取内容高度做自适应；脚本仍被禁用。
    expect(iframe).toHaveAttribute('sandbox', 'allow-same-origin');
    expect(iframe.getAttribute('srcdoc')).toContain('<p>preview</p>');

    // 收件人不再常驻预览正文：点击头部的「发送测试」图标后才弹出输入框。
    expect(screen.queryByLabelText('测试邮箱')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: '发送测试' }));
    fireEvent.change(await screen.findByLabelText('测试邮箱'), {
      target: { value: 'ops@example.com' },
    });
    fireEvent.click(await screen.findByRole('button', { name: /^发\s*送$/ }));
    await waitFor(() =>
      expect(apiMocks.testMailTemplateApi).toHaveBeenCalledWith(
        'email_change_code',
        'ops@example.com',
        'zh',
      ),
    );

    // 预览窗口右上角的关闭图标可关闭预览。
    fireEvent.click(screen.getByRole('button', { name: /关\s*闭/ }));
    await waitFor(() => expect(screen.queryByTitle('邮件内容预览')).toBeNull());
  });
});
