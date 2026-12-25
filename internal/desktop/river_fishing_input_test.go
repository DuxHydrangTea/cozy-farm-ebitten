package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverFishingInputGateMergesFreshEdgesAndDedupTicks(t *testing.T) {
	s := &r.State{}
	var gate riverFishingInputGate
	check := func(tick int64, blocked bool, raw riverFishingRawInput, want riverFishingActionSample) {
		t.Helper()
		if got := gate.sample(s, tick, blocked, raw); got != want {
			t.Fatalf("tick %d raw %+v: got %+v want %+v", tick, raw, got, want)
		}
	}
	neutral := riverFishingActionSample{Accepted: true}
	down := riverFishingActionSample{Accepted: true, Down: true}
	press := riverFishingActionSample{Accepted: true, Down: true, Pressed: true}
	// A held key at initial selection is not a cast. All raw sources must
	// first be released, then one fresh combined action can be accepted.
	check(0, false, riverFishingRawInput{Keyboard: true}, neutral)
	check(1, false, riverFishingRawInput{Pad: true}, neutral)
	check(2, false, riverFishingRawInput{}, neutral)
	check(3, false, riverFishingRawInput{Keyboard: true, Pad: true}, press)
	check(3, false, riverFishingRawInput{Mouse: true, MouseWorld: true}, riverFishingActionSample{})
	check(2, false, riverFishingRawInput{}, riverFishingActionSample{})
	check(4, false, riverFishingRawInput{Keyboard: true}, down)
	check(5, false, riverFishingRawInput{Keyboard: true, Pad: true}, down)
	check(6, false, riverFishingRawInput{Pad: true}, down)
	check(7, false, riverFishingRawInput{}, neutral)
	check(8, false, riverFishingRawInput{Mouse: true, MouseWorld: true}, press)
	check(9, false, riverFishingRawInput{Mouse: true, MouseWorld: true, Keyboard: true}, down)
	check(10, false, riverFishingRawInput{}, neutral)
	// A HUD-origin mouse hold cannot become a fresh world press just by
	// dragging into the map, even if a caller incorrectly reports hover.
	check(11, false, riverFishingRawInput{Mouse: true}, neutral)
	check(12, false, riverFishingRawInput{Mouse: true, MouseWorld: true}, neutral)
	check(13, false, riverFishingRawInput{}, neutral)
	check(14, false, riverFishingRawInput{Mouse: true, MouseWorld: true}, press)
	check(15, false, riverFishingRawInput{Mouse: true}, neutral)
	check(16, false, riverFishingRawInput{Mouse: true, MouseWorld: true}, neutral)
}

func TestRiverFishingInputGatePreemptionRequiresNeutralAndNewOwner(t *testing.T) {
	s := &r.State{}
	var gate riverFishingInputGate
	if v := gate.sample(s, 0, false, riverFishingRawInput{}); !v.Accepted || v.Down || v.Pressed {
		t.Fatal(v)
	}
	if v := gate.sample(s, 1, false, riverFishingRawInput{Keyboard: true}); !v.Pressed {
		t.Fatal(v)
	}
	if v := gate.sample(s, 2, true, riverFishingRawInput{Keyboard: true, Mouse: true}); v.Accepted {
		t.Fatal("modal consumed action", v)
	}
	if v := gate.sample(s, 2, false, riverFishingRawInput{}); v.Accepted {
		t.Fatal("same-tick Stay accepted", v)
	}
	for i, raw := range []riverFishingRawInput{{Keyboard: true}, {Pad: true}, {Mouse: true, MouseWorld: true}, {}} {
		if v := gate.sample(s, int64(i+3), false, raw); !v.Accepted || v.Down || v.Pressed {
			t.Fatal("focus rearm counted stale held action", v)
		}
	}
	if v := gate.sample(s, 7, false, riverFishingRawInput{Pad: true}); !v.Pressed || !v.Down {
		t.Fatal("fresh post-modal edge lost", v)
	}
	gate.disarm() // explicit selection/build/travel interruption
	if v := gate.sample(s, 8, false, riverFishingRawInput{Pad: true}); v.Down || v.Pressed {
		t.Fatal("selection frame leaked held action", v)
	}
	other := &r.State{}
	if v := gate.sample(other, 0, false, riverFishingRawInput{Keyboard: true}); v.Down || v.Pressed {
		t.Fatal("new owner inherited input arm", v)
	}
	gate.sample(other, 1, false, riverFishingRawInput{})
	if v := gate.sample(other, 2, false, riverFishingRawInput{Keyboard: true}); !v.Pressed {
		t.Fatal("new owner cannot arm", v)
	}
}

func TestRiverFishingConfirmationStaleReleaseAndFreshConfirm(t *testing.T) {
	for _, action := range []riverFishingPendingAction{riverFishingClaim, riverFishingRelease} {
		name := "claim"
		if action == riverFishingRelease {
			name = "release"
		}
		t.Run(name, func(t *testing.T) {
			for _, interruption := range []string{"failed-save-exit", "quit-confirm", "focus-loss", "other-menu"} {
				t.Run(interruption, func(t *testing.T) {
					s := &r.State{}
					catch := &r.FishingCatch{CastID: 7, Spot: "pier", Species: "fixture", Quantity: 1}
					var gesture riverFishingConfirmation
					if !gesture.openPreview(s, catch, action) || !gesture.press(s, catch, action) {
						t.Fatal("preview failed to arm")
					}
					// The owner routes the actual interruption here, before the
					// other modal consumes Stay/keyboard or returns focus.
					gesture.interrupt()
					if gesture.release(s, catch, action) || gesture.activate(s, catch, action, true) {
						t.Fatal("stale release/confirmation succeeded without fresh preview")
					}
					if !gesture.openPreview(s, catch, action) || !gesture.press(s, catch, action) || !gesture.release(s, catch, action) || gesture.release(s, catch, action) {
						t.Fatal("fresh pointer confirmation did not succeed exactly once")
					}
					if !gesture.openPreview(s, catch, action) || !gesture.press(s, catch, action) || !gesture.activate(s, catch, action, true) || gesture.release(s, catch, action) || gesture.activate(s, catch, action, true) {
						t.Fatal("fresh keyboard/pad activation did not disarm pointer and consume preview")
					}
					if !gesture.openPreview(s, catch, action) || gesture.activate(s, catch, action, false) || gesture.activate(s, catch, action, true) {
						t.Fatal("held/nonfresh key reused preview")
					}
				})
			}
		})
	}
}

func TestRiverFishingConfirmationBindsOwnerPendingAndAction(t *testing.T) {
	s, replacement := &r.State{}, &r.State{}
	catch := r.FishingCatch{CastID: 7, Spot: "pier", Species: "fixture", Quantity: 1}
	for _, tc := range []struct {
		owner  *r.State
		catch  r.FishingCatch
		action riverFishingPendingAction
	}{
		{replacement, catch, riverFishingClaim},
		{s, r.FishingCatch{CastID: 8, Spot: "pier", Species: "fixture", Quantity: 1}, riverFishingClaim},
		{s, r.FishingCatch{CastID: 7, Spot: "pier", Species: "other", Quantity: 1}, riverFishingClaim},
		{s, catch, riverFishingRelease},
	} {
		var gesture riverFishingConfirmation
		if !gesture.openPreview(s, &catch, riverFishingClaim) || !gesture.press(s, &catch, riverFishingClaim) {
			t.Fatal("fixture")
		}
		if gesture.release(tc.owner, &tc.catch, tc.action) || gesture.release(s, &catch, riverFishingClaim) {
			t.Fatal("changed owner, result or action confirmed old click", tc)
		}
	}
}

// Headless seam witness: feed the actual merged samples into the actual
// domain, then only commit B0 if the exact preview can confirm. This is a
// synthetic input fixture, not an Update/renderer or real controller test.
func TestRiverFishingInputAndConfirmationFeedActualDomain(t *testing.T) {
	s := r.New()
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town portal")
	}
	s.Player = r.At(32, 119).Center()
	in := r.FishingInput{Facing: r.FishNorth}
	spot, ok := s.FishingSpotAt(in.Facing)
	if !ok || spot.ID != r.FishingTownPond {
		t.Fatal("audited intro spot")
	}
	if changed, err := s.FishingIntroduce(true, in, func() (uint64, error) { return 1234, nil }, func(v *r.State) error { return v.Validate() }); err != nil || !changed {
		t.Fatal("synthetic introduction", changed, err)
	}
	view := func() r.FishingView {
		t.Helper()
		v, rod, err := s.FishingStatus()
		if !rod || err != nil {
			t.Fatal("rod not ready", err)
		}
		return v
	}
	var gate riverFishingInputGate
	gate.sample(s, 0, false, riverFishingRawInput{})
	cast := gate.sample(s, 1, false, riverFishingRawInput{Keyboard: true, Pad: true})
	if !cast.Accepted || !cast.Pressed {
		t.Fatal("merged cast edge missing")
	}
	if err := s.FishingCast(spot.ID, spot.Targets[0], r.FishingInput{Facing: spot.Facing, ActionDown: cast.Down}, r.FishingEasy, 1, cast.Pressed); err != nil {
		t.Fatal(err)
	}
	if duplicate := gate.sample(s, 1, false, riverFishingRawInput{Mouse: true, MouseWorld: true}); duplicate.Accepted {
		t.Fatal("two sources consumed the same tick")
	}
	biteTick := view().Deadline
	held := gate.sample(s, biteTick, false, riverFishingRawInput{Keyboard: true, Pad: true})
	if held.Pressed || !held.Down {
		t.Fatal("hold became fresh edge at bite")
	}
	if err := s.FishingAdvance(biteTick, r.FishingInput{Facing: spot.Facing, ActionDown: held.Down}); err != nil || view().Phase != r.FishingBite {
		t.Fatal("held cast hooked fish", err, view())
	}
	up := gate.sample(s, biteTick+1, false, riverFishingRawInput{})
	if err := s.FishingAdvance(biteTick+1, r.FishingInput{Facing: spot.Facing, ActionDown: up.Down}); err != nil {
		t.Fatal(err)
	}
	hook := gate.sample(s, biteTick+2, false, riverFishingRawInput{Pad: true, Mouse: true, MouseWorld: true})
	if !hook.Pressed || !hook.Down {
		t.Fatal("fresh merged hook missing")
	}
	if err := s.FishingAdvance(biteTick+2, r.FishingInput{Facing: spot.Facing, ActionDown: hook.Down}); err != nil || view().Pending == nil {
		t.Fatal("real catch did not land", err)
	}
	pending := view().Pending
	var gesture riverFishingConfirmation
	gesture.openPreview(s, pending, riverFishingClaim)
	gesture.press(s, pending, riverFishingClaim)
	gesture.interrupt() // save-exit preempts the underlying pending panel
	if gesture.release(s, pending, riverFishingClaim) {
		t.Fatal("stale confirm would have granted fish")
	}
	if s.BagQty(r.CommonFishItem) != 0 || s.Economy.TransactionSeq != 0 || view().Pending == nil {
		t.Fatal("preemption changed pending or B0")
	}
	if !gesture.openPreview(s, pending, riverFishingClaim) || !gesture.press(s, pending, riverFishingClaim) || !gesture.release(s, pending, riverFishingClaim) {
		t.Fatal("fresh preview failed")
	}
	event, err := s.FishingClaim(pending.CastID)
	if err != nil || event.Sequence != 1 || event.Transaction.EventKind != r.EventFishCaught || s.BagQty(r.CommonFishItem) != 1 || view().Pending != nil || gesture.release(s, pending, riverFishingClaim) {
		t.Fatal("fresh confirm did not grant one actual B0 item/event", event, err)
	}
}
