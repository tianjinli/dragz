import { beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  confirm: vi.fn(),
  destroyAll: vi.fn(),
}));

vi.mock('antd', () => ({ Modal: mocks }));

import { confirmLogout } from './confirm-logout';

describe('confirmLogout', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('opens a centered confirm whose cancel button holds focus', () => {
    confirmLogout(() => undefined);

    expect(mocks.confirm).toHaveBeenCalledTimes(1);
    const config = mocks.confirm.mock.calls[0][0];
    expect(config.centered).toBe(true);
    expect(config.autoFocusButton).toBe('cancel');
    expect(config.okText).toBe('确定');
    expect(config.cancelText).toBe('取消');
  });

  it('uses the default translated title unless one is passed', () => {
    confirmLogout(() => undefined);
    expect(mocks.confirm.mock.calls[0][0].title).toBe('确定退出登录吗？');

    confirmLogout(() => undefined, '自定义标题');
    expect(mocks.confirm.mock.calls[1][0].title).toBe('自定义标题');
  });

  it('destroys the dialog after the sync onOk callback runs', async () => {
    const onOk = vi.fn();
    confirmLogout(onOk);

    mocks.confirm.mock.calls[0][0].onOk();
    // destroyAll fires from a .finally microtask after the callback returns.
    await Promise.resolve();
    expect(onOk).toHaveBeenCalledTimes(1);
    expect(mocks.destroyAll).toHaveBeenCalledTimes(1);
  });

  it('waits for the async onOk to settle before destroying', async () => {
    let release: (() => void) | undefined;
    const onOk = vi.fn(() => new Promise<void>((resolve) => { release = resolve; }));
    confirmLogout(onOk);

    const config = mocks.confirm.mock.calls[0][0];
    // The confirm callback must not return the promise — otherwise antd keeps
    // the dialog open while logout navigates away.
    expect(config.onOk()).toBeUndefined();
    expect(mocks.destroyAll).not.toHaveBeenCalled();

    release?.();
    await Promise.resolve();
    await Promise.resolve();
    expect(mocks.destroyAll).toHaveBeenCalled();
  });
});
