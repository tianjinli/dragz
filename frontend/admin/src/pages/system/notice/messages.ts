import { create } from "zustand";
import {
  listMyNoticesApi,
  listMyNotificationsApi,
  markNoticeReadApi,
  markNotificationReadApi,
  type ResourceRecord,
} from "./api";
import { useAccessStore } from "@/stores/access";
import {
  ensureDesktopNotifyPermission,
  showDesktopNotify,
} from "@/utils/desktop-notify";
import {
  normalizeNoticePriority,
  normalizeNoticeType,
} from "./notice-utils";
import { richTextToPlainText } from "@/utils/rich-text";

/**
 * The server closes with this code when the account lost realtime access
 * (member removed/disabled, force logout or account deletion). A reconnect
 * handshake would be rejected, so the client must not retry in a loop.
 */
const WS_CLOSE_ACCESS_REVOKED = 4403;

/**
 * A rejected handshake (e.g. the member was removed while offline) is
 * indistinguishable from a network failure, so cap the backoff loop instead of
 * retrying forever. Polling continues to run.
 */
const MAX_RECONNECT_ATTEMPTS = 6;

export type InboxKind = "notice" | "notification";
export type InboxTab = "notification" | "announcement";

export interface InboxItem {
  id: number;
  kind: InboxKind;
  title: string;
  content?: string;
  summary?: string;
  channel?: string;
  noticeType?: string;
  priority?: string;
  /** Pinned notices jump the marquee queue and play immediately. */
  pinned?: boolean;
  publisherName?: string;
  publisherAvatar?: string;
  read: boolean;
  at: string;
  raw?: ResourceRecord;
}

interface UnreadCounts {
  notices: number;
  notifications: number;
  total: number;
}

interface MessagesState {
  connected: boolean;
  items: InboxItem[];
  unread: UnreadCounts;
  /** Unread urgent notices shown as top marquee. */
  marqueeItems: InboxItem[];
  /**
   * Header inbox panel state. Kept in the store (not in the bell component)
   * so the user-dropdown entry, which lives in the core header, can open the
   * panel the plugin renders.
   */
  inboxOpen: boolean;
  inboxTab: InboxTab;
  openInbox: () => void;
  closeInbox: () => void;
  setInboxTab: (tab: InboxTab) => void;
  refresh: () => Promise<void>;
  markRead: (item: InboxItem) => Promise<void>;
  dismissMarquee: (id: number) => void;
  removeNotice: (id: number) => void;
  applyUnread: (counts: Partial<UnreadCounts>) => void;
  /** Local +1 for broadcast notices; authoritative resync happens on refresh. */
  bumpUnreadNotice: () => void;
  prepend: (item: InboxItem, opts?: { desktopNotify?: boolean }) => void;
  startRealtime: () => void;
  stopRealtime: () => void;
}

const EMPTY_UNREAD: UnreadCounts = { notices: 0, notifications: 0, total: 0 };

let socket: WebSocket | null = null;
let reconnectTimer: number | null = null;
let pollTimer: number | null = null;
let reconnectAttempt = 0;
let socketGeneration = 0;
let started = false;
const desktopNotified = new Set<string>();

/**
 * Calling close() while a WebSocket is still CONNECTING makes Chromium log
 * "WebSocket is closed before the connection is established". StrictMode's
 * double-invoked effect hits this on every dev mount, so let the handshake
 * settle first and only then close the stale socket.
 */
function closeSocket(ws: WebSocket | null) {
  if (!ws) return;
  ws.onopen = null;
  ws.onclose = null;
  ws.onerror = null;
  ws.onmessage = null;
  if (ws.readyState === 0) {
    ws.onopen = () => ws.close();
    return;
  }
  try {
    ws.close();
  } catch {
    /* ignore */
  }
}

function asBool(value: unknown) {
  return value === true || value === 1 || value === "1";
}

function mapNotice(row: ResourceRecord): InboxItem {
  return {
    id: Number(row.id),
    kind: "notice",
    title: String(row.title || ""),
    content: row.content != null ? String(row.content) : undefined,
    noticeType: normalizeNoticeType(row.noticeType),
    priority: normalizeNoticePriority(row.priority),
    pinned: asBool(row.isPinned),
    publisherName: row.publisherName ? String(row.publisherName) : undefined,
    publisherAvatar: row.publisherAvatar ? String(row.publisherAvatar) : undefined,
    read: asBool(row.read),
    at: String(row.publishAt || row.createdAt || ""),
    raw: row,
  };
}

function mapNotification(row: ResourceRecord): InboxItem {
  return {
    id: Number(row.id),
    kind: "notification",
    title: String(row.title || ""),
    summary: richTextToPlainText(row.content),
    content: row.content != null ? String(row.content) : undefined,
    channel: String(row.channel || ""),
    read: asBool(row.read),
    at: String(row.createdAt || ""),
    raw: row,
  };
}

function mergeById(items: InboxItem[], next: InboxItem) {
  return [next, ...items.filter((row) => !(row.kind === next.kind && row.id === next.id))];
}

function deriveAlerts(items: InboxItem[]) {
  const marqueeItems = items
    .filter(
      (item) =>
        item.kind === "notice" &&
        !item.read &&
        normalizeNoticePriority(item.priority) === "urgent",
    )
    .sort((a, b) => {
      const pinnedDelta = Number(!!b.pinned) - Number(!!a.pinned);
      if (pinnedDelta !== 0) return pinnedDelta;
      const newestFirst = String(b.at).localeCompare(String(a.at));
      // Pinned: newest first, so a fresh pin takes the stage at once.
      // The rest: oldest first, so a new notice waits its turn at the back.
      return a.pinned ? newestFirst : -newestFirst;
    });
  return { marqueeItems };
}

function notifyDesktopIfNeeded(item: InboxItem) {
  if (item.kind !== "notice" || item.read) return;
  const priority = normalizeNoticePriority(item.priority);
  if (priority !== "important" && priority !== "urgent") return;
  const key = `${item.kind}:${item.id}`;
  if (desktopNotified.has(key)) return;
  desktopNotified.add(key);
  showDesktopNotify({
    title: item.title,
    body: item.summary || richTextToPlainText(item.content) || "",
    tag: key,
  });
}

function wsUrl(token: string) {
  const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
  return `${proto}//${window.location.host}/api/ws?token=${encodeURIComponent(token)}`;
}

function clearTimers() {
  if (reconnectTimer != null) {
    window.clearTimeout(reconnectTimer);
    reconnectTimer = null;
  }
  if (pollTimer != null) {
    window.clearInterval(pollTimer);
    pollTimer = null;
  }
}

export const useMessagesStore = create<MessagesState>((set, get) => ({
  connected: false,
  items: [],
  unread: EMPTY_UNREAD,
  marqueeItems: [],
  inboxOpen: false,
  inboxTab: "notification",
  openInbox: () => {
    const { unread } = get();
    // Land on the tab that actually has unread items; when both (or neither)
    // have unread, prefer the first tab.
    const tab: InboxTab =
      unread.notifications > 0 || unread.notices === 0 ? "notification" : "announcement";
    set({ inboxOpen: true, inboxTab: tab });
  },
  closeInbox: () => set({ inboxOpen: false }),
  setInboxTab: (tab) => set({ inboxTab: tab }),
  applyUnread: (counts) =>
    set((state) => {
      const next = {
        notices: counts.notices ?? state.unread.notices,
        notifications: counts.notifications ?? state.unread.notifications,
        total: 0,
      };
      next.total =
        counts.total ??
        next.notices + next.notifications;
      return { unread: next };
    }),
  bumpUnreadNotice: () =>
    set((state) => ({
      unread: {
        notices: state.unread.notices + 1,
        notifications: state.unread.notifications,
        total: state.unread.total + 1,
      },
    })),
  prepend: (item, opts) => {
    if (opts?.desktopNotify) notifyDesktopIfNeeded(item);
    set((state) => {
      const items = mergeById(state.items, item).slice(0, 30);
      return { items, ...deriveAlerts(items) };
    });
  },
  dismissMarquee: (id) =>
    set((state) => ({
      marqueeItems: state.marqueeItems.filter((item) => item.id !== id),
    })),
  removeNotice: (id) => {
    desktopNotified.delete(`notice:${id}`);
    set((state) => {
      const items = state.items.filter(
        (row) => !(row.kind === "notice" && row.id === id),
      );
      return {
        items,
        ...deriveAlerts(items),
      };
    });
  },
  refresh: async () => {
    const [notices, notifications] = await Promise.all([
      listMyNoticesApi({ page: 1, pageSize: 20 }),
      listMyNotificationsApi({ page: 1, pageSize: 10 }),
    ]);
    const noticeItems = (notices.items || []).map(mapNotice);
    const notificationItems = (notifications.items || []).map(mapNotification);
    const merged = [...noticeItems, ...notificationItems].sort((a, b) =>
      String(b.at).localeCompare(String(a.at)),
    );
    set({
      items: merged.slice(0, 20),
      ...deriveAlerts(merged),
    });
    const [noticeUnread, notificationUnread] = await Promise.all([
      listMyNoticesApi({ page: 1, pageSize: 1, unreadOnly: true }),
      listMyNotificationsApi({ page: 1, pageSize: 1, unreadOnly: true }),
    ]);
    const noticesCount = Number(noticeUnread.total || 0);
    const notificationsCount = Number(notificationUnread.total || 0);
    set({
      unread: {
        notices: noticesCount,
        notifications: notificationsCount,
        total: noticesCount + notificationsCount,
      },
    });
  },
  markRead: async (item) => {
    if (item.kind === "notice") await markNoticeReadApi(item.id);
    else await markNotificationReadApi(item.id);
    set((state) => {
      const items = state.items.map((row) =>
        row.kind === item.kind && row.id === item.id ? { ...row, read: true } : row,
      );
      return {
        items,
        ...deriveAlerts(items),
      };
    });
    await get().refresh();
  },
  startRealtime: () => {
    if (started) return;
    started = true;
    void ensureDesktopNotifyPermission();
    const connect = () => {
      const token = useAccessStore.getState().accessToken;
      if (!token) return;
      if (reconnectTimer != null) {
        window.clearTimeout(reconnectTimer);
        reconnectTimer = null;
      }
      closeSocket(socket);
      const generation = ++socketGeneration;
      const currentSocket = new WebSocket(wsUrl(token));
      socket = currentSocket;
      currentSocket.onopen = () => {
        if (socket !== currentSocket || generation !== socketGeneration) return;
        reconnectAttempt = 0;
        if (pollTimer != null) {
          window.clearInterval(pollTimer);
          pollTimer = null;
        }
        set({ connected: true });
        void get().refresh();
      };
      currentSocket.onclose = (event) => {
        if (socket !== currentSocket || generation !== socketGeneration) return;
        socket = null;
        set({ connected: false });
        if (event?.code === WS_CLOSE_ACCESS_REVOKED) {
          // Realtime access was revoked; reconnecting would fail with 403.
          started = false;
          clearTimers();
          window.dispatchEvent(new CustomEvent('admin:login-expired', { detail: 'redirect' }));
          return;
        }
        if (!started) return;
        if (reconnectAttempt >= MAX_RECONNECT_ATTEMPTS) return;
        const delay = Math.min(30_000, 1000 * 2 ** reconnectAttempt);
        reconnectAttempt += 1;
        reconnectTimer = window.setTimeout(connect, delay);
        if (!pollTimer) {
          pollTimer = window.setInterval(() => {
            void get().refresh();
          }, 15_000);
        }
      };
      currentSocket.onerror = () => {
        if (socket === currentSocket && generation === socketGeneration) {
          currentSocket.close();
        }
      };
      currentSocket.onmessage = (event) => {
        if (socket !== currentSocket || generation !== socketGeneration) return;
        try {
          const message = JSON.parse(String(event.data)) as {
            type?: string;
            data?: Record<string, unknown>;
          };
          if (message.type === "unread" && message.data) {
            get().applyUnread({
              notices: Number(message.data.notices || 0),
              notifications: Number(message.data.notifications || 0),
              total: Number(message.data.total || 0),
            });
            return;
          }
          if (message.type === "notice_revoked" && message.data) {
            get().removeNotice(Number(message.data.id));
            void get().refresh();
            return;
          }
          if (message.type === "notice" && message.data) {
            get().prepend(
              mapNotice({
                id: Number(message.data.id),
                title: String(message.data.title || ""),
                content: String(message.data.content || ""),
                noticeType: String(message.data.noticeType || ""),
                priority: String(message.data.priority || "normal"),
                isPinned: message.data.isPinned === true,
                publisherName: message.data.publisherName,
                publisherAvatar: message.data.publisherAvatar,
                publishAt: String(message.data.publishAt || new Date().toISOString()),
                read: false,
              }),
              { desktopNotify: true },
            );
            // The backend no longer pushes per-user unread counts for
            // notices; bump the badge locally and let connect/focus
            // refresh reconcile exact numbers.
            get().bumpUnreadNotice();
            return;
          }
          if (message.type === "notification" && message.data) {
            get().prepend(mapNotification(message.data as ResourceRecord));
            void get().refresh();
          }
        } catch {
          /* ignore malformed frames */
        }
      };
    };
    connect();
    void get().refresh();
  },
  stopRealtime: () => {
    started = false;
    socketGeneration += 1;
    clearTimers();
    reconnectAttempt = 0;
    desktopNotified.clear();
    const previousSocket = socket;
    socket = null;
    closeSocket(previousSocket);
    set({
      connected: false,
      items: [],
      unread: EMPTY_UNREAD,
      marqueeItems: [],
      inboxOpen: false,
    });
  },
}));
