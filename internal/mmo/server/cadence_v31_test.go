package server

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/farmdelta"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
)

func TestFarmV31ProjectedSeedNeverEntersHashOrPatch(t *testing.T) {
	a := []byte(`{"Version":12,"Coins":1,"fishing":{"version":1,"seed":18446744073709551615,"progress":{}}}`)
	b := []byte(`{"Version":12,"Coins":2,"fishing":{"version":1,"seed":12345678901234567890,"progress":{}}}`)
	pa, ok := projectFarmSnapshot(a)
	if !ok {
		t.Fatal("project a")
	}
	pb, ok := projectFarmSnapshot(b)
	if !ok {
		t.Fatal("project b")
	}
	patch, base, result, e := farmdelta.Diff(pa, pb)
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(patch, []byte("seed")) || bytes.Contains(patch, []byte("18446744073709551615")) || bytes.Contains(patch, []byte("12345678901234567890")) {
		t.Fatal("private seed leaked")
	}
	got, e := farmdelta.Apply(pa, patch, base, result)
	want, _, we := farmdelta.Canonical(pb)
	if e != nil || we != nil || !bytes.Equal(got, want) {
		t.Fatal("projection parity")
	}
	same := bytes.Replace(a, []byte("18446744073709551615"), []byte("999999"), 1)
	p, ok := projectFarmSnapshot(same)
	if !ok {
		t.Fatal("project same")
	}
	_, hash, e := farmdelta.Canonical(p)
	if e != nil || hash != base {
		t.Fatal("hash depends on private seed")
	}
	if _, _, e = farmdelta.Canonical(a); e == nil {
		t.Fatal("raw private seed accepted")
	}
}
func TestFarmV31CaptureScopeBudgetAndFallback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &farmSocket{ctx: ctx, cancel: cancel, p: Principal{AccountID: "a", SessionID: "s", FarmID: "f"}, generation: 9, v3: newFarmV3Socket()}
	s.v3.delta = true
	fm := &farmMovementHTTP{byFarm: map[string]*farmSocket{"f": s}, byAccount: map[string]*farmSocket{"a": s}, deltaSlots: make(chan struct{}, 2)}
	h := &TownHTTP{farmMovement: fm, base: &Handler{modeCommandsBound: true}}
	before := []byte(`{"Version":12,"Coins":1,"fishing":{"version":1,"seed":123456789,"progress":{}}}`)
	after := []byte(`{"Version":12,"Coins":2,"fishing":{"version":1,"seed":987654321,"progress":{}}}`)
	pa, ok := projectFarmSnapshot(before)
	if !ok {
		t.Fatal("projection")
	}
	_, baseHash, e := farmdelta.Canonical(pa)
	if e != nil {
		t.Fatal(e)
	}
	q := protocol.ToolActionRequest{RequestID: "00000000-0000-4000-8000-000000000013", ExpectedRevision: 0, Type: protocol.CommandHarvest, Payload: json.RawMessage(`{"row":59,"col":94}`)}
	hash, e := protocol.ToolIntentHash(q)
	if e != nil {
		t.Fatal(e)
	}
	a := protocol.FarmV3Action{Op: "arm", Request: q, BaseViewHash: baseHash}
	if !s.v3.bindDelta(a) {
		t.Fatal("bind")
	}
	changed := a
	changed.Op = "release"
	changed.BaseViewHash = "sha256:" + strings.Repeat("0", 64)
	if s.v3.bindDelta(changed) {
		t.Fatal("mutable base accepted")
	}
	c := farmservice.ActionCompletion{OwnerID: "a", SessionID: "s", FarmID: "f", Generation: 9, RequestID: q.RequestID, RequestHash: hash, BaseRevision: 0}
	wrong := c
	wrong.SessionID = "other"
	if h.captureFarmV31(wrong).Release != nil {
		t.Fatal("wrong session captured")
	}
	cap1, cap2 := h.captureFarmV31(c), h.captureFarmV31(c)
	if cap1.Release == nil || cap2.Release == nil || h.captureFarmV31(c).Reason != "budget" {
		t.Fatal("unbounded capture")
	}
	cap1.Release()
	cap2.Release()
	now := time.Date(2026, 12, 30, 8, 0, 0, 0, time.UTC)
	c.Receipt = &storage.Receipt{RequestID: q.RequestID, BaseRevision: 0, Revision: 1, Response: []byte(`{"revision":1,"server_time":"2026-12-30T08:00:00Z","result":{"affected":1,"quantity":100,"item_id":1}}`)}
	c.Delta = &farmservice.ActionDeltaImages{Before: storage.Snapshot{OwnerID: "a", FarmID: "f", SchemaVersion: 12, Revision: 0, Data: before, LastSimulatedAt: now}, After: storage.Snapshot{OwnerID: "a", FarmID: "f", SchemaVersion: 12, Revision: 1, Data: after, LastSimulatedAt: now}, BaseViewHash: baseHash, ContentDigest: rc.Active().Digest()}
	h.publishFarmV3Completion(c)
	raw := <-s.v3.events
	s.v3.written(len(raw))
	event, e := protocol.DecodeFarmV31Event(raw)
	if e != nil || event.PatchMode != "delta_v1" || bytes.Contains(raw, []byte("123456789")) || bytes.Contains(raw, []byte("987654321")) {
		t.Fatal("wire projection", e)
	}
	if _, e = protocol.DecodeFarmV3Event(raw); e == nil {
		t.Fatal("v3.0 accepted delta")
	}
	// Hash mismatch still emits the verified receipt and no delta fields.
	c.Delta.Before.Data = []byte(`{"Version":12,"Coins":999}`)
	h.publishFarmV3Completion(c)
	raw = <-s.v3.events
	s.v3.written(len(raw))
	event, e = protocol.DecodeFarmV31Event(raw)
	if e != nil || event.PatchMode != "receipt_only" || event.Reason != "base_mismatch" || len(event.Patch) != 0 {
		t.Fatal("base mismatch not receipt-only", e, event.PatchMode, event.Reason)
	}
	c.Receipt.Replayed = true
	h.publishFarmV3Completion(c)
	raw = <-s.v3.events
	s.v3.written(len(raw))
	event, e = protocol.DecodeFarmV31Event(raw)
	if e != nil || event.PatchMode != "receipt_only" || event.Reason != "replay" {
		t.Fatal("replay advertised delta", e)
	}
}
