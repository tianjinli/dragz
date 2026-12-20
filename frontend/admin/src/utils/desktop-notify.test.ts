import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

type PermissionState = 'granted' | 'denied' | 'default';

interface FakeNotification {
  onclick: (() => void) | null;
  close: () => void;
}

let permission: PermissionState;
let requestResult: PermissionState | Promise<PermissionState>;
let requestShouldThrow = false;
const constructorCalls: Array<{ title: string; options: NotificationOptions }> = [];
const instances: FakeNotification[] = [];

class NotificationStub {
  static get permission(): PermissionState { return permission; }
  static requestPermission(): Promise<PermissionState> {
    if (requestShouldThrow) return Promise.reject(new Error('unsupported'));
    return Promise.resolve(requestResult);
  }
  onclick: (() => void) | null = null;
  constructor(public title: string, public options: NotificationOptions) {
    constructorCalls.push({ title, options });
    instances.push(this);
  }
  close() { (this as FakeNotification).onclick = null; }
}

function installNotification() {
  Object.defineProperty(window, 'Notification', { configurable: true, value: NotificationStub });
}

function removeNotification() {
  delete (window as unknown as Record<string, unknown>).Notification;
}

const focusSpy = vi.spyOn(window, 'focus');

import { ensureDesktopNotifyPermission, showDesktopNotify } from './desktop-notify';

describe('ensureDesktopNotifyPermission', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    permission = 'default';
    requestResult = 'granted';
    requestShouldThrow = false;
    constructorCalls.length = 0;
    instances.length = 0;
    removeNotification();
  });

  afterEach(() => {
    removeNotification();
  });

  it('reports denied when Notification does not exist', async () => {
    await expect(ensureDesktopNotifyPermission()).resolves.toBe('denied');
  });

  it('returns an already granted permission without re-requesting', async () => {
    installNotification();
    permission = 'granted';
    const requestSpy = vi.spyOn(NotificationStub, 'requestPermission');

    await expect(ensureDesktopNotifyPermission()).resolves.toBe('granted');
    expect(requestSpy).not.toHaveBeenCalled();
  });

  it('returns an already denied permission without re-requesting', async () => {
    installNotification();
    permission = 'denied';

    await expect(ensureDesktopNotifyPermission()).resolves.toBe('denied');
  });

  it('requests permission while in the default state', async () => {
    installNotification();

    await expect(ensureDesktopNotifyPermission()).resolves.toBe('granted');
  });

  it('maps a rejected requestPermission to denied', async () => {
    installNotification();
    requestShouldThrow = true;

    await expect(ensureDesktopNotifyPermission()).resolves.toBe('denied');
  });
});

describe('showDesktopNotify', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    permission = 'default';
    constructorCalls.length = 0;
    instances.length = 0;
    removeNotification();
  });

  afterEach(() => {
    removeNotification();
  });

  it('does nothing when Notification is missing', () => {
    expect(() => showDesktopNotify({ title: 'hi' })).not.toThrow();
    expect(constructorCalls).toHaveLength(0);
  });

  it('does nothing without the granted permission', () => {
    installNotification();
    permission = 'denied';

    showDesktopNotify({ title: 'hi' });
    expect(constructorCalls).toHaveLength(0);
  });

  it('creates a notification with renotify and the given body/tag', () => {
    installNotification();
    permission = 'granted';

    showDesktopNotify({ title: '新公告', body: '内容', tag: 'notice-1' });

    expect(constructorCalls).toEqual([
      { title: '新公告', options: { body: '内容', tag: 'notice-1', renotify: true } },
    ]);
  });

  it('wires onclick to focus, invoke and close', () => {
    installNotification();
    permission = 'granted';
    const onClick = vi.fn();

    showDesktopNotify({ title: 't', onClick });
    const instance = instances[0] as unknown as FakeNotification;
    expect(instance.onclick).toBeTypeOf('function');

    instance.onclick?.();
    expect(focusSpy).toHaveBeenCalled();
    expect(onClick).toHaveBeenCalledTimes(1);
    expect(instance.onclick).toBeNull();
  });

  it('never sets an onclick handler when none is provided', () => {
    installNotification();
    permission = 'granted';

    showDesktopNotify({ title: 't' });
    expect((instances[0] as unknown as FakeNotification).onclick).toBeNull();
  });
});
