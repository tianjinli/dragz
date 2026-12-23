import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { TenantConfigRecord } from '@/api/system';
import i18n from '@/i18n';

const apiMocks = vi.hoisted(() => ({
  listTenantConfigsApi: vi.fn(),
  updateTenantConfigApi: vi.fn(),
  resetTenantConfigApi: vi.fn(),
}));

const accessMocks = vi.hoisted(() => ({
  hasAccessByCodes: vi.fn(() => true),
  refresh: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  listTenantConfigsApi: apiMocks.listTenantConfigsApi,
  updateTenantConfigApi: apiMocks.updateTenantConfigApi,
  resetTenantConfigApi: apiMocks.resetTenantConfigApi,
}));

vi.mock('@/stores/access', () => ({
  hasAccessByCodes: accessMocks.hasAccessByCodes,
}));

vi.mock('@/stores/system-config', () => ({
  useSystemConfigStore: { getState: () => ({ refresh: accessMocks.refresh }) },
}));

vi.mock('@/components/Page', () => ({
  Page: ({ children, title }: { children: ReactNode; title?: ReactNode }) => (
    <main>
      {title ? <h1>{title}</h1> : null}
      {children}
    </main>
  ),
}));

vi.mock('@/components/ListPagePanel', () => ({
  ListPagePanel: ({
    children,
    toolbar,
  }: {
    children: ReactNode;
    toolbar?: { afterTools?: ReactNode };
  }) => (
    <section>
      {toolbar?.afterTools}
      {children}
    </section>
  ),
}));

import { TenantConfigPage } from './tenant-config';

function record(overrides: Partial<TenantConfigRecord>): TenantConfigRecord {
  return {
    id: 1,
    group: 'basic',
    key: 'system.companyName',
    name: '公司名称',
    valueType: 'string',
    platformValue: '',
    defaultValue: '',
    isSecret: false,
    isReadonly: false,
    effectMode: 'immediate',
    remark: '',
    overrideValue: '',
    overridden: false,
    effectiveValue: 'Acme',
    updatedAt: '2026-12-06T00:00:00Z',
    ...overrides,
  };
}

describe('TenantConfigPage', () => {
  beforeEach(() => {
    void i18n.changeLanguage('zh-CN');
    accessMocks.hasAccessByCodes.mockReturnValue(true);
    apiMocks.listTenantConfigsApi.mockResolvedValue([
      record({ id: 1 }),
      record({
        id: 2,
        group: 'notice',
        key: 'notice.revokeWindowMinutes',
        name: '公告撤销时限',
        valueType: 'number',
        platformValue: '5',
        defaultValue: '5',
        effectiveValue: '30',
        overrideValue: '30',
        overridden: true,
        remark: '从发布时间起算；0 表示不限时',
      }),
      record({
        id: 3,
        key: 'system.dateTimeFormat',
        name: '日期时间格式',
        effectiveValue: 'YYYY-MM-DD HH:mm:ss',
      }),
    ]);
    apiMocks.updateTenantConfigApi.mockResolvedValue(undefined);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('renders 版权设置 / 公告设置 / 其他设置 sections in that order', async () => {
    const { container } = render(<TenantConfigPage />);

    expect(await screen.findByText('租户设置')).toBeInTheDocument();
    const sectionTitles = [...container.querySelectorAll('.config-form-section-title')].map(
      (node) => node.textContent,
    );
    expect(sectionTitles).toEqual(['版权设置', '公告设置', '其他设置']);
    expect(screen.getByLabelText('日期时间格式')).toBeInTheDocument();
    expect(screen.getByLabelText('公司名称')).toHaveValue('Acme');
    expect(screen.getByLabelText('公告撤销时限')).toHaveValue('30');
    expect(screen.getByLabelText('公告撤销时限').closest('.ant-input-number')).toHaveTextContent(
      '分钟',
    );
    expect(screen.queryByText('公告撤销时限（分钟）')).not.toBeInTheDocument();
    expect(screen.queryByText('发布后允许撤销的时长（分钟）')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '字段说明' })).not.toBeInTheDocument();

    const revokeField = screen.getByLabelText('公告撤销时限').closest('.config-form-field');
    expect(revokeField?.querySelector('.config-form-extra')).toHaveTextContent(
      '从发布时间起算；0 表示不限时',
    );
    const dateTimeField = screen.getByLabelText('日期时间格式').closest('.config-form-field');
    expect(dateTimeField?.querySelector('.config-form-extra')).toHaveTextContent(
      '留空则使用 YYYY-MM-DD HH:mm:ss',
    );
  });

  it('saves dirty overrides and refreshes the public config store', async () => {
    render(<TenantConfigPage />);
    const company = await screen.findByLabelText('公司名称');
    fireEvent.change(company, { target: { value: 'New Co' } });
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));

    await waitFor(() =>
      expect(apiMocks.updateTenantConfigApi).toHaveBeenCalledWith('system.companyName', 'New Co'),
    );
    await waitFor(() => expect(accessMocks.refresh).toHaveBeenCalled());
  });

  it('hides the save action without the update permission', async () => {
    accessMocks.hasAccessByCodes.mockReturnValue(false);
    render(<TenantConfigPage />);

    await screen.findByLabelText('公司名称');
    expect(screen.queryByRole('button', { name: /保\s*存/ })).not.toBeInTheDocument();
    expect(screen.getByLabelText('公司名称')).toBeDisabled();
  });

  it('orders fields with copyright last in 版权设置 and applies a date-time preset', async () => {
    apiMocks.listTenantConfigsApi.mockResolvedValue([
      record({
        id: 1,
        key: 'system.icpLink',
        name: 'ICP 网站链接',
        effectiveValue: '',
      }),
      record({
        id: 2,
        key: 'system.companySiteLink',
        name: '公司主页',
        effectiveValue: '',
      }),
      record({
        id: 3,
        key: 'system.companyName',
        name: '公司名称',
        effectiveValue: '',
      }),
      record({
        id: 4,
        key: 'system.copyright',
        name: '版权信息',
        effectiveValue: '',
      }),
      record({
        id: 5,
        key: 'system.icp',
        name: 'ICP 备案号',
        effectiveValue: '',
      }),
      record({
        id: 6,
        key: 'system.dateTimeFormat',
        name: '日期时间格式',
        effectiveValue: 'YYYY-MM-DD HH:mm:ss',
      }),
    ]);

    const { container } = render(<TenantConfigPage />);
    await screen.findByLabelText('日期时间格式');

    const fields = [...container.querySelectorAll('.config-form-field')];
    expect(fields.map((node) => node.querySelector('label')?.textContent)).toEqual([
      '公司名称',
      '公司主页',
      'ICP 备案号',
      'ICP 网站链接',
      '版权信息',
      '日期时间格式',
    ]);
    const copyrightSection = [...container.querySelectorAll('.config-form-section')].find(
      (section) => section.querySelector('.config-form-section-title')?.textContent === '版权设置',
    ) as HTMLElement;
    const copyrightFields = [...copyrightSection.querySelectorAll('.config-form-field')].map(
      (node) => node.querySelector('label')?.textContent,
    );
    expect(copyrightFields.at(-1)).toBe('版权信息');

    expect(
      screen.getByLabelText('ICP 网站链接').closest('.config-form-field')?.querySelector('.config-form-extra'),
    ).toHaveTextContent('留空时默认使用 https://beian.miit.gov.cn');
    expect(
      screen.getByLabelText('版权信息').closest('.config-form-field')?.querySelector('.config-form-extra'),
    ).toHaveTextContent('留空时默认使用 Copyright © 2026');

    const input = screen.getByLabelText('日期时间格式');
    fireEvent.click(screen.getByRole('button', { name: '常用格式' }));
    fireEvent.click(await screen.findByText('YYYY/MM/DD HH:mm'));
    await waitFor(() => expect(input).toHaveValue('YYYY/MM/DD HH:mm'));
  });

  it('hides ICP fields when the UI language is English', async () => {
    await i18n.changeLanguage('en-US');
    apiMocks.listTenantConfigsApi.mockResolvedValue([
      record({
        id: 1,
        key: 'system.dateTimeFormat',
        name: 'Date-time format',
        effectiveValue: 'YYYY-MM-DD HH:mm:ss',
      }),
      record({
        id: 2,
        key: 'system.copyright',
        name: 'Copyright',
        effectiveValue: '',
      }),
      record({
        id: 3,
        key: 'system.companyName',
        name: 'Company Name',
        effectiveValue: '',
      }),
      record({
        id: 4,
        key: 'system.companySiteLink',
        name: 'Company Homepage',
        effectiveValue: '',
      }),
      record({
        id: 5,
        key: 'system.icp',
        name: 'ICP Filing Number',
        effectiveValue: '',
      }),
      record({
        id: 6,
        key: 'system.icpLink',
        name: 'ICP Website Link',
        effectiveValue: '',
      }),
    ]);

    const { container } = render(<TenantConfigPage />);
    await screen.findByLabelText('Date-time format');

    const fields = [...container.querySelectorAll('.config-form-field')];
    expect(fields.map((node) => node.querySelector('label')?.textContent)).toEqual([
      'Company Name',
      'Company Homepage',
      'Copyright',
      'Date-time format',
    ]);
    expect(screen.queryByLabelText('ICP Filing Number')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('ICP Website Link')).not.toBeInTheDocument();
    await i18n.changeLanguage('zh-CN');
  });

  it('renders plugin-contributed tenant settings and validates declarative bounds', async () => {
    apiMocks.listTenantConfigsApi.mockResolvedValue([
      record({ id: 1 }),
      record({
        id: 9,
        group: 'demo',
        key: 'demo.maxInvoices',
        name: '发票上限',
        valueType: 'number',
        platformValue: '10',
        defaultValue: '10',
        effectiveValue: '10',
        ownerPlugin: 'demo',
        required: true,
        min: 1,
        max: 60,
        groupLabel: '演示插件',
        remark: '每月上限',
      }),
    ]);
    render(<TenantConfigPage />);

    const field = await screen.findByLabelText('发票上限');
    expect(field.closest('.config-form-field')?.querySelector('.config-form-label')).toHaveTextContent(
      '*发票上限',
    );
    expect(field.closest('.config-form-field')?.querySelector('.config-form-extra')).toHaveTextContent(
      '每月上限',
    );
    expect(screen.getByText('演示插件')).toBeInTheDocument();

    expect(field).toHaveAttribute('aria-valuemin', '1');
    expect(field).toHaveAttribute('aria-valuemax', '60');

    fireEvent.change(field, { target: { value: '25' } });
    fireEvent.click(screen.getByRole('button', { name: /保\s*存/ }));
    await waitFor(() =>
      expect(apiMocks.updateTenantConfigApi).toHaveBeenCalledWith('demo.maxInvoices', '25'),
    );
  });
});
