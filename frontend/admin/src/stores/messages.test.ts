import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('@/api/system', () => ({
  listMyNoticesApi: vi.fn(async () => ({
    items: [
      {
        id: 1,
        title: '公告 A',
        noticeType: 'notice',
        read: false,
        publishAt: '2026-11-19T10:00:00Z',
      },
    ],
    total: 1,
  })),
  listMyNotificationsApi: vi.fn(async () => ({
    items: [
      {
        id: 2,
        title: '系统提醒',
        channel: 'system',
        content: '<p>系统<strong>提醒</strong></p>',
        read: false,
        createdAt: '2026-11-19T11:00:00Z',
      },
    ],
    total: 1,
  })),
  markNoticeReadApi: vi.fn(async () => undefined),
  markNotificationReadApi: vi.fn(async () => undefined),
}));

vi.mock('@/stores/access', () => ({
  useAccessStore: {
    getState: () => ({ accessToken: 'token' }),
  },
}));

describe('useMessagesStore', () => {
  beforeEach(() => {
    vi.resetModules();
    vi.unstubAllGlobals();
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('merges notices and notifications and computes unread totals', async () => {
    const { useMessagesStore } = await import('./messages');
    useMessagesStore.setState({
      connected: false,
      items: [],
      unread: { notices: 0, notifications: 0, total: 0 },
      marqueeItems: [],
    });
    await useMessagesStore.getState().refresh();
    const state = useMessagesStore.getState();
    expect(state.items).toHaveLength(2);
    expect(state.unread.notices).toBe(1);
    expect(state.unread.notifications).toBe(1);
    expect(state.unread.total).toBe(2);
    expect(state.items.find((item) => item.kind === 'notification')).toEqual(
      expect.objectContaining({
        content: '<p>系统<strong>提醒</strong></p>',
        summary: '系统提醒',
      }),
    );
  });

  it('applies unread payloads from the socket', async () => {
    const { useMessagesStore } = await import('./messages');
    useMessagesStore.getState().applyUnread({
      notices: 3,
      notifications: 4,
      total: 7,
    });
    expect(useMessagesStore.getState().unread).toEqual({
      notices: 3,
      notifications: 4,
      total: 7,
    });
  });

  it('ignores close events from a socket replaced by a StrictMode restart', async () => {
    vi.useFakeTimers();
    class FakeWebSocket {
      static instances: FakeWebSocket[] = [];
      onopen: (() => void) | null = null;
      onclose: (() => void) | null = null;
      onerror: (() => void) | null = null;
      onmessage: ((event: { data: string }) => void) | null = null;
      close = vi.fn();
      constructor(_url: string) { FakeWebSocket.instances.push(this); }
    }
    vi.stubGlobal('WebSocket', FakeWebSocket);
    const { useMessagesStore } = await import('./messages');
    useMessagesStore.getState().startRealtime();
    const staleClose = FakeWebSocket.instances[0].onclose;
    useMessagesStore.getState().stopRealtime();
    useMessagesStore.getState().startRealtime();
    expect(FakeWebSocket.instances).toHaveLength(2);
    staleClose?.();
    expect(vi.getTimerCount()).toBe(0);
    useMessagesStore.getState().stopRealtime();
  });

  it('waits for the handshake before closing a connecting socket', async () => {
    vi.useFakeTimers();
    class FakeWebSocket {
      static instances: FakeWebSocket[] = [];
      readyState = 0;
      onopen: (() => void) | null = null;
      onclose: (() => void) | null = null;
      onerror: (() => void) | null = null;
      onmessage: ((event: { data: string }) => void) | null = null;
      close = vi.fn();
      constructor(_url: string) { FakeWebSocket.instances.push(this); }
    }
    vi.stubGlobal('WebSocket', FakeWebSocket);
    const { useMessagesStore } = await import('./messages');
    useMessagesStore.getState().startRealtime();
    const connecting = FakeWebSocket.instances[0];
    useMessagesStore.getState().stopRealtime();
    expect(connecting.close).not.toHaveBeenCalled();
    connecting.onopen?.();
    expect(connecting.close).toHaveBeenCalledTimes(1);
  });

  it('keeps polling active while retrying a failed socket', async () => {
    vi.useFakeTimers();
    class FakeWebSocket {
      static instances: FakeWebSocket[] = [];
      onopen: (() => void) | null = null;
      onclose: (() => void) | null = null;
      onerror: (() => void) | null = null;
      onmessage: ((event: { data: string }) => void) | null = null;
      close = vi.fn();
      constructor(_url: string) { FakeWebSocket.instances.push(this); }
    }
    vi.stubGlobal('WebSocket', FakeWebSocket);
    const { useMessagesStore } = await import('./messages');
    useMessagesStore.getState().startRealtime();
    FakeWebSocket.instances[0].onclose?.();
    expect(vi.getTimerCount()).toBe(2);
    await vi.advanceTimersByTimeAsync(1000);
    expect(FakeWebSocket.instances).toHaveLength(2);
    expect(vi.getTimerCount()).toBe(1);
    useMessagesStore.getState().stopRealtime();
    vi.useRealTimers();
  });

  it('stops reconnecting when the server revokes realtime access', async () => {
    vi.useFakeTimers();
    class FakeWebSocket {
      static instances: FakeWebSocket[] = [];
      onopen: (() => void) | null = null;
      onclose: ((event: { code: number }) => void) | null = null;
      onerror: (() => void) | null = null;
      onmessage: ((event: { data: string }) => void) | null = null;
      close = vi.fn();
      constructor(_url: string) { FakeWebSocket.instances.push(this); }
    }
    vi.stubGlobal('WebSocket', FakeWebSocket);
    const { useMessagesStore } = await import('./messages');
    const expired = vi.fn();
    window.addEventListener('admin:login-expired', expired);
    useMessagesStore.getState().startRealtime();
    FakeWebSocket.instances[0].onclose?.({ code: 4403 });
    expect(expired).toHaveBeenCalledTimes(1);
    expect(vi.getTimerCount()).toBe(0);
    await vi.advanceTimersByTimeAsync(31_000);
    expect(FakeWebSocket.instances).toHaveLength(1);
    useMessagesStore.getState().stopRealtime();
    window.removeEventListener('admin:login-expired', expired);
    vi.useRealTimers();
  });

  it('caps reconnect attempts when the handshake keeps failing', async () => {
    vi.useFakeTimers();
    class FakeWebSocket {
      static instances: FakeWebSocket[] = [];
      onopen: (() => void) | null = null;
      onclose: ((event: { code: number }) => void) | null = null;
      onerror: (() => void) | null = null;
      onmessage: ((event: { data: string }) => void) | null = null;
      close = vi.fn();
      constructor(_url: string) { FakeWebSocket.instances.push(this); }
    }
    vi.stubGlobal('WebSocket', FakeWebSocket);
    const { useMessagesStore } = await import('./messages');
    useMessagesStore.getState().startRealtime();
    for (let i = 0; i < 10; i += 1) {
      FakeWebSocket.instances[FakeWebSocket.instances.length - 1].onclose?.({ code: 1006 });
      await vi.advanceTimersByTimeAsync(31_000);
    }
    const attempts = FakeWebSocket.instances.length;
    expect(attempts).toBeLessThanOrEqual(8);
    await vi.advanceTimersByTimeAsync(120_000);
    expect(FakeWebSocket.instances).toHaveLength(attempts);
    useMessagesStore.getState().stopRealtime();
    vi.useRealTimers();
  });

  it('bumps the notice badge locally for broadcast notices', async () => {
    const { useMessagesStore } = await import('./messages');
    useMessagesStore.setState({
      unread: { notices: 1, notifications: 2, total: 3 },
    });
    useMessagesStore.getState().bumpUnreadNotice();
    expect(useMessagesStore.getState().unread).toEqual({
      notices: 2,
      notifications: 2,
      total: 4,
    });
  });

  it('plays pinned notices first and queues the rest by arrival', async () => {
    const { useMessagesStore } = await import('./messages');
    const make = (id: number, at: string, pinned = false) => ({
      id,
      kind: 'notice' as const,
      title: `公告 ${id}`,
      noticeType: 'announcement',
      priority: 'urgent',
      read: false,
      pinned,
      at,
    });
    useMessagesStore.setState({
      items: [],
      marqueeItems: [],
      unread: { notices: 0, notifications: 0, total: 0 },
    });

    useMessagesStore.getState().prepend(make(1, '2026-11-01T00:00:00Z'));
    useMessagesStore.getState().prepend(make(2, '2026-11-02T00:00:00Z'));
    // Unpinned: oldest first, so a newer notice waits at the back.
    expect(useMessagesStore.getState().marqueeItems.map((item) => item.id)).toEqual([1, 2]);

    useMessagesStore.getState().prepend(make(3, '2026-11-03T00:00:00Z', true));
    // Pinned: immediately at the head, ahead of the queue.
    expect(useMessagesStore.getState().marqueeItems.map((item) => item.id)).toEqual([3, 1, 2]);
  });
});
