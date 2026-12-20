import { beforeEach, describe, expect, it } from 'vitest';
import { clearAdminStorage, storageKey } from './storage';

/** Namespace is env-derived; recover it from a probe key instead of hardcoding. */
const NAMESPACE = storageKey('probe').replace(/-probe$/, '');

describe('storageKey', () => {
  it('suffixes the store name onto the shared namespace', () => {
    expect(storageKey('access')).toBe(`${NAMESPACE}-access`);
    expect(storageKey('lock-screen')).toBe(`${NAMESPACE}-lock-screen`);
  });
});

describe('clearAdminStorage', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  it('clears only namespaced keys and keeps foreign ones', () => {
    localStorage.setItem(storageKey('access'), '{"state":{}}');
    localStorage.setItem(storageKey('preferences'), '{"state":{}}');
    localStorage.setItem('foreign-key', 'keep-me');

    clearAdminStorage();

    expect(localStorage.getItem(storageKey('access'))).toBeNull();
    expect(localStorage.getItem(storageKey('preferences'))).toBeNull();
    expect(localStorage.getItem('foreign-key')).toBe('keep-me');
  });

  it('leaves localStorage empty when nothing is namespaced', () => {
    localStorage.setItem('foreign-key', 'keep-me');

    clearAdminStorage();

    expect(localStorage.getItem('foreign-key')).toBe('keep-me');
    expect(localStorage.length).toBe(1);
  });
});
