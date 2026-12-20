import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const mocks = vi.hoisted(() => ({
  getSmsStatusApi: vi.fn(),
}));

vi.mock('@/api/system', () => ({
  getSmsStatusApi: mocks.getSmsStatusApi,
}));

import { useSmsConfigured } from './useSmsConfigured';

describe('useSmsConfigured', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.getSmsStatusApi.mockReset();
  });

  afterEach(cleanup);

  it('starts optimistic (true) before the probe resolves', async () => {
    mocks.getSmsStatusApi.mockReturnValue(new Promise(() => undefined));

    const { result } = renderHook(() => useSmsConfigured());

    expect(result.current).toBe(true);
  });

  it('reflects a negative probe result', async () => {
    mocks.getSmsStatusApi.mockResolvedValue({ configured: false });

    const { result } = renderHook(() => useSmsConfigured());

    await act(async () => {});
    expect(result.current).toBe(false);
  });

  it('keeps the optimistic default when the probe fails', async () => {
    mocks.getSmsStatusApi.mockRejectedValue(new Error('network down'));

    const { result } = renderHook(() => useSmsConfigured());

    await act(async () => {});
    expect(result.current).toBe(true);
  });

  it('re-probes when refreshKey changes', async () => {
    mocks.getSmsStatusApi.mockResolvedValue({ configured: true });
    const { rerender } = renderHook(({ refreshKey }) => useSmsConfigured(true, refreshKey), {
      initialProps: { refreshKey: 0 },
    });
    await act(async () => {});
    expect(mocks.getSmsStatusApi).toHaveBeenCalledTimes(1);

    mocks.getSmsStatusApi.mockResolvedValue({ configured: false });
    rerender({ refreshKey: 1 });
    await act(async () => {});
    expect(mocks.getSmsStatusApi).toHaveBeenCalledTimes(2);
  });
});
