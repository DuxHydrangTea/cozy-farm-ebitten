package client

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/coder/websocket"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

func v3TestEvent(t *testing.T, v protocol.FarmV3Event) []byte {
	t.Helper()
	raw, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return raw
}
func v3ClientFixture(t *testing.T) (*FarmSocket, protocol.CommandRequest, *farmV3Pending, protocol.FarmV3Event) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s := &FarmSocket{ctx: ctx, cancel: cancel, v3: newFarmV3Client(), lease: CadenceLease{AccountID: "a", FarmID: "f", Connection: 1, Generation: 9}}
	q, e := NewToolIntent(2, protocol.CommandHarvest, 59, 94, 0)
	if e != nil {
		t.Fatal(e)
	}
	hash, e := protocol.ToolIntentHash(protocol.ToolActionRequest(q))
	if e != nil {
		t.Fatal(e)
	}
	s.v3.intent = q
	s.v3.hash = protocol.ToolIntentHashText(hash)
	p := &farmV3Pending{seq: 2, ticket: CadenceTicket{Operation: CadenceRelease, Intent: q, Lease: s.lease}, result: make(chan farmV3Result, 1)}
	s.v3.pending = p
	base, revision := q.ExpectedRevision, q.ExpectedRevision+1
	body := []byte(`{"revision":3,"server_time":"2026-12-30T07:00:00Z","result":{"affected":1,"item_id":8,"quantity":100}}`)
	v := protocol.FarmV3Event{Type: protocol.FarmV3CommittedType, EventSeq: 1, Generation: s.lease.Generation, RequestID: q.RequestID, FarmID: s.lease.FarmID, RequestHash: s.v3.hash, BaseRevision: &base, Revision: &revision, ServerTime: "2026-12-30T07:00:00Z", ReceiptB64: base64.StdEncoding.EncodeToString(body), PatchMode: "receipt_only", Reason: "no_base"}
	return s, q, p, v
}
func TestFarmV3CommitBeforeAckNoRegression(t *testing.T) {
	s, q, p, v := v3ClientFixture(t)
	if !s.handleFarmV3Event(v3TestEvent(t, v)) || !s.CadenceReceiptReady(q) {
		t.Fatal("valid async commit not buffered")
	}
	gen := s.lease.Generation
	ack := protocol.FarmV3Event{Type: protocol.FarmV3AckType, EventSeq: 2, OpSeq: p.seq, Generation: gen, RequestID: q.RequestID, ExpectedRevision: &q.ExpectedRevision, AckGeneration: &gen, Phase: protocol.ActionScheduled, ServerTime: "2026-12-30T06:59:59Z", ImpactAt: "2026-12-30T06:59:59.1Z", ExpiresAt: "2026-12-30T07:00:05Z"}
	if !s.handleFarmV3Event(v3TestEvent(t, ack)) {
		t.Fatal("delayed ACK rejected")
	}
	select {
	case got := <-p.result:
		want, _ := base64.StdEncoding.DecodeString(v.ReceiptB64)
		if got.err != nil || !bytes.Equal(got.raw, want) {
			t.Fatal("not exact receipt", got.err)
		}
	default:
		t.Fatal("not delivered")
	}
	if s.CadenceReceiptReady(q) || s.v3.pending != nil {
		t.Fatal("duplicate receipt remains")
	}
	if s.handleFarmV3Event(v3TestEvent(t, ack)) {
		t.Fatal("duplicate event accepted")
	}
}
func TestFarmV3RejectWrongScopeHashAndSequence(t *testing.T) {
	for name, mutate := range map[string]func(*protocol.FarmV3Event){
		"owner farm":     func(v *protocol.FarmV3Event) { v.FarmID = "other" },
		"generation":     func(v *protocol.FarmV3Event) { v.Generation++ },
		"event gap":      func(v *protocol.FarmV3Event) { v.EventSeq++ },
		"unexpected op":  func(v *protocol.FarmV3Event) { v.OpSeq = 99 },
		"hash":           func(v *protocol.FarmV3Event) { v.RequestHash = "sha256:" + string(bytes.Repeat([]byte("0"), 64)) },
		"bad receipt":    func(v *protocol.FarmV3Event) { v.ReceiptB64 = "AA==" },
		"wrong revision": func(v *protocol.FarmV3Event) { r := *v.Revision + 1; v.Revision = &r },
	} {
		t.Run(name, func(t *testing.T) {
			s, q, _, v := v3ClientFixture(t)
			mutate(&v)
			if s.handleFarmV3Event(v3TestEvent(t, v)) || s.CadenceReceiptReady(q) {
				t.Fatal("accepted malformed scope")
			}
		})
	}
}
func TestFarmV3RejectProofAndUnknown(t *testing.T) {
	for _, withProof := range []bool{true, false} {
		s, q, p, _ := v3ClientFixture(t)
		p.ticket.Operation = CadenceArm
		code := protocol.CodeActionCooldown
		proof := protocol.FarmArmRejectionProof(protocol.ToolActionRequest(q), s.lease.Generation, code)
		v := protocol.FarmV3Event{Type: protocol.FarmV3RejectType, EventSeq: 1, OpSeq: p.seq, Generation: s.lease.Generation, RequestID: q.RequestID, ExpectedRevision: &q.ExpectedRevision, Code: code, Proof: proof, RetryAt: protocol.UTCText(time.Now().Add(time.Second))}
		if !withProof {
			v.Proof = "forged"
		}
		if ok := s.handleFarmV3Event(v3TestEvent(t, v)); ok != withProof {
			t.Fatal("proof acceptance", ok)
		}
		if withProof {
			got := <-p.result
			failure, ok := got.err.(*ActionFailure)
			if !ok || failure.armProof != proof {
				t.Fatal("no exact proof")
			}
		}
	}
}

func TestFarmV3NegotiationOldServerAndNoDowngrade(t *testing.T) {
	for _, selected := range []string{"", protocol.MovementPredictionSubprotocol, protocol.FarmCadenceV3Subprotocol} {
		t.Run("selected="+selected, func(t *testing.T) {
			var dials atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				dials.Add(1)
				offered := r.Header.Get("Sec-WebSocket-Protocol")
				if !strings.Contains(offered, protocol.FarmCadenceV3Subprotocol) || !strings.Contains(offered, protocol.MovementPredictionSubprotocol) {
					t.Error("missing dual offer")
				}
				opts := &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled}
				if selected != "" {
					opts.Subprotocols = []string{selected}
				}
				c, e := websocket.Accept(w, r, opts)
				if e != nil {
					return
				}
				defer c.CloseNow()
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				p := FarmPose{Type: "farm_pose", Generation: 2, Revision: 1, ServerTick: 8, X: 100, Y: 100, Facing: protocol.DirectionDown}
				var raw []byte
				if selected == protocol.MovementPredictionSubprotocol {
					raw, _ = json.Marshal(farmPredictionWire{Type: protocol.FarmPredictionMessageType, Pose: p, Self: protocol.MovementSelf{Generation: 2, EffectiveDirection: protocol.DirectionStop, Gate: protocol.MovementReady}})
				} else {
					// A v3 server sending a v1 pose is malformed, not a downgrade.
					raw, _ = json.Marshal(p)
				}
				if c.Write(ctx, websocket.MessageText, raw) == nil {
					_, _, _ = c.Read(ctx)
				}
			}))
			defer srv.Close()
			api, e := New(srv.URL)
			if e != nil {
				t.Fatal(e)
			}
			api.cadenceV3 = true
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			s, e := api.OpenFarmPredictionSocket(ctx, fixtureAuth())
			if selected == protocol.FarmCadenceV3Subprotocol {
				if e == nil || s != nil || dials.Load() != 1 {
					t.Fatal("malformed v3 silently downgraded")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			defer s.Close()
			if s.v3 != nil || (s.prediction != (selected == protocol.MovementPredictionSubprotocol)) || dials.Load() != 1 {
				t.Fatal("legacy negotiation changed")
			}
		})
	}
}

func TestFarmV3ReceiptReadyNoLegacyFrameAlloc(t *testing.T) {
	s, q, _, v := v3ClientFixture(t)
	var tracker CadenceTracker
	if _, e := tracker.Begin(q, s.lease); e != nil {
		t.Fatal(e)
	}
	if !s.handleFarmV3Event(v3TestEvent(t, v)) {
		t.Fatal("receipt")
	}
	legacy := &FarmSocket{}
	if got := testing.AllocsPerRun(1000, func() {
		if legacy.CadenceReceiptReadyForTracker(&tracker) || !s.CadenceReceiptReadyForTracker(&tracker) {
			panic("ready mismatch")
		}
	}); got != 0 {
		t.Fatalf("alloc/frame %v", got)
	}
}
