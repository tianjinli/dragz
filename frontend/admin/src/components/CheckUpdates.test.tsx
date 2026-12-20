import { act, cleanup, render } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  notificationInfo: vi.fn(),
}));

vi.mock('antd', async () => {
  const actual = await vi.importActual<typeof import('antd')>('antd');
  return {
    ...actual,
    App: { useApp: () => ({ notification: { info: mocks.notificationInfo } }) },
  };
});

import { CheckUpdates } from './CheckUpdates';

function stubFetch(tag: string | Error) {
  vi.stubGlobal('fetch', vi.fn(async () => {
    if (tag instanceof Error) throw tag;
    return { text: async () => `<script src="${tag}"></script>` };
  }));
}

describe('CheckUpdates', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    vi.useFakeTimers();
  });

  afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('records the baseline on first load without notifying', async () => {
    stubFetch('/assets/index-abc.js');
    render(<CheckUpdates />);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(vi.mocked(fetch)).toHaveBeenCalledWith(
      expect.stringContaining('/index.html?_'),
      { cache: 'no-store' },
    );
    expect(mocks.notificationInfo).not.toHaveBeenCalled();
    expect(document.querySelector('.check-updates-flag')).toBeNull();
  });

  it('notifies once when the build tag changes', async () => {
    stubFetch('/assets/index-abc.js');
    const { unmount } = render(<CheckUpdates />);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    stubFetch('/assets/index-new.js');
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5 * 60_000);
    });

    expect(mocks.notificationInfo).toHaveBeenCalledTimes(1);
    expect(mocks.notificationInfo.mock.calls[0][0].message).toBe('发现新版本');
    expect(document.querySelector('.check-updates-flag[hidden]')).not.toBeNull();
    unmount();
  });

  it('does not re-notify for repeated checks after one alert', async () => {
    stubFetch('/assets/index-abc.js');
    const { unmount } = render(<CheckUpdates />);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    stubFetch('/assets/index-new.js');
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5 * 60_000);
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5 * 60_000);
    });

    expect(mocks.notificationInfo).toHaveBeenCalledTimes(1);
    unmount();
  });

  it('ignores fetch failures during version checks', async () => {
    stubFetch(new Error('offline'));
    render(<CheckUpdates />);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(mocks.notificationInfo).not.toHaveBeenCalled();
    expect(document.querySelector('.check-updates-flag')).toBeNull();
  });
});
