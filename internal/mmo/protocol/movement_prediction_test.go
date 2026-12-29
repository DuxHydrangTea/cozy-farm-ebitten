package protocol

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"
)

func TestMovementSelfValidationAndContinuity(t *testing.T) {
	initial := MovementSelf{Generation: 5, EffectiveDirection: DirectionStop, Gate: MovementReady}
	if !initial.Valid(20, false) {
		t.Fatal("initial anchor")
	}
	accepted := initial
	accepted.AcceptedSeq = 3
	if !accepted.Valid(20, false) || !accepted.Follows(initial) {
		t.Fatal("same-tick accepted, not processed")
	}
	f := MovementSelf{Generation: 5, AcceptedSeq: 3, ProcessedSeq: 3, ProcessedTick: 21, ActorStep: 1, EffectiveDirection: DirectionRight, EffectiveSinceTick: 21, Gate: MovementReady}
	if !f.Valid(21, true) || !f.Follows(accepted) {
		t.Fatal("first step")
	}
	blocked := f
	blocked.ActorStep++
	blocked.ProcessedTick += 2
	blocked.EffectiveSinceTick = 23
	blocked.Gate = MovementBlocked
	if !blocked.Valid(23, false) || !blocked.Follows(f) {
		t.Fatal("blocked after skipped tick")
	}
	for name, mutate := range map[string]func(*MovementSelf){
		"zero generation":   func(v *MovementSelf) { v.Generation = 0 },
		"future processed":  func(v *MovementSelf) { v.ProcessedSeq = 4 },
		"future tick":       func(v *MovementSelf) { v.ProcessedTick = 24 },
		"future since":      func(v *MovementSelf) { v.EffectiveSinceTick = 24 },
		"too many steps":    func(v *MovementSelf) { v.ActorStep = 24 },
		"unknown gate":      func(v *MovementSelf) { v.Gate = "bad" },
		"invalid direction": func(v *MovementSelf) { v.EffectiveDirection = "diagonal" },
		"unsafe ack":        func(v *MovementSelf) { v.AcceptedSeq = math.MaxUint64 },
	} {
		t.Run(name, func(t *testing.T) {
			v := blocked
			mutate(&v)
			if v.Valid(23, false) {
				t.Fatal("invalid self accepted", v)
			}
		})
	}
	if blocked.Valid(23, true) {
		t.Fatal("blocked moved")
	}
	for name, mutate := range map[string]func(*MovementSelf){
		"epoch":                 func(v *MovementSelf) { v.Generation++ },
		"regression":            func(v *MovementSelf) { v.AcceptedSeq = 2 },
		"step regression":       func(v *MovementSelf) { v.ActorStep = 0 },
		"processed rewind":      func(v *MovementSelf) { v.ProcessedSeq = 1 },
		"since rewind":          func(v *MovementSelf) { v.EffectiveSinceTick = 1 },
		"more steps than ticks": func(v *MovementSelf) { v.ActorStep = 4 },
		"same step changed":     func(v *MovementSelf) { v.ActorStep = f.ActorStep; v.ProcessedTick = f.ProcessedTick },
	} {
		t.Run(name, func(t *testing.T) {
			v := blocked
			mutate(&v)
			if v.Follows(f) {
				t.Fatal("invalid continuity", v)
			}
		})
	}
	raw, _ := json.Marshal(blocked)
	var got MovementSelf
	if err := DecodeResponseJSON(bytes.NewReader(raw), 1024, &got); err != nil || got != blocked {
		t.Fatal("strict decode", err)
	}
	for _, invalid := range []string{
		`{"generation":1,"accepted_seq":1,"processed_seq":1,"processed_tick":1,"actor_step":1,"effective_direction":"stop","effective_since_tick":1,"gate":"ready","account_id":"x"}`,
		`{"generation":1,"accepted_seq":1,"processed_seq":1,"processed_tick":1,"actor_step":1,"effective_direction":"stop","gate":"ready"}`,
		`{"generation":1,"accepted_seq":1,"processed_seq":1,"processed_tick":1,"actor_step":1,"effective_direction":"stop","effective_since_tick":1,"gate":"ready","gate":"ready"}`,
	} {
		if DecodeResponseJSON(bytes.NewBufferString(invalid), 1024, &got) == nil {
			t.Fatal("malformed accepted")
		}
	}
}
