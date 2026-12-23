import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const { getEnabledPluginsApi, notFound } = vi.hoisted(() => ({
  getEnabledPluginsApi: vi.fn(),
  notFound: { handler: null as ((url?: string) => void) | null },
}));

vi.mock('@/api/auth', () => ({ getEnabledPluginsApi }));
vi.mock('@/api/request', () => ({
  registerNotFoundHandler: (handler: (url?: string) => void) => {
    notFound.handler = handler;
  },
}));

import { usePluginsStore } from '@/stores/plugins';
import { registerPluginSync, syncPluginAccess } from './plugin-sync';

describe('plugin access sync', () => {
  let clock = Date.parse('2026-01-01T00:00:00Z');
  beforeEach(() => {
    vi.useFakeTimers();
    clock += 10_000;
    vi.setSystemTime(new Date(clock));
    getEnabledPluginsApi.mockReset();
    usePluginsStore.getState().setEnabled(['system']);
    notFound.handler = null;
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it('reloads access only when the enabled plugin set actually changed', async () => {
    const loader = vi.fn(async () => undefined);
    registerPluginSync(loader);

    getEnabledPluginsApi.mockResolvedValueOnce(['system']);
    expect(await syncPluginAccess()).toBe(false);
    expect(loader).not.toHaveBeenCalled();

    getEnabledPluginsApi.mockResolvedValueOnce(['system', 'notice']);
    expect(await syncPluginAccess()).toBe(true);
    expect(loader).toHaveBeenCalledTimes(1);
    expect(usePluginsStore.getState().enabled).toEqual(['system', 'notice']);
  });

  it('converges on a 404 through the throttled client hook', async () => {
    const loader = vi.fn(async () => undefined);
    registerPluginSync(loader);
    getEnabledPluginsApi.mockResolvedValue(['system']);

    notFound.handler?.('/system/my-notifications');
    expect(getEnabledPluginsApi).toHaveBeenCalledTimes(1);

    // A burst of 404s inside the throttle window must not spam the server.
    notFound.handler?.('/system/my-notifications');
    expect(getEnabledPluginsApi).toHaveBeenCalledTimes(1);
  });
});
