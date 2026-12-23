import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { message } from 'antd';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ProfilePage } from './ProfilePage';

/** True when `text` exists outside the tag cell's hidden measuring mirror. */
function visibleText(text: string): boolean {
  return screen
    .queryAllByText(text)
    .some((node) => !node.closest('.list-tag-measure'));
}

const mocks = vi.hoisted(() => ({
  updateProfileApi: vi.fn(),
  uploadAvatarApi: vi.fn(),
  changePasswordApi: vi.fn(),
  listDictionaryValuesApi: vi.fn(),
  listSocialProvidersApi: vi.fn(),
  listMyIdentitiesApi: vi.fn(),
  loadAccess: vi.fn(),
  logout: vi.fn(),
  navigate: vi.fn(),
  userInfo: null as Record<string, unknown> | null,
}));

vi.mock('@/api/auth', () => ({
  getUserInfoApi: vi.fn(),
  updateProfileApi: mocks.updateProfileApi,
  uploadAvatarApi: mocks.uploadAvatarApi,
  changePasswordApi: mocks.changePasswordApi,
  verifyPasswordApi: vi.fn(),
  listSocialProvidersApi: mocks.listSocialProvidersApi,
  listMyIdentitiesApi: mocks.listMyIdentitiesApi,
  startOAuthApi: vi.fn(),
  unbindIdentityApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  getMailStatusApi: vi.fn().mockResolvedValue({ configured: true }),
  listDictionaryValuesApi: mocks.listDictionaryValuesApi,
  parseStorageFileId: () => null,
  storageFileContentUrl: () => '',
  toAbsoluteHttpUrl: (url: string) => url,
}));

vi.mock('@/stores/auth', () => ({
  useAuthStore: Object.assign(
    (selector: (state: { loadAccess: typeof mocks.loadAccess }) => unknown) =>
      selector({ loadAccess: mocks.loadAccess }),
    { getState: () => ({ logout: mocks.logout, loadAccess: mocks.loadAccess }) },
  ),
}));

vi.mock('@/stores/access', () => ({
  useAccessStore: (selector: (state: { userInfo: unknown }) => unknown) =>
    selector({ userInfo: mocks.userInfo }),
  hasAccessByCodes: () => true,
}));

vi.mock('react-router-dom', () => ({
  useNavigate: () => mocks.navigate,
  useLocation: () => ({ pathname: '/profile', search: '', state: null, key: 'default' }),
}));

vi.mock('@/components/AvatarCropModal', () => ({
  AvatarCropModal: ({
    open,
    onSave,
  }: {
    open: boolean;
    onSave: (blob: Blob) => void;
  }) => (open ? <button type="button" onClick={() => onSave(new Blob(['x']))}>crop</button> : null),
}));

vi.mock('antd', async (importOriginal) => {
  const actual = await importOriginal<typeof import('antd')>();
  return {
    ...actual,
    message: { ...actual.message, error: vi.fn(), success: vi.fn() },
  };
});

function renderPage() {
  return render(<ProfilePage />);
}

describe('ProfilePage', () => {
  beforeEach(() => {
    mocks.userInfo = {
      avatar: '',
      createdAt: '2026-01-01T00:00:00Z',
      departmentName: '研发部',
      email: 'alice@example.com',
      gender: 0,
      lastLoginAt: '2026-01-02T00:00:00Z',
      updatedAt: '2026-01-04T00:00:00Z',
      positionNames: ['前端工程师'],
      mobile: '13800138000',
      mustChangePassword: false,
      passwordChangedAt: '2026-01-03T00:00:00Z',
      passwordMinLength: 8,
      nickname: '张三',
      roleNames: ['管理员'],
      enabled: true,
      tenantId: 1,
      userId: 'U-1001',
      username: 'alice',
    };
    mocks.updateProfileApi.mockReset().mockResolvedValue(undefined);
    mocks.changePasswordApi.mockReset().mockResolvedValue({ reloginRequired: true, success: true });
    mocks.listDictionaryValuesApi.mockReset().mockResolvedValue({
      displayType: 'segmented',
      items: [
        { id: 5, label: '男', value: 'male' },
        { id: 6, label: '女', value: 'female' },
        { id: 7, label: '保密', value: 'unknown' },
      ],
    });
    mocks.uploadAvatarApi.mockReset().mockResolvedValue({ id: 42, success: true });
    mocks.listSocialProvidersApi.mockReset().mockResolvedValue([
      { enabled: true, id: 1, name: 'GitHub', providerType: 'github', remark: '', sort: 0 },
    ]);
    mocks.listMyIdentitiesApi.mockReset().mockResolvedValue([]);
    mocks.loadAccess.mockReset().mockResolvedValue(undefined);
    mocks.logout.mockReset().mockResolvedValue(undefined);
    mocks.navigate.mockReset();
    vi.mocked(message.success).mockClear();
    vi.mocked(message.error).mockClear();
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it('renders the centered identity block and two settings sections', async () => {
    renderPage();

    expect(screen.getByText('张三')).toBeInTheDocument();
    expect(screen.getByText('alice')).toBeInTheDocument();
    expect(screen.getByText('研发部')).toBeInTheDocument();
    // Positions and roles are tag groups now, so each name also exists in the
    // hidden measuring mirror — assert at least one copy is really visible.
    expect(visibleText('前端工程师')).toBe(true);
    expect(visibleText('管理员')).toBe(true);
    const factTags = Array.from(
      document.querySelectorAll('.settings-fact dd .list-tag-cell > .ant-tag'),
    ).map((node) => node.textContent);
    expect(factTags).toEqual(['前端工程师', '管理员']);
    expect(screen.getByText('注册')).toBeInTheDocument();
    expect(screen.getByText('更新')).toBeInTheDocument();

    const nav = screen.getByRole('navigation', { name: '个人中心' });
    await waitFor(() => expect(within(nav).getAllByRole('button')).toHaveLength(3));
    // 社交绑定 sits below 账号安全 in the rail.
    expect(within(nav).getAllByRole('button').map((node) => node.textContent)).toEqual([
      '基本资料',
      '账号安全',
      '社交绑定',
    ]);
    expect(within(nav).getByRole('button', { name: '基本资料' })).toHaveAttribute('aria-current', 'page');
  });

  it('hides 社交绑定 when no social config is configured', async () => {
    mocks.listSocialProvidersApi.mockResolvedValue([]);
    renderPage();

    const nav = screen.getByRole('navigation', { name: '个人中心' });
    await waitFor(() => expect(mocks.listSocialProvidersApi).toHaveBeenCalled());
    expect(within(nav).queryByRole('button', { name: '社交绑定' })).toBeNull();
    expect(within(nav).getAllByRole('button').map((node) => node.textContent)).toEqual([
      '基本资料',
      '账号安全',
    ]);
  });

  it('lists configured social providers under 社交绑定', async () => {
    renderPage();

    fireEvent.click(await screen.findByRole('button', { name: '社交绑定' }));
    expect(await screen.findByRole('heading', { name: '社交绑定' })).toBeInTheDocument();
    expect(screen.getAllByText('GitHub').length).toBeGreaterThan(0);
    expect(screen.getByRole('button', { name: '绑定' })).not.toBeDisabled();
  });

  it('switches settings sections with the rail navigation', async () => {
    renderPage();

    fireEvent.click(screen.getByRole('button', { name: '账号安全' }));
    await waitFor(() => expect(screen.getByRole('heading', { name: '账号安全' })).toBeInTheDocument());
    expect(screen.getByRole('button', { name: '账号安全' })).toHaveAttribute('aria-current', 'page');
    expect(screen.getByText('a***e@example.com')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: '基本资料' }));
    await waitFor(() =>
      expect(screen.getByRole('heading', { name: '基本资料' })).toBeInTheDocument(),
    );
  });

  it('switches sections without prompting for unsaved edits', async () => {
    const confirmSpy = vi.spyOn(window, 'confirm');
    const addSpy = vi.spyOn(window, 'addEventListener');
    const { container } = renderPage();

    fireEvent.change(container.querySelector<HTMLInputElement>('#nickname')!, {
      target: { value: '张三改' },
    });

    fireEvent.click(screen.getByRole('button', { name: '账号安全' }));

    // Leaving 基本资料 drops the edit silently: no confirm dialog, no unload hook.
    await waitFor(() => expect(screen.getByRole('heading', { name: '账号安全' })).toBeInTheDocument());
    expect(confirmSpy).not.toHaveBeenCalled();
    expect(addSpy).not.toHaveBeenCalledWith('beforeunload', expect.any(Function));
  });

  it('uploads a cropped avatar and refreshes access state', async () => {
    const { container } = renderPage();
    const input = container.querySelector<HTMLInputElement>('input[type="file"]')!;
    const file = new File([new Uint8Array([1, 2, 3])], 'avatar.png', { type: 'image/png' });
    Object.defineProperty(input, 'files', { value: [file] });
    input.dispatchEvent(new Event('change', { bubbles: true }));

    fireEvent.click(await screen.findByRole('button', { name: 'crop' }));

    await waitFor(() => expect(mocks.uploadAvatarApi).toHaveBeenCalledTimes(1));
    const uploaded = mocks.uploadAvatarApi.mock.calls[0][0] as File;
    expect(uploaded).toBeInstanceOf(File);
    expect(uploaded.name).toBe('avatar.jpg');
    expect(uploaded.type).toBe('image/jpeg');
    expect(mocks.updateProfileApi).not.toHaveBeenCalled();
    expect(mocks.loadAccess).toHaveBeenCalledTimes(1);
    expect(message.success).toHaveBeenCalled();
  });
});
