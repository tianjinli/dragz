import { beforeEach, describe, expect, it, vi } from 'vitest';
import { storageKey } from '@/stores/storage';
import { acquireAccessToken, isFreshAccessToken } from './auth-sync';

const LOCK_KEY = storageKey('refresh-lock');

function writeLock(id: string, at: number) {
  localStorage.setItem(LOCK_KEY, JSON.stringify({ id, at }));
}

/** Minimal HS256-shaped token with an arbitrary `exp` (seconds). */
function jwtWithExp(expSeconds: number): string {
  const payload = btoa(JSON.stringify({ exp: expSeconds }));
  return `header.${payload.replace(/=+$/, '')}.sig`;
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

describe('isFreshAccessToken', () => {
  const now = Math.floor(Date.now() / 1000);

  it('accepts a token whose exp is comfortably in the future', () => {
    expect(isFreshAccessToken(jwtWithExp(now + 600))).toBe(true);
  });

  it('rejects expired tokens and ones about to expire', () => {
    expect(isFreshAccessToken(jwtWithExp(now - 10))).toBe(false);
    expect(isFreshAccessToken(jwtWithExp(now + 2))).toBe(false); // within the 5s skew
  });

  it('rejects missing or malformed tokens', () => {
    expect(isFreshAccessToken(null)).toBe(false);
    expect(isFreshAccessToken(undefined)).toBe(false);
    expect(isFreshAccessToken('not-a-jwt')).toBe(false);
    // A broken payload (the middle segment) cannot be parsed.
    const [head, , sig] = jwtWithExp(now + 600).split('.');
    expect(isFreshAccessToken(`${head}.not-json.${sig}`)).toBe(false);
  });
});
