package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"github.com/coder/websocket"
)

func TestBoundFarmActionHTTPExactGenerationAndTombstone(t *testing.T) {
	a := fixtureAuth()
	var mu sync.Mutex
	var calls []string
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer "+a.AccessToken || req.URL.RawQuery != "" {
			w.WriteHeader(401)
			return
		}
		if req.URL.Path == protocol.RouteFarmWS {
			conn, e := websocket.Accept(w, req, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
			if e != nil {
				return
			}
			defer conn.CloseNow()
			p := FarmPose{Type: "farm_pose", Generation: 9007199254740997, Revision: 5, ServerTick: 1, X: 100, Y: 100, Facing: protocol.DirectionDown}
			raw, _ := json.Marshal(p)
			if conn.Write(req.Context(), websocket.MessageText, raw) != nil {
				return
			}
			for {
				if _, _, e = conn.Read(req.Context()); e != nil {
					return
				}
			}
		}
		if req.Method != "POST" || req.Header.Get("X-Cozy-Farm-Generation") != "9007199254740997" {
			w.WriteHeader(400)
			return
		}
		raw, _ := io.ReadAll(req.Body)
		q, e := protocol.DecodeToolAction(bytes.NewReader(raw))
		if e != nil {
			w.WriteHeader(400)
			return
		}
		mu.Lock()
		if len(body) == 0 {
			body = bytes.Clone(raw)
		} else if !bytes.Equal(body, raw) {
			mu.Unlock()
			w.WriteHeader(400)
			return
		}
		calls = append(calls, req.URL.Path)
		mu.Unlock()
		now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
		ack := CadenceAck{Type: "farm_action_ack", RequestID: q.RequestID, Generation: 9007199254740997, Revision: q.ExpectedRevision, ServerTime: now}
		switch req.URL.Path {
		case "/api/v1/farm/action/arm":
			ack.Phase = protocol.ActionArmed
			v := now.Add(10 * time.Second)
			ack.ExpiresAt = &v
		case "/api/v1/farm/action/release":
			ack.Phase = protocol.ActionScheduled
			v := now.Add(200 * time.Millisecond)
			ex := v.Add(5 * time.Second)
			ack.ImpactAt = &v
			ack.ExpiresAt = &ex
		case "/api/v1/farm/action/status":
			ack.Phase = protocol.ActionNotPending
			ack.Generation = 0
		case "/api/v1/farm/action/cancel":
			ack.Phase = protocol.ActionCancelled
		default:
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(ack)
	}))
	defer server.Close()
	api, e := New(server.URL)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	socket, e := api.OpenFarmSocket(ctx, a)
	if e != nil {
		t.Fatal(e)
	}
	defer socket.Close()
	stale := a
	stale.AccessToken = qaToken(9)
	if _, e := api.BindFarmActions(socket, stale); e == nil {
		t.Fatal("refreshed token inferred old movement lease")
	}
	otherAPI, e := New(server.URL)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = otherAPI.BindFarmActions(socket, a); e == nil {
		t.Fatal("different client inferred socket authority")
	}
	transport, e := api.BindFarmActions(socket, a)
	if e != nil {
		t.Fatal(e)
	}
	l, _ := transport.CadenceLease()
	if l.Generation != 9007199254740997 {
		t.Fatal("lossy generation")
	}
	q, _ := NewCommand(5, protocol.CommandHarvest, 4, 8, 0)
	var tracker CadenceTracker
	arm, _ := tracker.Begin(q, l)
	raw, e := transport.SendCadence(ctx, *arm)
	if e != nil {
		t.Fatal(e)
	}
	if _, read, e := tracker.Accept(*arm, raw); e != nil || read {
		t.Fatal("arm", e)
	}
	rel := tracker.Release(l)
	raw, e = transport.SendCadence(ctx, *rel)
	if e != nil {
		t.Fatal(e)
	}
	if _, read, e := tracker.Accept(*rel, raw); e != nil || read {
		t.Fatal("release", e)
	}
	stat := tracker.Status(l)
	raw, e = transport.SendCadence(ctx, *stat)
	if e != nil {
		t.Fatal(e)
	}
	tomb, read, e := tracker.Accept(*stat, raw)
	if e != nil || read || tomb == nil || tomb.Operation != CadenceCancel {
		t.Fatal("late arm guard missing", e)
	}
	raw, e = transport.SendCadence(ctx, *tomb)
	if e != nil {
		t.Fatal(e)
	}
	if _, read, e = tracker.Accept(*tomb, raw); e != nil || !read {
		t.Fatal("tombstone", e)
	}
	if !tracker.ConfirmRead(l, 5) {
		t.Fatal("fresh read not honored")
	}
	socket.Close()
	if _, e = transport.SendCadence(ctx, *arm); e == nil {
		t.Fatal("closed socket sent action")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(calls) != 4 {
		t.Fatal("unexpected HTTP requests", calls)
	}
}

func TestActionLeaseExhaustedStrictError(t *testing.T) {
	good := []byte(`{"error":{"code":"ACTION_LEASE_EXHAUSTED","message":"retry"}}`)
	if !errors.Is(decodeFarmActionError(409, good), ErrActionLeaseExhausted) {
		t.Fatal("exact lease exhaustion not recognized")
	}
	for _, raw := range []string{`{"error":{"code":"ACTION_LEASE_EXHAUSTED","message":"x","code":"ACTION_LEASE_EXHAUSTED"}}`, `{"error":{"Code":"ACTION_LEASE_EXHAUSTED","message":"x"}}`, `{"error":{"code":"ACTION_LEASE_EXHAUSTED","message":"x","retry_at":null}}`, `{"error":{"code":"ACTION_LEASE_EXHAUSTED","message":"x","retry_at":""}}`} {
		if errors.Is(decodeFarmActionError(409, []byte(raw)), ErrActionLeaseExhausted) {
			t.Fatal("malformed exhaustion recognized")
		}
	}
	if errors.Is(decodeFarmActionError(500, good), ErrActionLeaseExhausted) {
		t.Fatal("wrong status recognized")
	}
}

func TestActionCooldownStrictUTC(t *testing.T) {
	good := []byte(`{"error":{"code":"ACTION_COOLDOWN","message":"retry","retry_at":"2026-12-28T00:00:00Z"}}`)
	var e *ActionFailure
	if !errors.As(decodeFarmActionError(409, good), &e) || e.Code != "ACTION_COOLDOWN" || !validUTC(e.RetryAt) {
		t.Fatal("valid cooldown rejected")
	}
	for _, raw := range []string{`{"error":{"code":"ACTION_COOLDOWN","message":"x"}}`, `{"error":{"code":"ACTION_COOLDOWN","message":"x","retry_at":"2026-12-28T07:00:00+07:00"}}`, `{"error":{"code":"ACTION_COOLDOWN","message":"x","retry_at":null}}`, `{"error":{"code":"ACTION_COOLDOWN","message":"x"},"retry_at":"2026-12-28T00:00:00Z"}`} {
		var fail *ActionFailure
		if errors.As(decodeFarmActionError(409, []byte(raw)), &fail) {
			t.Fatal("malformed cooldown accepted")
		}
	}
}
