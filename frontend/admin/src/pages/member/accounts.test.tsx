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
import { useAccessStore } from '@/stores/access';

const apiMocks = vi.hoisted(() => ({
  createResourceApi: vi.fn(),
  deleteResourceApi: vi.fn(),
  getMemberAccountApi: vi.fn(),
  getResourceApi: vi.fn(),
  listResourceApi: vi.fn(),
  unbindMemberAccountSocialApi: vi.fn(),
  updateResourceApi: vi.fn(),
  updateResourceEnabledApi: vi.fn(),
  updateResourceVisibleApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  createResourceApi: apiMocks.createResourceApi,
  deleteResourceApi: apiMocks.deleteResourceApi,
  getResourceApi: apiMocks.getResourceApi,
  listResourceApi: apiMocks.listResourceApi,
  storageFileContentUrl: (id: number) => `/api/system/files/${id}/content`,
  unbindUserSocialBindingApi: vi.fn(),
  updateResourceApi: apiMocks.updateResourceApi,
  updateResourceEnabledApi: apiMocks.updateResourceEnabledApi,
  updateResourceVisibleApi: apiMocks.updateResourceVisibleApi,
}));

vi.mock('@/api/member', () => ({
  getMemberAccountApi: apiMocks.getMemberAccountApi,
  unbindMemberAccountSocialApi: apiMocks.unbindMemberAccountSocialApi,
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

import { MemberAccountsPage } from './accounts';

const binding = {
  id: 3,
  providerType: 'wechat',
  providerName: '会员微信',
  externalUserId: 'wx-1',
  externalUsername: 'wx-user',
  externalEmail: '',
  boundAt: '2026-12-02T10:00:00+08:00',
  lastLoginAt: null,
};

const row = {
  id: 5,
  avatarFileId: 7,
  nickname: '小明',
  mobile: '13800002222',
  email: 'xm@example.com',
  gender: 1,
  enabled: true,
  registeredAt: '2026-12-01T10:00:00+08:00',
  remark: '',
  membershipCount: 2,
  socialBindings: [binding],
};

const detail = {
  ...row,
  memberships: [
    {
      tenantId: 2,
      tenantCode: 'tenant-a',
      tenantName: 'A 店',
      tenantEnabled: true,
      tenantLive: true,
      levelId: 1,
      levelName: '金卡',
      levelCode: 'gold',
      points: 120,
      growth: 80,
      source: 'manual',
      enabled: true,
      joinedAt: '2026-12-01T10:00:00+08:00',
      lastActiveAt: null,
      remark: '',
    },
    {
      tenantId: 3,
      tenantCode: 'tenant-b',
      tenantName: 'B 店',
      tenantEnabled: false,
      tenantLive: false,
      levelId: 2,
      levelName: '普通',
      levelCode: 'basic',
      points: 10,
      growth: 5,
      source: 'import',
      enabled: true,
      joinedAt: '2026-12-03T10:00:00+08:00',
      lastActiveAt: null,
      remark: '',
    },
  ],
};

describe('MemberAccountsPage', () => {
  beforeEach(() => {
    useAccessStore.setState({
      userInfo: {
        userId: '1',
        username: 'admin',
        nickname: 'Admin',
        homePath: '/',
        isSuperAdmin: true,
      },
    });
    apiMocks.listResourceApi.mockResolvedValue({ items: [row], total: 1 });
    apiMocks.getMemberAccountApi.mockResolvedValue(detail);
    apiMocks.getResourceApi.mockResolvedValue(detail);
    apiMocks.createResourceApi.mockResolvedValue({ id: 9 });
    apiMocks.updateResourceApi.mockResolvedValue(undefined);
    apiMocks.updateResourceEnabledApi.mockResolvedValue(undefined);
    apiMocks.deleteResourceApi.mockResolvedValue(undefined);
    apiMocks.unbindMemberAccountSocialApi.mockResolvedValue(undefined);
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('lists global member accounts with tenant count and social bindings', async () => {
    render(
      <StrictMode>
        <MemberAccountsPage />
      </StrictMode>,
    );

    await waitFor(() =>
      expect(apiMocks.listResourceApi).toHaveBeenCalledWith(
        '/member/accounts',
        expect.objectContaining({ page: 1, pageSize: 20 }),
      ),
    );
    expect(await screen.findByText('小明')).toBeInTheDocument();
    expect(screen.getByText('13800002222')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '2' })).toBeInTheDocument();
    expect(screen.getAllByText('微信扫码').length).toBeGreaterThan(0);
    expect(screen.getByRole('columnheader', { name: '会员编号' })).toBeInTheDocument();
    expect(screen.getByText('000000000005')).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: '头像' })).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: '租户数' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '预览' })).toBeInTheDocument();
  });

  it('submits the keyword only when clicking query', async () => {
    render(
      <StrictMode>
        <MemberAccountsPage />
      </StrictMode>,
    );
    await waitFor(() => expect(apiMocks.listResourceApi).toHaveBeenCalled());
    const callsAfterLoad = apiMocks.listResourceApi.mock.calls.length;

    fireEvent.change(screen.getByPlaceholderText('昵称、手机号或邮箱'), {
      target: { value: 'xm' },
    });
    expect(apiMocks.listResourceApi.mock.calls.length).toBe(callsAfterLoad);

    fireEvent.click(screen.getByRole('button', { name: /查\s*询/ }));
    await waitFor(() =>
      expect(apiMocks.listResourceApi).toHaveBeenLastCalledWith(
        '/member/accounts',
        expect.objectContaining({ keyword: 'xm', page: 1 }),
      ),
    );
  });

  it('opens the tenant modal when clicking the tenant count', async () => {
    render(
      <StrictMode>
        <MemberAccountsPage />
      </StrictMode>,
    );
    fireEvent.click(await screen.findByRole('button', { name: '2' }));

    expect(await screen.findByText('「小明」归属租户')).toBeInTheDocument();
    await waitFor(() =>
      expect(apiMocks.getMemberAccountApi).toHaveBeenCalledWith(5),
    );
    expect(await screen.findByText('A 店')).toBeInTheDocument();
    expect(screen.getByText('tenant-a')).toBeInTheDocument();
    expect(screen.getByText('B 店')).toBeInTheDocument();
    expect(screen.getByText('不可用')).toBeInTheDocument();
    expect(screen.getByText('金卡')).toBeInTheDocument();
    expect(screen.getByText('导入')).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: '租户标识' })).toBeInTheDocument();
    expect(document.querySelector('.ant-drawer-section')).toBeNull();
  });

  it('opens the user detail drawer with profile and bindings, without the membership section', async () => {
    render(
      <StrictMode>
        <MemberAccountsPage />
      </StrictMode>,
    );
    fireEvent.click(await screen.findByRole('button', { name: '详情' }));

    expect(await screen.findByText('用户详情')).toBeInTheDocument();
    await waitFor(() =>
      expect(apiMocks.getMemberAccountApi).toHaveBeenCalledWith(5),
    );
    const drawer = document.querySelector('.ant-drawer-section') as HTMLElement;
    expect(within(drawer).queryByText('会员详情')).toBeNull();
    expect(within(drawer).queryByText('租户会员关系')).toBeNull();
    expect(within(drawer).queryByText('A 店')).toBeNull();
    const firstDescRow = drawer.querySelector(
      '.ant-descriptions-row',
    ) as HTMLElement;
    expect(firstDescRow.children).toHaveLength(4);
    expect(within(drawer).getByText('小明')).toBeInTheDocument();
    expect(within(drawer).getByText('13800002222')).toBeInTheDocument();
    expect(within(drawer).getByText('2')).toBeInTheDocument();
    expect(await within(drawer).findByText('@wx-user')).toBeInTheDocument();
  });

  it('renders social binding tags in the list without opening the detail drawer', async () => {
    render(
      <StrictMode>
        <MemberAccountsPage />
      </StrictMode>,
    );
    await screen.findByText('小明');
    const tag = document.querySelector(
      '.list-tag-cell > .ant-tag',
    ) as HTMLElement;
    expect(tag).toBeTruthy();
    expect(tag.textContent).toBe('微信扫码');
    expect(tag).not.toHaveStyle({ cursor: 'pointer' });
    fireEvent.click(tag);
    expect(document.querySelector('.ant-drawer-section')).toBeNull();
    expect(apiMocks.getMemberAccountApi).not.toHaveBeenCalled();
  });

  it('creates a global member account with a required mobile', async () => {
    render(
      <StrictMode>
        <MemberAccountsPage />
      </StrictMode>,
    );
    fireEvent.click(await screen.findByRole('button', { name: '新增' }));
    const mobileInput = await screen.findByLabelText('手机号', {
      selector: 'input',
    });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(apiMocks.createResourceApi).not.toHaveBeenCalled();

    fireEvent.change(mobileInput, { target: { value: '13900001111' } });
    fireEvent.change(screen.getByLabelText('昵称', { selector: 'input' }), {
      target: { value: '新会员' },
    });
    fireEvent.click(screen.getByRole('button', { name: '保存' }));
    await waitFor(() =>
      expect(apiMocks.createResourceApi).toHaveBeenCalledWith(
        '/member/accounts',
        expect.objectContaining({
          mobile: '13900001111',
          nickname: '新会员',
          gender: 0,
          enabled: true,
        }),
      ),
    );
  });

  it('unbinds a social identity from the edit drawer through the member route', async () => {
    render(
      <StrictMode>
        <MemberAccountsPage />
      </StrictMode>,
    );
    fireEvent.click(await screen.findByRole('button', { name: '修改' }));
    await waitFor(() =>
      expect(apiMocks.getResourceApi).toHaveBeenCalledWith('/member/accounts/5'),
    );

    expect(await screen.findByText('wx-user')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: '解绑' }));
    await screen.findByText('解绑后该用户将无法再使用此社交账号登录。');
    const confirmButtons = screen.getAllByRole('button', { name: /解\s*绑/ });
    fireEvent.click(confirmButtons[confirmButtons.length - 1]);

    await waitFor(() =>
      expect(apiMocks.unbindMemberAccountSocialApi).toHaveBeenCalledWith(5, 3),
    );
    await waitFor(() =>
      expect(apiMocks.listResourceApi.mock.calls.length).toBeGreaterThanOrEqual(2),
    );
  });
});
