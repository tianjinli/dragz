import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  getMailStatusApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  getMailStatusApi: mocks.getMailStatusApi,
}));

import { useMailConfigured } from './useMailConfigured';

describe('useMailConfigured', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.getMailStatusApi.mockReset();
  });

  afterEach(cleanup);

  it('starts optimistic (true) before the probe resolves', async () => {
    mocks.getMailStatusApi.mockReturnValue(new Promise(() => undefined));

    const { result } = renderHook(() => useMailConfigured());

    expect(result.current).toBe(true);
  });

  it('reflects a negative probe result', async () => {
    mocks.getMailStatusApi.mockResolvedValue({ configured: false });

    const { result } = renderHook(() => useMailConfigured());

    await act(async () => {});
    expect(result.current).toBe(false);
  });

  it('keeps the optimistic default when the probe fails', async () => {
    mocks.getMailStatusApi.mockRejectedValue(new Error('network down'));

    const { result } = renderHook(() => useMailConfigured());

    await act(async () => {});
    expect(result.current).toBe(true);
  });

  it('keeps the optimistic default when the status shape is unexpected', async () => {
    mocks.getMailStatusApi.mockResolvedValue({});

    const { result } = renderHook(() => useMailConfigured());

    await act(async () => {});
    expect(result.current).toBe(true);
  });

  it('defers the probe while enabled is false', async () => {
    const { result, rerender } = renderHook(
      ({ enabled }) => useMailConfigured(enabled),
      { initialProps: { enabled: false } },
    );

    await act(async () => {});
    expect(mocks.getMailStatusApi).not.toHaveBeenCalled();
    expect(result.current).toBe(true);

    // Opening the control flips enabled and the probe runs then.
    mocks.getMailStatusApi.mockResolvedValue({ configured: false });
    rerender({ enabled: true });
    await act(async () => {});
    expect(mocks.getMailStatusApi).toHaveBeenCalledTimes(1);
    expect(result.current).toBe(false);
  });

  it('re-probes when refreshKey changes', async () => {
    mocks.getMailStatusApi.mockResolvedValue({ configured: true });
    const { rerender } = renderHook(({ refreshKey }) => useMailConfigured(true, refreshKey), {
      initialProps: { refreshKey: 0 },
    });
    await act(async () => {});
    expect(mocks.getMailStatusApi).toHaveBeenCalledTimes(1);

    mocks.getMailStatusApi.mockResolvedValue({ configured: false });
    rerender({ refreshKey: 1 });
    await act(async () => {});
    expect(mocks.getMailStatusApi).toHaveBeenCalledTimes(2);
  });
});
