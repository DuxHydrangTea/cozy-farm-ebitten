package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestFarmV3ReliableQueueBounds(t *testing.T) {
	for _, large := range []bool{false, true} {
		ctx, cancel := context.WithCancel(context.Background())
		s := &farmSocket{ctx: ctx, cancel: cancel, v3: newFarmV3Socket(), generation: 9}
		rev := int64(0)
		v := protocol.FarmV3Event{Type: protocol.FarmV3UnknownType, OpSeq: 1, Generation: 9, RequestID: "00000000-0000-4000-8000-000000000013", ExpectedRevision: &rev, Code: protocol.CodeUnavailable}
		if large {
			v.ReceiptB64 = strings.Repeat("a", 87000)
		}
		for range protocol.MaxFarmV3QueueEvents + 1 {
			s.enqueueV3(v)
		}
		if ctx.Err() == nil {
			t.Fatal("overflow silently dropped reliable frame")
		}
		if s.v3.queuedBytes > protocol.MaxFarmV3QueueBytes || s.v3.queuedEvents > protocol.MaxFarmV3QueueEvents {
			t.Fatal("unbounded buffer")
		}
		queued := s.v3.queuedEvents
		for seq := 1; seq <= queued; seq++ {
			raw := <-s.v3.events
			var e protocol.FarmV3Event
			if json.Unmarshal(raw, &e) != nil || e.EventSeq != uint64(seq) {
				t.Fatal("reliable event order")
			}
			s.v3.written(len(raw))
		}
		if s.v3.queuedBytes != 0 || s.v3.queuedEvents != 0 {
			t.Fatal("budget accounting")
		}
	}
}
func TestFarmV3CompletionScopeIsolation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	socket := &farmSocket{ctx: ctx, cancel: cancel, p: Principal{AccountID: "a", SessionID: "s", FarmID: "f"}, generation: 9, v3: newFarmV3Socket()}
	h := &TownHTTP{farmMovement: &farmMovementHTTP{byFarm: map[string]*farmSocket{"f": socket}}}
	c := farmservice.ActionCompletion{FarmID: "f", OwnerID: "a", SessionID: "s", Generation: 9, RequestID: "00000000-0000-4000-8000-000000000013", BaseRevision: 0}
	for _, wrong := range []farmservice.ActionCompletion{
		{FarmID: "f", OwnerID: "other", SessionID: "s", Generation: 9},
		{FarmID: "f", OwnerID: "a", SessionID: "other", Generation: 9},
		{FarmID: "f", OwnerID: "a", SessionID: "s", Generation: 8},
		{FarmID: "other", OwnerID: "a", SessionID: "s", Generation: 9},
	} {
		h.publishFarmV3Completion(wrong)
		if len(socket.v3.events) != 0 {
			t.Fatal("cross-scope event")
		}
	}
	h.publishFarmV3Completion(c)
	raw := <-socket.v3.events
	e, err := protocol.DecodeFarmV3Event(raw)
	if err != nil || e.Type != protocol.FarmV3UnknownType || e.EventSeq != 1 {
		t.Fatal("nil receipt must be unknown", err)
	}
}
