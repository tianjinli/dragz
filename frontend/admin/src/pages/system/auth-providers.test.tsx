import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { AuthProviderPage } from './auth-providers';
import { testAuthProviderApi } from '@/api/system';

// useModal is consumed inside AuthProviderPage at render time. Hoist the
// spies and stub the antd Modal export so both the component and this test
// share the same instance.
const { info, update } = vi.hoisted(() => {
  const update = vi.fn();
  const info = vi.fn(() => ({ update, destroy: vi.fn() }));
  return { info, update };
});

vi.mock('antd', async (importOriginal) => {
  const actual = await importOriginal<typeof import('antd')>();
  return {
    ...actual,
    Modal: {
      ...actual.Modal,
      useModal: () => [{ info }, null],
    },
  };
});

vi.mock('@/api/system', () => ({
  testAuthProviderApi: vi.fn(),
}));

// Render a bare trigger that fires the row's "test connection" action so the
// test reaches runConnectionTest without booting the whole CRUD grid.
vi.mock('@/components/ResourceCrudPage', () => ({
  ResourceCrudPage: ({ rowActions }: { rowActions: Array<{ onClick: (row: { id: number }) => void }> }) => (
    <button onClick={() => rowActions[0].onClick({ id: 7 })}>trigger-test</button>
  ),
}));

vi.mock('@/components/TableEllipsisTip', () => ({
  TableEllipsisTip: ({ children }: { children: React.ReactNode }) => <>{children}</>,
}));

function mockChecks(overrides: Record<string, boolean> = {}) {
  vi.mocked(testAuthProviderApi).mockImplementation((id, check) => {
    const key = String(check ?? 'credentials');
    const ok = overrides[key] ?? true;
    // Simulate a legacy backend that prefixes every key and returns the same
    // first item even when a step is requested; the UI still labels each row.
    return Promise.resolve({ ok, checks: [{ key: `check_${key}`, ok, detail: '' }] });
  });
}

describe('AuthProviderPage 测试连接弹窗', () => {
  beforeEach(() => {
    info.mockClear();
    update.mockClear();
    vi.mocked(testAuthProviderApi).mockReset();
  });

  afterEach(() => cleanup());

  it('一开始就列出全部检查项，当前项旋转，逐项原地更新', async () => {
    mockChecks();

    render(<AuthProviderPage />);
    fireEvent.click(screen.getByText('trigger-test'));

    expect(info).toHaveBeenCalledTimes(1);
    expect(info).toHaveBeenCalledWith(expect.objectContaining({
      centered: true,
      icon: expect.anything(),
      okButtonProps: { hidden: true },
    }));

    // All three rows exist from the start; the first one spins while pending
    // rows use a neutral clock icon.
    const initial = render(<>{info.mock.calls[0][0].content}</>).container;
    expect(within(initial).getByText('凭据完整性')).toBeInTheDocument();
    expect(within(initial).getByText('端点地址合规')).toBeInTheDocument();
    expect(within(initial).getByText('端点连通性')).toBeInTheDocument();
    expect(initial.querySelectorAll('.anticon-loading')).toHaveLength(1);
    expect(initial.querySelectorAll('.anticon-clock-circle')).toHaveLength(2);
    expect(within(initial).getByText('正在检查…')).toBeInTheDocument();

    // Two updates per probe (start + finish) and one final summary.
    await waitFor(() => expect(update).toHaveBeenCalledTimes(7));
    expect(info).toHaveBeenCalledTimes(1);
    expect(vi.mocked(testAuthProviderApi).mock.calls.map((call) => call[1])).toEqual([
      'credentials',
      'endpoints',
      'reachability',
    ]);
    expect(update).toHaveBeenLastCalledWith(expect.objectContaining({
      title: '配置检查通过',
      okButtonProps: { hidden: false },
      closable: true,
    }));
  });

  it('结果列表里通过的检查打勾、未通过的打叉', async () => {
    mockChecks({ endpoints: false });

    render(<AuthProviderPage />);
    fireEvent.click(screen.getByText('trigger-test'));

    await waitFor(() => expect(update).toHaveBeenCalledTimes(7));
    const finalPayload = update.mock.calls[update.mock.calls.length - 1][0];
    const { container } = render(<>{finalPayload.content}</>);
    expect(container.querySelectorAll('.anticon-check-circle')).toHaveLength(2);
    expect(container.querySelectorAll('.anticon-close-circle')).toHaveLength(1);
    expect(container.querySelectorAll('.anticon-loading')).toHaveLength(0);
    expect(within(container).getByText('凭据完整性')).toBeInTheDocument();
    expect(within(container).getByText('端点地址合规')).toBeInTheDocument();
    expect(within(container).getByText('端点连通性')).toBeInTheDocument();
    expect(within(container).getByText(/校验客户端 ID/)).toBeInTheDocument();
    expect(within(container).getByText(/请求授权与令牌端点/)).toBeInTheDocument();
    expect(within(container).queryByText(/check_credentials/)).not.toBeInTheDocument();
  });

  it('请求失败时把弹窗更新为失败态而不是卡在 loading', async () => {
    vi.mocked(testAuthProviderApi).mockRejectedValue(new Error('network'));

    render(<AuthProviderPage />);
    fireEvent.click(screen.getByText('trigger-test'));

    await waitFor(() => expect(update).toHaveBeenCalledTimes(2));
    expect(info).toHaveBeenCalledTimes(1);
    expect(update).toHaveBeenLastCalledWith(expect.objectContaining({
      title: '配置检查未通过',
      okButtonProps: { hidden: false },
    }));
  });
});
