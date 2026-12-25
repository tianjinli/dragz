import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';
import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const apiMocks = vi.hoisted(() => ({
  createResourceApi: vi.fn(),
  deleteResourceApi: vi.fn(),
  getRequestApi: vi.fn(),
  listResourceApi: vi.fn(),
  postRequestApi: vi.fn(),
  updateResourceApi: vi.fn(),
  updateResourceEnabledApi: vi.fn(),
  updateResourceVisibleApi: vi.fn(),
}));

vi.mock('@/api/request', () => ({
  apiGet: apiMocks.getRequestApi,
  apiPost: apiMocks.postRequestApi,
}));

vi.mock('@/api/system', () => ({
  createResourceApi: apiMocks.createResourceApi,
  deleteResourceApi: apiMocks.deleteResourceApi,
  getResourceApi: vi.fn(),
  listResourceApi: apiMocks.listResourceApi,
  storageFileContentUrl: (id: number) => `/api/system/files/${id}/content`,
  updateResourceApi: apiMocks.updateResourceApi,
  updateResourceEnabledApi: apiMocks.updateResourceEnabledApi,
  updateResourceVisibleApi: apiMocks.updateResourceVisibleApi,
}));

vi.mock('@/stores/access', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/stores/access')>()),
  hasAccessByCodes: () => true,
}));

const preferencesState = {
  preferences: {
    app: { timezone: 'Asia/Shanghai' },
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

vi.mock('antd', async (importOriginal) => {
  const actual = await importOriginal<typeof import('antd')>();
  return {
    ...actual,
    message: {
      ...actual.message,
      error: vi.fn(),
      success: vi.fn(),
      info: vi.fn(),
      warning: vi.fn(),
    },
  };
});

class ResizeObserverMock {
  disconnect() {}
  observe() {}
  unobserve() {}
}
vi.stubGlobal('ResizeObserver', ResizeObserverMock);

import { useSystemConfigStore } from '@/stores/system-config';
import { MemberListPage } from './list';

const row = {
  id: 5,
  tenantId: 2,
  nickname: '小明',
  mobile: '13800002222',
  email: '',
  avatarFileId: 7,
  levelId: 1,
  levelName: '金卡',
  points: 120,
  growth: 80,
  source: 'register',
  socialProviders: ['wechat'],
  enabled: true,
  joinedAt: '2026-12-01T10:00:00+08:00',
  remark: '',
};

describe('MemberListPage', () => {
  beforeEach(() => {
    useSystemConfigStore.setState({ loaded: true, values: {} });
    apiMocks.listResourceApi.mockResolvedValue({ items: [row], total: 1 });
    apiMocks.getRequestApi.mockResolvedValue({ items: [] });
    apiMocks.postRequestApi.mockResolvedValue({});
    apiMocks.createResourceApi.mockResolvedValue({ id: 9 });
    apiMocks.updateResourceApi.mockResolvedValue(undefined);
    apiMocks.updateResourceEnabledApi.mockResolvedValue(undefined);
    apiMocks.updateResourceVisibleApi.mockResolvedValue(undefined);
    apiMocks.deleteResourceApi.mockResolvedValue(undefined);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('shows avatar first, 12-digit member id, derived channel and configured joined-at format', async () => {
    useSystemConfigStore.setState({
      loaded: true,
      values: { 'system.dateTimeFormat': 'YYYY/MM/DD HH:mm' },
    });
    render(
      <StrictMode>
        <MemberListPage />
      </StrictMode>,
    );

    await waitFor(() =>
      expect(apiMocks.listResourceApi).toHaveBeenCalledWith(
        '/member/members',
        expect.objectContaining({ page: 1, pageSize: 20 }),
      ),
    );
    const headers = screen.getAllByRole('columnheader').map((node) => node.textContent);
    expect(headers[0]).toBe('头像');
    expect(headers[1]).toBe('会员编号');
    expect(screen.getByRole('button', { name: '预览' })).toBeInTheDocument();
    expect(screen.getByText('000000000005')).toBeInTheDocument();
    expect(screen.getByText('微信')).toBeInTheDocument();
    expect(screen.getByText('2026/12/01 10:00')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '新增' })).toBeNull();
  });

  it('derives the channel from mobile or email when no social binding exists', async () => {
    apiMocks.listResourceApi.mockResolvedValue({
      items: [
        { ...row, id: 6, socialProviders: ['alipay'] },
        { ...row, id: 7, socialProviders: [], email: '' },
        { ...row, id: 8, socialProviders: [], mobile: '', email: 'a@example.com' },
        { ...row, id: 9, socialProviders: ['douyin'] },
      ],
      total: 4,
    });
    render(
      <StrictMode>
        <MemberListPage />
      </StrictMode>,
    );

    expect(await screen.findByText('支付宝')).toBeInTheDocument();
    // 「手机号」also appears as the mobile column header and ellipsis measurement nodes.
    expect(screen.getAllByText('手机号').length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText('邮箱')).toBeInTheDocument();
    expect(screen.getByText('抖音')).toBeInTheDocument();
  });

  it('edits only member level and remark', async () => {
    apiMocks.getRequestApi.mockResolvedValue({
      items: [{ id: 1, name: '金卡', code: 'gold', minGrowth: 100 }],
    });
    render(
      <StrictMode>
        <MemberListPage />
      </StrictMode>,
    );
    fireEvent.click(await screen.findByRole('button', { name: '修改' }));

    const drawer = document.querySelector('.ant-drawer-section') as HTMLElement;
    expect(drawer).toBeTruthy();
    expect(await within(drawer).findByText('会员编号')).toBeInTheDocument();
    expect(within(drawer).getByText('会员等级')).toBeInTheDocument();
    expect(within(drawer).getByText('备注')).toBeInTheDocument();
    expect(within(drawer).queryByText('手机号')).toBeNull();
    expect(within(drawer).queryByText('来源')).toBeNull();
    const memberNoInput = within(drawer).getByDisplayValue(
      '000000000005',
    ) as HTMLInputElement;
    expect(memberNoInput.disabled).toBe(true);

    fireEvent.click(within(drawer).getByRole('button', { name: '保存' }));
    await waitFor(() =>
      expect(apiMocks.updateResourceApi).toHaveBeenCalledWith(
        '/member/members',
        5,
        expect.not.objectContaining({ memberNo: expect.anything() }),
      ),
    );
  });

  it('renders the ledger in a side drawer with single-line titles and configured time format', async () => {
    useSystemConfigStore.setState({
      loaded: true,
      values: { 'system.dateTimeFormat': 'YYYY/MM/DD HH:mm' },
    });
    apiMocks.getRequestApi.mockImplementation(async (url: string) =>
      url.endsWith('/ledger')
        ? {
            items: [
              {
                id: 1,
                bizType: 'adjust',
                bizNo: 'ADJ-1',
                pointsDelta: 10,
                growthDelta: 5,
                pointsAfter: 130,
                growthAfter: 85,
                remark: '调整',
                createdAt: '2026-12-01T10:00:00+08:00',
              },
            ],
          }
        : { items: [] },
    );
    render(
      <StrictMode>
        <MemberListPage />
      </StrictMode>,
    );
    fireEvent.click(await screen.findByRole('button', { name: '流水' }));
    const modal = await screen.findByRole('dialog');
    expect(document.querySelector('.ant-drawer-section')).toBeInTheDocument();
    expect(document.querySelector('.member-ledger-drawer')).toBeInTheDocument();
    expect(document.querySelector('.member-ledger-table')).toBeInTheDocument();
    expect(document.querySelector('.ant-modal-content')).toBeNull();
    const title = await within(modal).findByText(
      '积分 / 成长值流水（会员 000000000005）',
    );
    expect(title).toHaveStyle({ whiteSpace: 'nowrap' });
    expect(
      (await within(modal).findAllByText('2026/12/01 10:00')).length,
    ).toBeGreaterThan(0);
    expect(apiMocks.getRequestApi).toHaveBeenCalledWith(
      '/member/members/5/ledger',
    );
    const headers = within(modal).getAllByRole('columnheader');
    expect(headers).toHaveLength(8);
    // Header titles match cells through normalizeListColumns (centered, ellipsis tip).
    headers.forEach((header) => {
      expect(header.querySelector('.table-panel-ellipsis-tip')).toBeTruthy();
    });
    const dataRow = document.querySelector(
      '.member-ledger-table .ant-table-tbody tr.ant-table-row',
    ) as HTMLElement;
    expect(dataRow).toBeTruthy();
    const cells = dataRow.querySelectorAll('td');
    expect(cells).toHaveLength(8);
    // Remark cell uses a fixed width with truncated-only ellipsis tip.
    const remarkCell = cells[7];
    expect(remarkCell.classList.contains('ant-table-cell-ellipsis')).toBe(true);
    expect(remarkCell.querySelector('.table-panel-ellipsis-tip')).toBeTruthy();
  });

  it('removes a tenant membership with the unlink icon and remove copy', async () => {
    render(
      <StrictMode>
        <MemberListPage />
      </StrictMode>,
    );
    expect(await screen.findByText('小明')).toBeInTheDocument();
    expect(document.querySelector('.lucide-unlink')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '移除' }));
    const confirmTitle = await screen.findByText('移除会员「小明」');
    const popconfirm = confirmTitle.closest(
      '.ant-popconfirm, .ant-popover',
    ) as HTMLElement;
    expect(popconfirm).toBeTruthy();
    fireEvent.click(within(popconfirm).getByRole('button', { name: /移\s*除/ }));

    await waitFor(() =>
      expect(apiMocks.deleteResourceApi).toHaveBeenCalledWith('/member/members', 5),
    );
  });

  it('exposes member id / mobile, level, source and joined-at search filters', async () => {
    apiMocks.getRequestApi.mockImplementation(async (url: string) =>
      url === '/member/levels'
        ? { items: [{ id: 3, name: '金卡', code: 'gold', minGrowth: 100 }] }
        : { items: [] },
    );
    render(
      <StrictMode>
        <MemberListPage />
      </StrictMode>,
    );

    await waitFor(() =>
      expect(apiMocks.listResourceApi).toHaveBeenCalledWith(
        '/member/members',
        expect.objectContaining({ page: 1, pageSize: 20 }),
      ),
    );
    expect(screen.getByPlaceholderText('会员编号 / 手机号')).toBeInTheDocument();
    expect(await screen.findByText('全部会员等级')).toBeInTheDocument();
    expect(screen.getByText('全部来源')).toBeInTheDocument();
    expect(document.querySelectorAll('.ant-picker-range').length).toBe(1);

    const pickOption = async (placeholder: string, optionText: string) => {
      const select = screen.getByText(placeholder).closest('.ant-select') as HTMLElement;
      fireEvent.mouseDown(select.querySelector('.ant-select-selector') ?? select);
      const options = Array.from(
        document.querySelectorAll('.ant-select-item-option'),
      );
      const option = await waitFor(() => {
        const found = options.find(
          (node) => node.textContent?.trim() === optionText,
        );
        expect(found).toBeTruthy();
        return found as HTMLElement;
      });
      fireEvent.click(option);
    };

    fireEvent.change(screen.getByPlaceholderText('会员编号 / 手机号'), {
      target: { value: '13800002222' },
    });
    await pickOption('全部会员等级', '金卡');
    await pickOption('全部来源', '微信');

    const rangeInputs = document.querySelectorAll('.ant-picker-range input');
    expect(rangeInputs).toHaveLength(2);
    fireEvent.change(rangeInputs[0], { target: { value: '2026-12-01' } });
    fireEvent.keyDown(rangeInputs[0], { key: 'Enter', keyCode: 13 });
    fireEvent.change(rangeInputs[1], { target: { value: '2026-12-31' } });
    fireEvent.keyDown(rangeInputs[1], { key: 'Enter', keyCode: 13 });

    fireEvent.click(screen.getByRole('button', { name: '查询' }));
    await waitFor(() =>
      expect(apiMocks.listResourceApi).toHaveBeenLastCalledWith(
        '/member/members',
        expect.objectContaining({
          keyword: '13800002222',
          levelId: 3,
          sourceChannel: 'wechat',
          joinedFrom: expect.any(String),
          joinedTo: expect.any(String),
          page: 1,
        }),
      ),
    );

    fireEvent.click(screen.getByRole('button', { name: '重置' }));
    await waitFor(() => {
      const params = apiMocks.listResourceApi.mock.lastCall?.[1] as
        | Record<string, unknown>
        | undefined;
      expect(params?.page).toBe(1);
      expect(params?.keyword ?? '').toBe('');
      expect(params?.levelId).toBeUndefined();
      expect(params?.sourceChannel).toBeUndefined();
      expect(params?.joinedFrom).toBeUndefined();
      expect(params?.joinedTo).toBeUndefined();
    });
  });

  it('renders the backend sourceChannel value when present', async () => {
    apiMocks.listResourceApi.mockResolvedValue({
      items: [{ ...row, id: 10, sourceChannel: 'alipay', socialProviders: ['wechat'] }],
      total: 1,
    });
    render(
      <StrictMode>
        <MemberListPage />
      </StrictMode>,
    );
    expect(await screen.findByText('支付宝')).toBeInTheDocument();
  });

  it('blocks points adjustment when both deltas are zero and submits a valid delta', async () => {
    render(
      <StrictMode>
        <MemberListPage />
      </StrictMode>,
    );
    fireEvent.click(await screen.findByRole('button', { name: '调整积分' }));
    const modal = await screen.findByRole('dialog');
    const numInputs = modal.querySelectorAll('input.ant-input-number-input');
    const textarea = modal.querySelector('textarea') as HTMLTextAreaElement;
    expect(numInputs).toHaveLength(2);
    expect(textarea).toBeTruthy();
    // Both numeric deltas default to 0.
    expect((numInputs[0] as HTMLInputElement).value).toBe('0');
    expect((numInputs[1] as HTMLInputElement).value).toBe('0');

    // Only remark filled, both deltas stay at 0 -> inline validation, no request sent.
    fireEvent.change(textarea, { target: { value: '手动调整' } });
    fireEvent.click(within(modal).getByRole('button', { name: /确\s*定|OK/ }));
    expect(
      await within(modal).findByText('积分变动与成长值变动至少填写一项且不为 0'),
    ).toBeInTheDocument();
    expect(apiMocks.postRequestApi).not.toHaveBeenCalled();

    // Provide a non-zero delta -> submits normally.
    fireEvent.change(numInputs[0], { target: { value: '10' } });
    fireEvent.click(within(modal).getByRole('button', { name: /确\s*定|OK/ }));
    await waitFor(() =>
      expect(apiMocks.postRequestApi).toHaveBeenCalledWith(
        '/member/members/5/adjust',
        { pointsDelta: 10, growthDelta: 0, remark: '手动调整' },
      ),
    );
  });

  it('reloads the list after the adjustment is saved, not when the modal opens', async () => {
    render(
      <StrictMode>
        <MemberListPage />
      </StrictMode>,
    );
    expect(await screen.findByText('120')).toBeInTheDocument();
    const callsBeforeOpen = apiMocks.listResourceApi.mock.calls.length;

    fireEvent.click(await screen.findByRole('button', { name: '调整积分' }));
    const modal = await screen.findByRole('dialog');
    // Opening the modal must not trigger a wasted list reload.
    expect(apiMocks.listResourceApi.mock.calls.length).toBe(callsBeforeOpen);

    fireEvent.change(modal.querySelector('textarea') as HTMLTextAreaElement, {
      target: { value: '手动调整' },
    });
    fireEvent.change(modal.querySelectorAll('input.ant-input-number-input')[0], {
      target: { value: '10' },
    });
    apiMocks.listResourceApi.mockResolvedValue({
      items: [{ ...row, points: 130, growth: 80 }],
      total: 1,
    });
    fireEvent.click(within(modal).getByRole('button', { name: /确\s*定|OK/ }));

    await waitFor(() =>
      expect(apiMocks.listResourceApi.mock.calls.length).toBeGreaterThan(callsBeforeOpen),
    );
    expect(await screen.findByText('130')).toBeInTheDocument();
    expect(screen.queryByText('120')).not.toBeInTheDocument();
  });
});
