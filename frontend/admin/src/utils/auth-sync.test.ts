import { beforeEach, describe, expect, it, vi } from 'vitest';
import { storageKey } from '@/stores/storage';
import { acquireAccessToken } from './auth-sync';

const LOCK_KEY = storageKey('refresh-lock');

function writeLock(id: string, at: number) {
  localStorage.setItem(LOCK_KEY, JSON.stringify({ id, at }));
}

describe('acquireAccessToken', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it('refreshes itself and releases the lock when the lock is stale', async () => {
    writeLock('other-tab', Date.now() - 60_000);
    const refresh = vi.fn(async () => 'fresh-token');

    const acquired = await acquireAccessToken(refresh);

    expect(acquired).toEqual({ token: 'fresh-token', fromPeer: false });
    expect(refresh).toHaveBeenCalledTimes(1);
    // Released so the next tab does not wait for the TTL.
    expect(localStorage.getItem(LOCK_KEY)).toBeNull();
  });

  it('releases the lock even when the refresh call fails', async () => {
    const refresh = vi.fn(async () => {
      throw new Error('network down');
    });

    await expect(acquireAccessToken(refresh)).rejects.toThrow('network down');
    expect(localStorage.getItem(LOCK_KEY)).toBeNull();
  });

  it('ignores a corrupt lock value instead of deadlocking', async () => {
    localStorage.setItem(LOCK_KEY, 'not-json');
    const refresh = vi.fn(async () => 'fresh-token');

    const acquired = await acquireAccessToken(refresh);

    expect(acquired.token).toBe('fresh-token');
    expect(acquired.fromPeer).toBe(false);
  });
});
