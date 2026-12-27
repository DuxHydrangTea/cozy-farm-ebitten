package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func timedReq(n int, rev int64, kind, payload string) protocol.ToolActionRequest {
	return protocol.ToolActionRequest{RequestID: fmt.Sprintf("10000000-0000-4000-8000-%012d", n), ExpectedRevision: rev, Type: protocol.CommandType(kind), Payload: json.RawMessage(payload)}
}
func TestCadenceCanonicalIntentAndNativeTiming(t *testing.T) {
	a, err := PrepareToolIntent(timedReq(1, 0, "water", `{"row":59,"col":94}`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := PrepareToolIntent(timedReq(1, 0, "water", `{ "col":94, "row":59 }`))
	if err != nil || a.Hash() != b.Hash() {
		t.Fatal("canonical intent", err)
	}
	for _, q := range []protocol.ToolActionRequest{
		timedReq(2, 0, "water", `{"row":59,"col":94}`),
		timedReq(1, 1, "water", `{"row":59,"col":94}`),
		timedReq(1, 0, "water", `{"row":59,"col":95}`),
		timedReq(1, 0, "harvest", `{"row":59,"col":94}`),
	} {
		b, err := PrepareToolIntent(q)
		if err != nil || a.Hash() == b.Hash() {
			t.Fatal("intent not bound", err)
		}
	}
	for _, kind := range []string{"hoe", "clear", "strike_surface", "water", "harvest", "sow"} {
		raw := `{"row":59,"col":94}`
		if kind == "sow" {
			raw = `{"row":59,"col":94,"crop_id":0}`
		}
		i, err := PrepareToolIntent(timedReq(1, 0, kind, raw))
		if err != nil {
			t.Fatal(err)
		}
		ticks := 4
		if kind == "water" || kind == "harvest" {
			ticks = 8
		}
		if kind == "sow" {
			ticks = 16
		}
		want := (time.Duration(ticks)*time.Second + 59) / 60
		if i.ImpactDelay() != want || i.Recovery()+i.ImpactDelay() != 400*time.Millisecond {
			t.Fatal("wrong native cadence", kind)
		}
	}
}
func TestCadenceWaterUsesServerHoldAndNativePattern(t *testing.T) {
	ctx := context.Background()
	f := fresh(t)
	s := decoded(t, f)
	s.Level = 4
	s.Can = 100
	// Use the original prepared starter plots; native target selection is
	// the independent oracle, including partially overlapping footprints.
	for id, p := range s.Fields {
		p.Moist = 0
		s.Fields[id] = p
	}
	f, err := encode(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	q := r.At(59, 94)
	i, err := PrepareToolIntent(timedReq(1, 0, "water", `{"row":59,"col":94}`))
	if err != nil {
		t.Fatal(err)
	}
	l, err := LockTool(s, s.Player, i)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		elapsed time.Duration
		level   int
	}{
		{399 * time.Millisecond, 0}, {400 * time.Millisecond, 1}, {799 * time.Millisecond, 1}, {800 * time.Millisecond, 2},
		{1200 * time.Millisecond, 3}, {1600 * time.Millisecond, 4}, {8 * time.Second, 4},
	} {
		if l.Charge(tt.elapsed) != tt.level {
			t.Fatal("charge boundary", tt)
		}
		oracle := decoded(t, f)
		want := oracle.Use(r.Pour, q, directionTo(oracle.Player, q.Center()), tt.level)
		next, res, err := ExecuteToolImpact(ctx, f, epoch, l, tt.elapsed)
		if err != nil || res.Affected != want || want <= 0 {
			t.Fatal("native water", tt, res, err)
		}
		actual := decoded(t, next)
		if actual.Can != oracle.Can {
			t.Fatal("water inventory not native")
		}
		for id, p := range oracle.Fields {
			if actual.Fields[id].Moist != p.Moist {
				t.Fatal("wrong footprint", id)
			}
		}
	}
	// Tier 0 cannot claim an upgraded pattern even after holding forever.
	s.Level = 0
	s.Can = 20
	f, err = encode(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	l, err = LockTool(s, s.Player, i)
	if err != nil {
		t.Fatal(err)
	}
	if l.Charge(9*time.Second) != 0 {
		t.Fatal("unowned charge")
	}
	_, result, err := ExecuteToolImpact(ctx, f, epoch, l, 9*time.Second)
	if err != nil || result.Affected != 1 {
		t.Fatal("tier0 water", result, err)
	}
}
func TestCadenceSurfaceOneHitWitnessAndStaleTarget(t *testing.T) {
	ctx := context.Background()
	f := fresh(t)
	s := decoded(t, f)
	var target r.SurfaceResource
	found := false
	s.SurfaceResources(func(n r.SurfaceResource) bool {
		for dr := -2; dr <= 2; dr++ {
			for dc := -2; dc <= 2; dc++ {
				q := n.Anchor.Add(dr, dc)
				if !q.Valid() || !s.FarmSweepClear(q.Center(), q.Center()) {
					continue
				}
				old := s.Player
				s.Player = q.Center()
				if s.SurfaceTarget(n) == r.Ready {
					target = n
					found = true
					return false
				}
				s.Player = old
			}
		}
		return true
	})
	if !found {
		t.Fatal("no native surface fixture")
	}
	f, err := encode(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	i, err := PrepareToolIntent(timedReq(1, 0, "strike_surface", fmt.Sprintf(`{"row":%d,"col":%d}`, target.Anchor.Row, target.Anchor.Col)))
	if err != nil {
		t.Fatal(err)
	}
	l, err := LockTool(s, s.Player, i)
	if err != nil {
		t.Fatal(err)
	}
	next, res, err := ExecuteToolImpact(ctx, f, epoch, l, 9*time.Second)
	if err != nil || res.Affected != 1 {
		t.Fatal("strike", res, err)
	}
	changed := decoded(t, next)
	if target.Remaining > 1 {
		n, ok := changed.SurfaceResourceAt(target.Anchor)
		if !ok || n.Remaining != target.Remaining-1 || res.Quantity != 0 {
			t.Fatal("more than one strike", n, res)
		}
	} else if res.Quantity != target.Quantity {
		t.Fatal("depletion yield", res)
	}
	old := bytes.Clone(next.Data)
	if _, _, err = ExecuteToolImpact(ctx, next, epoch, l, time.Second); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("stale witness struck twice", err)
	}
	if !bytes.Equal(next.Data, old) {
		t.Fatal("rejected strike changed state")
	}
	clear, err := PrepareToolIntent(timedReq(2, 0, "clear", fmt.Sprintf(`{"row":%d,"col":%d}`, target.Anchor.Row, target.Anchor.Col)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = LockTool(s, s.Player, clear); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("clear bypassed strike", err)
	}
}
