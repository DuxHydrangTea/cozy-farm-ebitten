package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"github.com/coder/websocket"
)

func townPredictionFixture(seq, tick uint64, m protocol.MovementSelf, motion protocol.Motion) []byte {
	snap := protocol.TownSnapshot{Type: "snapshot", ChannelID: "town-001", Sequence: seq, ServerTick: tick, Peers: []protocol.TownPeer{{PublicActorID: qaTownID, DisplayName: "farmer-a", X: 10, Y: 20, Facing: protocol.DirectionDown, Motion: motion, AppearanceKey: "default"}}}
	raw, _ := json.Marshal(struct {
		Type     string                `json:"type"`
		Snapshot protocol.TownSnapshot `json:"snapshot"`
		Self     protocol.MovementSelf `json:"self"`
	}{protocol.TownPredictionMessageType, snap, m})
	return raw
}
func townPredictionAnchor() protocol.MovementSelf {
	return protocol.MovementSelf{Generation: 77, EffectiveDirection: protocol.DirectionStop, Gate: "ready"}
}
func TestTownPredictionStrictPrivateWire(t *testing.T) {
	j := protocol.JoinResponse{ChannelID: "town-001", PublicActorID: qaTownID}
	m := townPredictionAnchor()
	good := string(townPredictionFixture(1, 0, m, protocol.MotionIdle))
	f, err := decodeTownPredictionFrame([]byte(good), j, 1, 77, time.Now())
	if err != nil || !f.HasPrediction || f.Prediction != m || f.Generation != 1 || f.Self.PublicActorID != qaTownID {
		t.Fatal(f, err)
	}
	bads := []string{
		strings.Replace(good, `"generation":77`, `"generation":78`, 1),
		strings.Replace(good, `"accepted_seq":0,`, "", 1),
		strings.Replace(good, `"accepted_seq":0`, `"accepted_seq":null`, 1),
		strings.Replace(good, `"accepted_seq":0`, `"accepted_seq":0,"accepted_seq":1`, 1),
		strings.Replace(good, `"processed_seq":0`, `"processed_seq":1`, 1),
		strings.Replace(good, `"actor_step":0`, `"actor_step":1`, 1),
		strings.Replace(good, `"effective_direction":"stop"`, `"effective_direction":"teleport"`, 1),
		strings.Replace(good, `"server_tick":0,`, "", 1),
		strings.Replace(good, `"x":10,`, "", 1),
		strings.Replace(good, `"x":10`, `"x":10,"accepted_seq":1`, 1),
		strings.Replace(good, `"motion":"idle"`, `"motion":"walk"`, 1),
		strings.Replace(good, "town-001", "town-002", 1),
		strings.Replace(good, "town_prediction", "snapshot", 1),
		good + "{}",
	}
	for _, b := range bads {
		if _, err := decodeTownPredictionFrame([]byte(b), j, 1, 77, time.Now()); !errors.Is(err, ErrResponse) {
			t.Fatalf("accepted malformed %s", b)
		}
	}
	var p map[string]json.RawMessage
	json.Unmarshal([]byte(good), &p)
	if _, err = decodeTownFrame(p["snapshot"], j, 1, time.Now()); err != nil {
		t.Fatal("nested V1 shape changed", err)
	}
	if _, err = decodeTownFrame([]byte(good), j, 1, time.Now()); !errors.Is(err, ErrResponse) {
		t.Fatal("legacy decoder accepted v2")
	}
}

func TestTownPredictionNegotiationAndFutureAck(t *testing.T) {
	join := protocol.JoinResponse{ChannelID: "town-001", PublicActorID: qaTownID}
	for _, tc := range []string{"downgrade", "legacy_after_lease", "future_ack", "same_step_changed"} {
		t.Run(tc, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				opt := &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled}
				if tc != "downgrade" {
					opt.Subprotocols = []string{protocol.MovementPredictionSubprotocol}
				}
				c, err := websocket.Accept(w, r, opt)
				if err != nil {
					return
				}
				defer c.CloseNow()
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				if tc == "downgrade" {
					return
				}
				if c.Write(ctx, websocket.MessageText, []byte(`{"type":"town_fishing_lease","generation":77}`)) != nil {
					return
				}
				m := townPredictionAnchor()
				raw := townPredictionFixture(1, 0, m, protocol.MotionIdle)
				if tc == "legacy_after_lease" {
					var p map[string]json.RawMessage
					json.Unmarshal(raw, &p)
					raw = p["snapshot"]
				}
				if c.Write(ctx, websocket.MessageText, raw) != nil {
					return
				}
				if tc == "future_ack" {
					m.AcceptedSeq = 1
				}
				if tc == "same_step_changed" {
					m.ActorStep = 1
					m.ProcessedTick = 1
					m.EffectiveSinceTick = 1
				}
				if tc == "same_step_changed" {
					// Send actual tick 1 then an equal step with modified gate/
					// effective direction. Same-step metadata cannot change.
					if c.Write(ctx, websocket.MessageText, townPredictionFixture(2, 1, m, protocol.MotionIdle)) != nil {
						return
					}
					m.Gate = "timeout"
					if c.Write(ctx, websocket.MessageText, townPredictionFixture(3, 1, m, protocol.MotionIdle)) != nil {
						return
					}
				} else {
					if c.Write(ctx, websocket.MessageText, townPredictionFixture(2, 0, m, protocol.MotionIdle)) != nil {
						return
					}
				}
				_, _, _ = c.Read(ctx)
			}))
			defer srv.Close()
			api, err := New(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			c, err := api.DialTownPrediction(ctx, qaToken(1), join)
			if tc == "downgrade" {
				if c != nil || !errors.Is(err, ErrResponse) {
					t.Fatal("downgrade admitted", err)
				}
				if calls.Load() != 1 {
					t.Fatal("retry")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if _, ok := c.FishingModeLease(); ok {
				t.Fatal("lease before self accepted")
			}
			_, err = c.Read(ctx)
			if tc != "legacy_after_lease" {
				if err != nil {
					t.Fatal(err)
				}
				if l, ok := c.FishingModeLease(); !ok || l.TownGeneration != 77 {
					t.Fatal(l, ok)
				}
				if tc == "same_step_changed" {
					if _, err = c.Read(ctx); err != nil {
						t.Fatal("valid step rejected", err)
					}
				}
				_, err = c.Read(ctx)
			}
			if !errors.Is(err, ErrResponse) {
				t.Fatalf("invalid prediction not rejected: %v", err)
			}
			if _, ok := c.FishingModeLease(); ok {
				t.Fatal("terminal lease retained")
			}
		})
	}
}

func TestTownPredictionIntentHistoryBounded(t *testing.T) {
	join := protocol.JoinResponse{ChannelID: "town-001", PublicActorID: qaTownID}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{protocol.MovementPredictionSubprotocol}})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		m := townPredictionAnchor()
		if conn.Write(ctx, websocket.MessageText, []byte(`{"type":"town_fishing_lease","generation":77}`)) != nil {
			return
		}
		if conn.Write(ctx, websocket.MessageText, townPredictionFixture(1, 0, m, protocol.MotionIdle)) != nil {
			return
		}
		for i := uint64(1); i <= 20; i++ {
			typ, raw, e := conn.Read(ctx)
			if e != nil || typ != websocket.MessageText {
				return
			}
			req, e := protocol.DecodeMove(raw)
			if e != nil || req.Seq != i || req.Direction != protocol.DirectionStop {
				return
			}
		}
		m.AcceptedSeq, m.ProcessedSeq = 20, 20
		m.ActorStep, m.ProcessedTick, m.EffectiveSinceTick = 1, 1, 1
		if conn.Write(ctx, websocket.MessageText, townPredictionFixture(2, 1, m, protocol.MotionIdle)) != nil {
			return
		}
		_, _, _ = conn.Read(ctx)
	}))
	defer srv.Close()
	api, err := New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := api.DialTownPrediction(ctx, qaToken(1), join)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err = c.Read(ctx); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		switch i {
		case 9:
			err = c.SendDirection(ctx, protocol.DirectionStop) // seq10 unbound
		case 18:
			err = c.SendDirectionWithIntent(ctx, protocol.DirectionStop, 0, 200) // seq19 invalid partial binding becomes unbound
		default:
			epoch := uint64(5)
			if i >= 10 {
				epoch = 6
			}
			err = c.SendDirectionWithIntent(ctx, protocol.DirectionStop, epoch, uint64(i+100))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	// Ring can advance many sends after the original pose. Its frame-local
	// ceiling MUST remain zero until we accept the later snapshot.
	old, ok := c.LatestTownPrediction()
	if !ok || old.SentThrough != 0 || old.Inputs.Count != 16 || old.Self.AcceptedSeq != 0 {
		t.Fatal("old observation ceiling drifted", old)
	}
	if _, err = c.Read(ctx); err != nil {
		t.Fatal(err)
	}
	o, ok := c.LatestTownPrediction()
	if !ok || o.Inputs.Count != 16 || o.Inputs.InFlight.Seq != 0 || o.Self.AcceptedSeq != 20 || o.Self.ActorStep != 1 || o.SentThrough != 20 {
		t.Fatal(o)
	}
	for i, s := range o.Inputs.Samples {
		if s.Seq != uint64(i+5) || s.Direction != protocol.DirectionStop || s.SentAt.IsZero() || s.CompletedAt.Before(s.SentAt) {
			t.Fatal("history order", i, s)
		}
		if s.Seq == 10 || s.Seq == 19 {
			if s.BindingEpoch != 0 || s.IntentID != 0 {
				t.Fatal("unbound sample acquired guessed binding", s)
			}
		} else {
			epoch := uint64(5)
			if s.Seq >= 11 {
				epoch = 6
			}
			if s.BindingEpoch != epoch || s.IntentID != s.Seq+99 {
				t.Fatal("exact binding lost", s)
			}
		}
	}
	// Observation is value data, consumers cannot mutate transport history.
	o.Inputs.Samples[0].Seq = 999
	again, ok := c.LatestTownPrediction()
	if !ok || again.Inputs.Samples[0].Seq != 5 {
		t.Fatal("history alias")
	}
}
