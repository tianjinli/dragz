package ws

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

type recordingPublisher struct {
	mu     sync.Mutex
	bodies [][]byte
}

func (p *recordingPublisher) Publish(_ context.Context, _ string, payload []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bodies = append(p.bodies, append([]byte(nil), payload...))
	return nil
}

func TestHubPushDeliversLocallyAndSkipsOwnOrigin(t *testing.T) {
	hub := newHub(nil)
	published := &recordingPublisher{}
	hub.remote = published
	defer hub.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.HandleHTTP(w, r, 1, 7)
	}))
	defer server.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	incoming := make(chan []byte, 4)
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			incoming <- msg
		}
	}()

	payload := map[string]any{"type": "notice", "id": float64(3)}
	// Another tenant addressing the same user id must not reach this socket.
	if err := hub.Push(2, []uint64{7}, payload); err != nil {
		t.Fatalf("Push other tenant: %v", err)
	}
	expectQuiet(t, incoming)
	if err := hub.Push(1, []uint64{7, 7, 0}, payload); err != nil {
		t.Fatalf("Push: %v", err)
	}
	want, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	got := readOne(t, incoming)
	if string(got) != string(want) {
		t.Fatalf("socket message = %s, want %s", got, want)
	}

	published.mu.Lock()
	if len(published.bodies) != 2 {
		published.mu.Unlock()
		t.Fatalf("published %d envelopes, want 2", len(published.bodies))
	}
	raw := append([]byte(nil), published.bodies[len(published.bodies)-1]...)
	published.mu.Unlock()

	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("envelope: %v", err)
	}
	if env.Origin != hub.origin {
		t.Fatalf("origin = %q, want %q", env.Origin, hub.origin)
	}
	if env.TenantID != 1 {
		t.Fatalf("tenantId = %d, want 1", env.TenantID)
	}
	if len(env.UserIDs) != 1 || env.UserIDs[0] != 7 {
		t.Fatalf("userIds = %v, want [7]", env.UserIDs)
	}

	hub.accept(env)
	expectQuiet(t, incoming)

	env.Origin = "other-process"
	hub.accept(env)
	got = readOne(t, incoming)
	if string(got) != string(want) {
		t.Fatalf("foreign envelope = %s, want %s", got, want)
	}

	conn.Close()
	select {
	case <-readDone:
	case <-time.After(2 * time.Second):
		t.Fatal("reader did not exit")
	}
}

func TestHubPushTenantBroadcastsWithoutUserIDs(t *testing.T) {
	hub := newHub(nil)
	published := &recordingPublisher{}
	hub.remote = published
	defer hub.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.HandleHTTP(w, r, 1, 7)
	}))
	defer server.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	incoming := make(chan []byte, 4)
	go func() {
		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				return
			}
			incoming <- msg
		}
	}()

	payload := map[string]any{"type": "notice", "data": map[string]any{"id": float64(3)}}
	want, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}
	// Other tenants must not receive this broadcast.
	if err := hub.PushTenant(2, payload); err != nil {
		t.Fatalf("PushTenant other tenant: %v", err)
	}
	expectQuiet(t, incoming)
	if err := hub.PushTenant(1, payload); err != nil {
		t.Fatalf("PushTenant: %v", err)
	}
	got := readOne(t, incoming)
	if string(got) != string(want) {
		t.Fatalf("socket message = %s, want %s", got, want)
	}

	published.mu.Lock()
	if len(published.bodies) != 2 {
		published.mu.Unlock()
		t.Fatalf("published %d envelopes, want 2", len(published.bodies))
	}
	raw := append([]byte(nil), published.bodies[len(published.bodies)-1]...)
	published.mu.Unlock()

	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("envelope: %v", err)
	}
	if env.Scope != scopeTenant {
		t.Fatalf("scope = %q, want %q", env.Scope, scopeTenant)
	}
	if len(env.UserIDs) != 0 {
		t.Fatalf("userIds = %v, want empty", env.UserIDs)
	}

	// Own origin is dropped even for broadcasts.
	hub.accept(env)
	expectQuiet(t, incoming)

	env.Origin = "other-process"
	hub.accept(env)
	got = readOne(t, incoming)
	if string(got) != string(want) {
		t.Fatalf("foreign broadcast envelope = %s, want %s", got, want)
	}
}

// KickUser closes the local socket of the removed member, leaves other tenants
// alone, and publishes a kick envelope so every process drops its own sockets.
func TestHubKickUserClosesTenantSocketAndBroadcasts(t *testing.T) {
	hub := newHub(nil)
	published := &recordingPublisher{}
	hub.remote = published
	defer hub.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.HandleHTTP(w, r, 1, 7)
	}))
	defer server.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	// A kick scoped to another tenant must not close this socket.
	if err := hub.KickUser(2, 7); err != nil {
		t.Fatalf("KickUser other tenant: %v", err)
	}
	if err := hub.Push(1, []uint64{7}, map[string]any{"type": "ping"}); err != nil {
		t.Fatalf("Push: %v", err)
	}
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("socket closed by another tenant's kick: %v", err)
	}

	if err := hub.KickUser(1, 7); err != nil {
		t.Fatalf("KickUser: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("socket stayed open after KickUser")
	}

	published.mu.Lock()
	raw := append([]byte(nil), published.bodies[len(published.bodies)-1]...)
	published.mu.Unlock()
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("envelope: %v", err)
	}
	if env.Scope != scopeKick || env.TenantID != 1 {
		t.Fatalf("envelope = %+v, want scope=%q tenant=1", env, scopeKick)
	}
	if len(env.UserIDs) != 1 || env.UserIDs[0] != 7 {
		t.Fatalf("userIds = %v, want [7]", env.UserIDs)
	}
}

// A global logout publishes scope=kick-all with no tenant, so sockets for the
// same account in every tenant close.
func TestHubKickUserEverywhereClosesAllTenants(t *testing.T) {
	hub := newHub(nil)
	published := &recordingPublisher{}
	hub.remote = published
	defer hub.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.HandleHTTP(w, r, 9, 7)
	}))
	defer server.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	if err := hub.KickUserEverywhere(7); err != nil {
		t.Fatalf("KickUserEverywhere: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("socket stayed open after KickUserEverywhere")
	}

	published.mu.Lock()
	raw := append([]byte(nil), published.bodies[len(published.bodies)-1]...)
	published.mu.Unlock()
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("envelope: %v", err)
	}
	if env.Scope != scopeKickAll || env.TenantID != 0 {
		t.Fatalf("envelope = %+v, want scope=%q tenant=0", env, scopeKickAll)
	}
}

// Disabling a tenant closes every socket of that tenant and publishes the
// tenant kick scope so other processes do the same.
func TestHubKickTenantClosesSocketsAndBroadcasts(t *testing.T) {
	hub := newHub(nil)
	published := &recordingPublisher{}
	hub.remote = published
	defer hub.Close()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.HandleHTTP(w, r, 5, 7)
	}))
	defer server.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	if err := hub.KickTenant(5); err != nil {
		t.Fatalf("KickTenant: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("socket stayed open after KickTenant")
	}

	published.mu.Lock()
	raw := append([]byte(nil), published.bodies[len(published.bodies)-1]...)
	published.mu.Unlock()
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("envelope: %v", err)
	}
	if env.Scope != scopeKickTenant || env.TenantID != 5 {
		t.Fatalf("envelope = %+v, want scope=%q tenant=5", env, scopeKickTenant)
	}
}

func readOne(t *testing.T, incoming <-chan []byte) []byte {
	t.Helper()
	select {
	case msg, ok := <-incoming:
		if !ok {
			t.Fatal("socket closed before a message")
		}
		return msg
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a socket message")
		return nil
	}
}

func expectQuiet(t *testing.T, incoming <-chan []byte) {
	t.Helper()
	select {
	case msg := <-incoming:
		t.Fatalf("own origin was delivered again: %s", msg)
	case <-time.After(150 * time.Millisecond):
	}
}

// A socket loop must not grow the process without bound: the per-user budget
// is enforced at registration, and a rejected peer never reaches the indexes.
func TestHubBoundsSocketsPerUser(t *testing.T) {
	hub := newHub(nil)

	for i := 0; i < maxPeersPerUser; i++ {
		if !hub.add(&peer{userID: 7, tenantID: 1}) {
			t.Fatalf("socket %d rejected, want accepted", i+1)
		}
	}
	if hub.add(&peer{userID: 7, tenantID: 1}) {
		t.Fatal("socket over the per-user budget was accepted")
	}
	if hub.peers != maxPeersPerUser {
		t.Fatalf("peer count = %d, want %d", hub.peers, maxPeersPerUser)
	}
	// The budget is per user: another account still connects.
	if !hub.add(&peer{userID: 8, tenantID: 1}) {
		t.Fatal("another user was rejected by someone else's budget")
	}

	// remove runs from three places (delivery error, kick, deferred cleanup);
	// the counter must only drop once.
	p := &peer{userID: 9, tenantID: 1}
	if !hub.add(p) {
		t.Fatal("add for user 9 failed")
	}
	hub.remove(p)
	hub.remove(p)
	if hub.peers != maxPeersPerUser+1 {
		t.Fatalf("peer count = %d after double remove, want %d", hub.peers, maxPeersPerUser+1)
	}
	if _, ok := hub.conns[9]; ok {
		t.Fatal("removed peer still indexed by user")
	}
	if _, ok := hub.byTenant[1]; !ok {
		t.Fatal("tenant index dropped while peers remain")
	}
}
