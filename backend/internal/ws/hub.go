// Package ws delivers realtime events to connected admin clients.
// Each process keeps the sockets it upgraded. Push writes those sockets and
// publishes the same payload on Redis so other processes can deliver it.
// A subscriber drops envelopes it published itself, because Push already
// delivered them locally.
package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"
)

const (
	redisChannel = "dragz:ws"
	// scopeTenant marks an envelope as a tenant-wide broadcast, so delivery
	// costs O(connected sockets) instead of carrying an audience id list.
	scopeTenant = "tenant"
	// scopeKick closes the named users' sockets inside one tenant. Payload is
	// empty: the envelope itself is the instruction, not a client event.
	scopeKick = "kick"
	// scopeKickAll closes the named users' sockets in every tenant. Used when
	// the account itself is logged out or deleted globally.
	scopeKickAll = "kick-all"
	// scopeKickTenant closes every socket of one tenant. Used when the tenant is
	// disabled so its members stop receiving realtime events immediately.
	scopeKickTenant = "kick-tenant"
	// closeAccessRevoked is the application close code sent before a kick. The
	// client must stop reconnecting: a new handshake would be rejected anyway.
	closeAccessRevoked = 4403
	writeWait          = 5 * time.Second
	pongWait           = 60 * time.Second
	pingPeriod         = 30 * time.Second
	// maxPeersPerUser bounds the sockets one account holds on one process. The
	// admin UI keeps one socket per tab, so eight leaves room for a handful of
	// tabs plus a reconnect overlapping its predecessor, while stopping a
	// client that opens sockets in a loop.
	maxPeersPerUser = 8
	// maxPeersTotal bounds the whole process. Every socket costs a goroutine
	// and two map entries; without a ceiling a handshake flood from valid
	// accounts would grow the process until the OOM killer ends it.
	maxPeersTotal = 4000
)

// envelope is the Redis message. Payload is the event already encoded for the socket.
// TenantID scopes the fan-out: a socket belongs to exactly one tenant and must
// never receive another tenant's event, even when the user id matches.
// Scope "tenant" broadcasts Payload to every socket of TenantID; an empty
// scope keeps the legacy per-user fan-out over UserIDs.
type envelope struct {
	Origin   string          `json:"origin"`
	TenantID uint64          `json:"tenantId"`
	Scope    string          `json:"scope,omitempty"`
	UserIDs  []uint64        `json:"userIds,omitempty"`
	Payload  json.RawMessage `json:"payload"`
}

type publisher interface {
	Publish(ctx context.Context, channel string, payload []byte) error
}

type redisPublisher struct {
	client *redis.Client
}

func (p redisPublisher) Publish(ctx context.Context, channel string, payload []byte) error {
	return p.client.Publish(ctx, channel, payload).Err()
}

// peer is one upgraded socket. gorilla allows one concurrent reader and one
// concurrent writer, so every write takes mu.
// tenantID is the tenant the socket authenticated into; it is fixed for the
// lifetime of the connection and gates every delivery.
type peer struct {
	userID   uint64
	tenantID uint64
	conn     *websocket.Conn
	mu       sync.Mutex
	// removed is guarded by Hub.mu and makes remove idempotent: a delivery
	// error, a kick and the deferred cleanup in handleHTTP can all reach the
	// same peer, and the connection counter must only drop once.
	removed bool
}

func (p *peer) write(messageType int, data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	_ = p.conn.SetWriteDeadline(time.Now().Add(writeWait))
	return p.conn.WriteMessage(messageType, data)
}

// Hub is the process-local socket table plus the Redis fan-out.
type Hub struct {
	origin string
	client *redis.Client
	remote publisher

	mu       sync.RWMutex
	conns    map[uint64]map[*peer]struct{}
	byTenant map[uint64]map[*peer]struct{}
	peers    int
	closed   bool

	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once
}

// upgrader accepts any Origin. The socket is authenticated with the access
// token before Upgrade, and the admin UI is served from a different origin
// than the API in development.
var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(*http.Request) bool { return true },
}

// NewHub connects to Redis at addr and starts the subscriber.
// password may be empty. Host is a go-redis address such as "127.0.0.1:6379".
func NewHub(addr, password string) (*Hub, error) {
	if addr == "" {
		return nil, fmt.Errorf("redis address is empty")
	}
	client := redis.NewClient(&redis.Options{Addr: addr, Password: password})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	err := client.Ping(ctx).Err()
	cancel()
	if err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("ping redis: %w", err)
	}
	h := newHub(client)
	h.remote = redisPublisher{client: client}
	go h.run()
	return h, nil
}

func newHub(client *redis.Client) *Hub {
	ctx, cancel := context.WithCancel(context.Background())
	return &Hub{
		origin:   uuid.NewString(),
		client:   client,
		conns:    map[uint64]map[*peer]struct{}{},
		byTenant: map[uint64]map[*peer]struct{}{},
		ctx:      ctx,
		cancel:   cancel,
	}
}

// Push delivers payload to every local socket of userIDs inside tenantID and
// publishes the same event for other processes. A nil hub, a zero tenant, or an
// empty audience is a no-op: a realtime event without a tenant would be a
// cross-tenant broadcast, so it is refused rather than guessed.
func (h *Hub) Push(tenantID uint64, userIDs []uint64, payload any) error {
	if h == nil || tenantID == 0 {
		return nil
	}
	ids := uniqueUserIDs(userIDs)
	if len(ids) == 0 {
		return nil
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	h.deliver(tenantID, ids, raw)
	body, err := json.Marshal(envelope{Origin: h.origin, TenantID: tenantID, UserIDs: ids, Payload: raw})
	if err != nil {
		return err
	}
	if h.remote == nil {
		return nil
	}
	if err := h.remote.Publish(context.Background(), redisChannel, body); err != nil {
		return fmt.Errorf("publish ws event: %w", err)
	}
	return nil
}

// PushTenant broadcasts payload to every local socket inside tenantID and
// publishes a scope=tenant envelope, which carries no user ids at all. Use it
// for audience-wide events (target_type='all' notices) so delivery stays
// O(connected sockets) instead of O(users).
func (h *Hub) PushTenant(tenantID uint64, payload any) error {
	if h == nil || tenantID == 0 {
		return nil
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	h.deliverTenant(tenantID, raw)
	body, err := json.Marshal(envelope{Origin: h.origin, TenantID: tenantID, Scope: scopeTenant, Payload: raw})
	if err != nil {
		return err
	}
	if h.remote == nil {
		return nil
	}
	if err := h.remote.Publish(context.Background(), redisChannel, body); err != nil {
		return fmt.Errorf("publish ws event: %w", err)
	}
	return nil
}

// KickUser closes every socket userID holds inside tenantID on this process and
// publishes a kick envelope so other processes close theirs. Losing membership
// must take effect immediately instead of waiting for the access token to
// expire: a removed member must not keep receiving tenant broadcasts.
func (h *Hub) KickUser(tenantID, userID uint64) error {
	if h == nil || tenantID == 0 || userID == 0 {
		return nil
	}
	return h.kick(tenantID, []uint64{userID}, scopeKick)
}

// KickUserEverywhere is KickUser without the tenant boundary. Use it when the
// account is logged out or deleted globally; tenant-scoped removals must call
// KickUser so memberships in other tenants keep their sockets.
func (h *Hub) KickUserEverywhere(userID uint64) error {
	if h == nil || userID == 0 {
		return nil
	}
	return h.kick(0, []uint64{userID}, scopeKickAll)
}

func (h *Hub) kick(tenantID uint64, userIDs []uint64, scope string) error {
	ids := uniqueUserIDs(userIDs)
	if len(ids) == 0 {
		return nil
	}
	h.drop(tenantID, ids)
	if h.remote == nil {
		return nil
	}
	body, err := json.Marshal(envelope{
		Origin: h.origin, TenantID: tenantID, Scope: scope, UserIDs: ids,
	})
	if err != nil {
		return err
	}
	if err := h.remote.Publish(context.Background(), redisChannel, body); err != nil {
		return fmt.Errorf("publish ws kick: %w", err)
	}
	return nil
}

// drop closes the local sockets of userIDs, optionally limited to one tenant
// (tenantID 0 means every tenant).
func (h *Hub) drop(tenantID uint64, userIDs []uint64) {
	h.mu.RLock()
	targets := make([]*peer, 0, len(userIDs))
	for _, id := range userIDs {
		for p := range h.conns[id] {
			if tenantID == 0 || p.tenantID == tenantID {
				targets = append(targets, p)
			}
		}
	}
	h.mu.RUnlock()
	h.closePeers(targets)
}

// KickTenant closes every socket of tenantID on this process and broadcasts the
// same command. Disabling a tenant must cut realtime delivery at once.
func (h *Hub) KickTenant(tenantID uint64) error {
	if h == nil || tenantID == 0 {
		return nil
	}
	h.dropTenant(tenantID)
	if h.remote == nil {
		return nil
	}
	body, err := json.Marshal(envelope{Origin: h.origin, TenantID: tenantID, Scope: scopeKickTenant})
	if err != nil {
		return err
	}
	if err := h.remote.Publish(context.Background(), redisChannel, body); err != nil {
		return fmt.Errorf("publish ws tenant kick: %w", err)
	}
	return nil
}

func (h *Hub) dropTenant(tenantID uint64) {
	h.mu.RLock()
	targets := make([]*peer, 0, len(h.byTenant[tenantID]))
	for p := range h.byTenant[tenantID] {
		targets = append(targets, p)
	}
	h.mu.RUnlock()
	h.closePeers(targets)
}

func (h *Hub) closePeers(targets []*peer) {
	for _, p := range targets {
		_ = p.write(websocket.CloseMessage, websocket.FormatCloseMessage(closeAccessRevoked, "access revoked"))
		h.remove(p)
		_ = p.conn.Close()
	}
}

// HandleHTTP upgrades the request and keeps the socket until it closes.
// userID is the authenticated principal and tenantID is the tenant the token is
// scoped to; the caller has already checked both.
func (h *Hub) HandleHTTP(w http.ResponseWriter, r *http.Request, tenantID, userID uint64) {
	h.handleHTTP(w, r, tenantID, userID, nil)
}

// HandleHTTPChecked is HandleHTTP with a second membership check after the
// socket is registered. A kick broadcast that lands between the caller's check
// and h.add would miss the socket; re-checking closes that window.
func (h *Hub) HandleHTTPChecked(w http.ResponseWriter, r *http.Request, tenantID, userID uint64, stillAllowed func() bool) {
	h.handleHTTP(w, r, tenantID, userID, stillAllowed)
}

func (h *Hub) handleHTTP(w http.ResponseWriter, r *http.Request, tenantID, userID uint64, stillAllowed func() bool) {
	if h == nil || userID == 0 || tenantID == 0 {
		http.Error(w, "realtime channel unavailable", http.StatusServiceUnavailable)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		logx.Errorf("ws upgrade: %v", err)
		return
	}
	p := &peer{userID: userID, tenantID: tenantID, conn: conn}
	if !h.add(p) {
		// Over budget: tell the client to back off instead of dropping the
		// socket silently, so the UI can show "try again" rather than a
		// mysterious disconnect loop.
		_ = p.write(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseTryAgainLater, "too many connections"))
		_ = conn.Close()
		return
	}
	defer h.remove(p)
	defer conn.Close()

	if stillAllowed != nil && !stillAllowed() {
		_ = p.write(websocket.CloseMessage, websocket.FormatCloseMessage(closeAccessRevoked, "access revoked"))
		return
	}

	done := make(chan struct{})
	defer close(done)
	go h.ping(p, done)

	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	conn.SetReadLimit(1 << 16)
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

// Close stops the subscriber and drops every local socket.
func (h *Hub) Close() {
	if h == nil {
		return
	}
	h.once.Do(func() {
		h.cancel()
		h.mu.Lock()
		h.closed = true
		for _, set := range h.conns {
			for p := range set {
				p.removed = true
				_ = p.conn.Close()
			}
		}
		h.conns = map[uint64]map[*peer]struct{}{}
		h.byTenant = map[uint64]map[*peer]struct{}{}
		h.peers = 0
		client := h.client
		h.mu.Unlock()
		if client != nil {
			_ = client.Close()
		}
	})
}

func (h *Hub) ping(p *peer, done <-chan struct{}) {
	ticker := time.NewTicker(pingPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-h.ctx.Done():
			return
		case <-ticker.C:
			if err := p.write(websocket.PingMessage, nil); err != nil {
				_ = p.conn.Close()
				return
			}
		}
	}
}

func (h *Hub) run() {
	for h.ctx.Err() == nil {
		if !h.consume() {
			return
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-h.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (h *Hub) consume() bool {
	pubsub := h.client.Subscribe(h.ctx, redisChannel)
	defer pubsub.Close()
	ch := pubsub.Channel()
	for {
		select {
		case <-h.ctx.Done():
			return false
		case msg, ok := <-ch:
			if !ok {
				return true
			}
			h.acceptRaw(msg.Payload)
		}
	}
}

func (h *Hub) acceptRaw(payload string) {
	var env envelope
	if err := json.Unmarshal([]byte(payload), &env); err != nil {
		return
	}
	h.accept(env)
}

func (h *Hub) accept(env envelope) {
	if env.Origin == h.origin {
		return
	}
	switch env.Scope {
	case scopeKick:
		h.drop(env.TenantID, uniqueUserIDs(env.UserIDs))
		return
	case scopeKickAll:
		// Tenant 0 is deliberately accepted here: a global logout is not a
		// cross-tenant event leak, it carries no payload at all.
		h.drop(0, uniqueUserIDs(env.UserIDs))
		return
	case scopeKickTenant:
		if env.TenantID != 0 {
			h.dropTenant(env.TenantID)
		}
		return
	}
	if env.TenantID == 0 || len(env.Payload) == 0 {
		return
	}
	if env.Scope == scopeTenant {
		h.deliverTenant(env.TenantID, env.Payload)
		return
	}
	if len(env.UserIDs) == 0 {
		return
	}
	h.deliver(env.TenantID, env.UserIDs, env.Payload)
}

func (h *Hub) deliverTenant(tenantID uint64, payload []byte) {
	h.mu.RLock()
	targets := make([]*peer, 0, len(h.byTenant[tenantID]))
	for p := range h.byTenant[tenantID] {
		targets = append(targets, p)
	}
	h.mu.RUnlock()
	for _, p := range targets {
		if err := p.write(websocket.TextMessage, payload); err != nil {
			h.remove(p)
			_ = p.conn.Close()
		}
	}
}

func (h *Hub) deliver(tenantID uint64, userIDs []uint64, payload []byte) {
	h.mu.RLock()
	targets := make([]*peer, 0, len(userIDs))
	for _, id := range userIDs {
		for p := range h.conns[id] {
			if p.tenantID == tenantID {
				targets = append(targets, p)
			}
		}
	}
	h.mu.RUnlock()
	for _, p := range targets {
		if err := p.write(websocket.TextMessage, payload); err != nil {
			h.remove(p)
			_ = p.conn.Close()
		}
	}
}

func (h *Hub) add(p *peer) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	if h.peers >= maxPeersTotal || len(h.conns[p.userID]) >= maxPeersPerUser {
		return false
	}
	set := h.conns[p.userID]
	if set == nil {
		set = map[*peer]struct{}{}
		h.conns[p.userID] = set
	}
	set[p] = struct{}{}
	tenants := h.byTenant[p.tenantID]
	if tenants == nil {
		tenants = map[*peer]struct{}{}
		h.byTenant[p.tenantID] = tenants
	}
	tenants[p] = struct{}{}
	h.peers++
	return true
}

// remove drops the peer from both indexes. It is safe to call more than once:
// the first caller wins and the connection counter only drops once.
func (h *Hub) remove(p *peer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if p.removed {
		return
	}
	p.removed = true
	set := h.conns[p.userID]
	delete(set, p)
	if len(set) == 0 {
		delete(h.conns, p.userID)
	}
	tenants := h.byTenant[p.tenantID]
	delete(tenants, p)
	if len(tenants) == 0 {
		delete(h.byTenant, p.tenantID)
	}
	if h.peers > 0 {
		h.peers--
	}
}

func uniqueUserIDs(ids []uint64) []uint64 {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[uint64]struct{}, len(ids))
	out := make([]uint64, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
