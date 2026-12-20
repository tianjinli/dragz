import { beforeEach, describe, expect, it } from 'vitest';
import { storageKey } from './storage';

// Seed legacy snapshots (older persist versions) before the store module is
// evaluated so rehydration goes through the migrate path, not the defaults.
localStorage.setItem(storageKey('lock-screen'), JSON.stringify({
  state: { locked: true, staleField: 'must-not-survive' },
  version: 2,
}));

const { useLockScreenStore } = await import('./lock-screen');

const rehydratedState = useLockScreenStore.getState();

describe('lock-screen store', () => {
  beforeEach(() => {
    useLockScreenStore.setState({ locked: false });
  });

  it('rehydrates locked=true through the v3 migrate path', () => {
    // A v2 snapshot with locked:true must survive the version bump; any extra
    // persisted field has no state slot, so only the flag itself carries over.
    expect(rehydratedState.locked).toBe(true);
  });

  it('starts unlocked and toggles through lock/unlock', () => {
    useLockScreenStore.getState().lock();
    expect(useLockScreenStore.getState().locked).toBe(true);

    useLockScreenStore.getState().unlock();
    expect(useLockScreenStore.getState().locked).toBe(false);
  });

  it('logoutUnlock releases the lock for the logout flow', () => {
    useLockScreenStore.getState().lock();
    useLockScreenStore.getState().logoutUnlock();
    expect(useLockScreenStore.getState().locked).toBe(false);
  });

  it('persists only the locked flag', () => {
    useLockScreenStore.getState().lock();

    const raw = localStorage.getItem(storageKey('lock-screen'));
    expect(raw).not.toBeNull();
    const persisted = JSON.parse(raw as string) as { state: Record<string, unknown>; version: number };
    expect(persisted.version).toBe(3);
    expect(persisted.state.locked).toBe(true);
    expect(Object.keys(persisted.state)).toEqual(['locked']);
  });
});
