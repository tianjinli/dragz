/**
 * Cross-tab auth sync over BroadcastChannel.
 *
 * The access token deliberately stays out of localStorage (an XSS would read it
 * back), so tabs can no longer pick it up from persisted state. Two things still
 * need to travel between tabs:
 *
 *  - the token itself, so a newly opened tab does not have to call
 *    /auth/refresh. That endpoint rotates the refresh cookie strictly and
 *    revokes the whole family on reuse, so two tabs refreshing at once would
 *    log each other out.
 *  - logout, so signing out in one tab ends the others.
 *
 * Adoption never re-broadcasts: otherwise two tabs would ping-pong the same
 * token forever.
 */
import { storageKey } from '@/stores/storage';

export type AuthSyncMessage =
  | { type: 'token'; token: string }
  | { type: 'logout' }
  /** Menus / permission codes / plugin enablement changed on the server. */
  | { type: 'access-changed' }
  | { type: 'token-request'; id: string }
  | { type: 'token-reply'; id: string; token: string | null };

const CHANNEL_NAME = 'dragz-admin:auth';
/** How long a fresh tab waits for an older tab to hand over its token. */
const PEER_TOKEN_TIMEOUT_MS = 200;

let channel: BroadcastChannel | null | undefined;

function getChannel(): BroadcastChannel | null {
  if (channel !== undefined) return channel;
  channel = typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel(CHANNEL_NAME);
  return channel;
}

export function postAuthMessage(message: AuthSyncMessage) {
  getChannel()?.postMessage(message);
}

export function subscribeAuthMessages(handler: (message: AuthSyncMessage) => void): () => void {
  const active = getChannel();
  if (!active) return () => undefined;
  const listener = (event: MessageEvent) => handler(event.data as AuthSyncMessage);
  active.addEventListener('message', listener);
  return () => active.removeEventListener('message', listener);
}

/**
 * A peer tab may hold a token that has already expired (it has not made a
 * request recently, so nothing triggered its own refresh). Adopting such a
 * token sends the caller straight back into a 401 loop — the "缺少访问令牌"
 * toast on an open tab, or a failed bootstrap that bounces a fresh tab to the
 * login page. Check the JWT `exp` before letting a token travel between tabs.
 * `skew` refuses tokens that are about to expire so the recipient gets a
 * usable lifetime rather than one that dies mid-request.
 */
export function isFreshAccessToken(token: string | null | undefined, skewMs = 5_000): token is string {
  if (!token) return false;
  const parts = token.split('.');
  if (parts.length !== 3) return false;
  try {
    const base64 = parts[1].replace(/-/g, '+').replace(/_/g, '/');
    const padded = base64.padEnd(Math.ceil(base64.length / 4) * 4, '=');
    const payload = JSON.parse(atob(padded)) as { exp?: unknown };
    if (typeof payload.exp !== 'number') return false;
    return payload.exp * 1000 > Date.now() + skewMs;
  } catch {
    return false;
  }
}

/**
 * Ask the other tabs for their current access token; null when none answers
 * or the only answers are stale. Besides the targeted reply, a refresh that
 * just completed in another tab is broadcast as a `token` message — accepting
 * it here wakes waiters immediately instead of letting them run their own
 * refresh on an already-rotated cookie (which trips reuse detection).
 */
export function requestPeerToken(timeoutMs = PEER_TOKEN_TIMEOUT_MS): Promise<string | null> {
  if (!getChannel()) return Promise.resolve(null);
  const id = `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
  return new Promise((resolve) => {
    const finish = (token: string | null) => {
      window.clearTimeout(timer);
      unsubscribe();
      resolve(isFreshAccessToken(token) ? token : null);
    };
    const timer = window.setTimeout(() => finish(null), timeoutMs);
    const unsubscribe = subscribeAuthMessages((message) => {
      if (message.type === 'token-reply' && message.id === id) finish(message.token);
      else if (message.type === 'token') finish(message.token);
    });
    postAuthMessage({ type: 'token-request', id });
  });
}

/** Answer token requests from tabs that are bootstrapping right now. */
export function answerTokenRequests(readToken: () => string | null): () => void {
  return subscribeAuthMessages((message) => {
    if (message.type !== 'token-request') return;
    const token = readToken();
    postAuthMessage({ type: 'token-reply', id: message.id, token: isFreshAccessToken(token) ? token : null });
  });
}

/**
 * The backend rotates the refresh cookie strictly: presenting a rotated token
 * again revokes the whole family (40103). Two tabs cold-starting at the same
 * time would therefore log each other out. A short-lived localStorage lock
 * serializes the refresh so only one tab calls /auth/refresh; the others wait
 * for its token over BroadcastChannel.
 */
const REFRESH_LOCK_TTL_MS = 5_000;
const REFRESH_WAIT_ATTEMPTS = 12;
const REFRESH_WAIT_STEP_MS = 120;

function sleep(ms: number) {
  return new Promise((resolve) => window.setTimeout(resolve, ms));
}

function randomId() {
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

function lockKey() {
  return `${storageKey('refresh-lock')}`;
}

function readRefreshLock(): { id: string; at: number } | null {
  try {
    const raw = localStorage.getItem(lockKey());
    if (!raw) return null;
    const parsed = JSON.parse(raw) as { id?: unknown; at?: unknown };
    if (typeof parsed.id !== 'string' || typeof parsed.at !== 'number') return null;
    return { id: parsed.id, at: parsed.at };
  } catch {
    return null;
  }
}

export interface AcquiredToken {
  token: string;
  /** True when another tab produced it, so the caller must not re-broadcast. */
  fromPeer: boolean;
}

/**
 * Get an access token with at most one /auth/refresh across all tabs.
 * `refresh` performs the actual call and returns the new token.
 */
export async function acquireAccessToken(refresh: () => Promise<string>): Promise<AcquiredToken> {
  const existing = await requestPeerToken();
  if (existing) return { token: existing, fromPeer: true };

  const id = randomId();
  for (let attempt = 0; attempt < REFRESH_WAIT_ATTEMPTS; attempt += 1) {
    const lock = readRefreshLock();
    const now = Date.now();
    if (!lock || now - lock.at > REFRESH_LOCK_TTL_MS) {
      localStorage.setItem(lockKey(), JSON.stringify({ id, at: now }));
      // Re-read to confirm this tab won the write race.
      if (readRefreshLock()?.id === id) {
        try {
          return { token: await refresh(), fromPeer: false };
        } finally {
          if (readRefreshLock()?.id === id) localStorage.removeItem(lockKey());
        }
      }
    }
    // Another tab is refreshing: wait for the token it will broadcast.
    const peerToken = await requestPeerToken(REFRESH_WAIT_STEP_MS * 2);
    if (peerToken) return { token: peerToken, fromPeer: true };
    await sleep(REFRESH_WAIT_STEP_MS);
  }
  // Lock holder vanished without producing a token; do it ourselves.
  return { token: await refresh(), fromPeer: false };
}
