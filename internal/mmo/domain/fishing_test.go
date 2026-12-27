package domain

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	r "cozyfarm.local/golang/internal/world/river"
)

func townFishingFixture(t *testing.T) Farm {
	t.Helper()
	s := decoded(t, fresh(t))
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("fixture portal")
	}
	s.Player = r.At(32, 119).Center()
	if spot, ok := s.FishingSpotAt(r.FishNorth); !ok || spot.ID != r.FishingTownPond {
		t.Fatal("fixture pond", spot)
	}
	return fieldSnapshot(t, s)
}

func introducedFishingFixture(t *testing.T) Farm {
	t.Helper()
	ctx := context.Background()
	f := townFishingFixture(t)
	b := bytes.Clone(f.Data)
	if _, _, e := StageFishingAction(ctx, f, epoch, r.FishSouth, FishingIntent{Action: FishingIntroduce, Confirm: true}); !errors.Is(e, ErrInvalidAction) {
		t.Fatalf("wrong facing intro %v", e)
	}
	if !bytes.Equal(f.Data, b) {
		t.Fatal("failed intro changed input")
	}
	next, out, e := StageFishingAction(ctx, f, epoch, r.FishNorth, FishingIntent{Action: FishingIntroduce, Confirm: true})
	if e != nil || !out.Rod {
		t.Fatalf("intro %v %+v", e, out)
	}
	s := decoded(t, next)
	if s.Fishing == nil || s.Fishing.Seed == 0 || s.Fishing.Progress.CastSerial != 0 {
		t.Fatal("durable rod/seed")
	}
	if _, _, e = StageFishingAction(ctx, next, epoch, r.FishNorth, FishingIntent{Action: FishingIntroduce, Confirm: true}); !errors.Is(e, ErrInvalidAction) {
		t.Fatal("second intro", e)
	}
	return next
}

func TestOnlineFishingTrustedTicksLandingAndClaim(t *testing.T) {
	ctx := context.Background()
	base := introducedFishingFixture(t)
	start, a, e := StageFishingStart(ctx, base, epoch, r.FishNorth, r.FishingEasy, 7, 0)
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := a.View(); ok {
		t.Fatal("precommit view")
	}
	if _, e = a.Tick(ctx, epoch); !errors.Is(e, ErrFishingLease) {
		t.Fatal("precommit tick", e)
	}
	if e = a.Activate(1, base); !errors.Is(e, ErrFishingLease) {
		t.Fatal("wrong candidate activation", e)
	}
	if e = a.Activate(2, start); !errors.Is(e, ErrFishingLease) {
		t.Fatal("wrong start revision", e)
	}
	if e = a.Activate(1, start); e != nil {
		t.Fatal(e)
	}
	if decoded(t, start).Fishing.Progress.CastSerial != 1 {
		t.Fatal("serial not consumed")
	}
	v, ok := a.View()
	if !ok || v.Phase != r.FishingWaiting {
		t.Fatal(v)
	}
	// Multiple packets do not spend a tick or land a catch.
	for i := uint64(1); i <= 500; i++ {
		if !a.Input(7, i, i%2 == 1) {
			t.Fatal("sequence")
		}
	}
	if a.Input(8, 501, true) || a.Input(7, 500, true) || a.Input(7, 0, true) {
		t.Fatal("stale generation/seq")
	}
	v, _ = a.View()
	if v.Tick != 0 || v.Phase != r.FishingWaiting {
		t.Fatal("packets advanced time")
	}
	// Latest button state is released; wait using only trusted scheduler ticks.
	for i := 1; i <= int(v.Deadline); i++ {
		p, e := a.Tick(ctx, epoch.Add(time.Duration(i)*time.Second/60))
		if e != nil || p != nil {
			t.Fatal("premature landing", i, e)
		}
	}
	v, ok = a.View()
	if !ok || v.Phase != r.FishingBite {
		t.Fatal("no bite", v)
	}
	if !a.Input(7, 501, true) {
		t.Fatal("hook input")
	}
	landed, e := a.Tick(ctx, epoch.Add(time.Duration(v.Tick+1)*time.Second/60))
	if e != nil || landed == nil {
		t.Fatal("land", e)
	}
	if _, ok = a.View(); ok {
		t.Fatal("precommit pending exposed")
	}
	if _, e = a.ConfirmLand(2, start); !errors.Is(e, ErrFishingLease) {
		t.Fatal("wrong land commit accepted", e)
	}
	if _, e = a.ConfirmLand(3, *landed); !errors.Is(e, ErrFishingLease) {
		t.Fatal("wrong land revision", e)
	}
	catch, e := a.ConfirmLand(2, *landed)
	if e != nil || catch.CastID != 1 || catch.Quantity != 1 {
		t.Fatal(catch, e)
	}
	item, ok := r.FishingItemForSpecies(catch.Species)
	if !ok {
		t.Fatal("unknown species")
	}
	before := decoded(t, *landed)
	if before.Fishing.Progress.Pending == nil || before.BagQty(item) != 0 {
		t.Fatal("landing granted fish")
	}
	claimAt := landed.LastSimulatedAt
	next, out, e := StageFishingAction(ctx, *landed, claimAt, r.FishNorth, FishingIntent{Action: FishingClaim, CastID: catch.CastID})
	if e != nil || out.ItemID == nil || *out.ItemID != int(item) || out.Quantity != 1 {
		t.Fatal(out, e)
	}
	after := decoded(t, next)
	if after.BagQty(item) != 1 || after.Fishing.Progress.Pending != nil || after.Coins != before.Coins {
		t.Fatal("claim conservation")
	}
	if _, _, e = StageFishingAction(ctx, next, claimAt, r.FishNorth, FishingIntent{Action: FishingClaim, CastID: catch.CastID}); !errors.Is(e, ErrInvalidAction) {
		t.Fatal("duplicate claim", e)
	}
	if _, _, e = StageFishingAction(ctx, *landed, claimAt, r.FishNorth, FishingIntent{Action: FishingRelease, CastID: catch.CastID}); !errors.Is(e, ErrInvalidAction) {
		t.Fatal("unconfirmed release", e)
	}
	released, out, e := StageFishingAction(ctx, *landed, claimAt, r.FishNorth, FishingIntent{Action: FishingRelease, CastID: catch.CastID, Confirm: true})
	if e != nil || !out.Released || decoded(t, released).BagQty(item) != 0 || decoded(t, released).Fishing.Progress.Pending != nil {
		t.Fatal("release", e)
	}
}

func TestOnlineFishingCancelConsumesSerialAndRejectsClockRollback(t *testing.T) {
	ctx := context.Background()
	base := introducedFishingFixture(t)
	start, a, e := StageFishingStart(ctx, base, epoch, r.FishNorth, r.FishingEasy, 1, 0)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Activate(1, start); e != nil {
		t.Fatal(e)
	}
	if _, e = a.Tick(ctx, epoch.Add(-time.Second)); !errors.Is(e, ErrClockBackwards) {
		t.Fatal("clock rollback", e)
	}
	if a.Input(1, 1, true) {
		t.Fatal("canceled lease")
	}
	d := decoded(t, start)
	if d.Fishing.Progress.CastSerial != 1 || d.Fishing.Progress.Pending != nil {
		t.Fatal("cancel serial")
	}
	next, b, e := StageFishingStart(ctx, start, epoch, r.FishNorth, r.FishingEasy, 2, 0)
	if e != nil {
		t.Fatal(e)
	}
	b.Cancel()
	if decoded(t, next).Fishing.Progress.CastSerial != 2 {
		t.Fatal("reconnect rerolled serial")
	}
	x, e := FishingFingerprint(7, FishingIntent{Action: FishingClaim, CastID: 2})
	y, _ := FishingFingerprint(7, FishingIntent{Action: FishingClaim, CastID: 3})
	u, _ := FishingStartFingerprint(7, r.FishingStandard)
	w, _ := FishingStartFingerprint(7, r.FishingEasy)
	if e != nil || x == y || u == w {
		t.Fatal("fingerprint missing cast")
	}
}

func TestOnlineFishingStandardReelAndBagFull(t *testing.T) {
	ctx := context.Background()
	base := introducedFishingFixture(t)
	start, a, e := StageFishingStart(ctx, base, epoch, r.FishNorth, r.FishingStandard, 3, 0)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.Activate(1, start); e != nil {
		t.Fatal(e)
	}
	tick := 0
	step := func() *Farm {
		t.Helper()
		tick++
		p, err := a.Tick(ctx, epoch.Add(time.Duration(tick)*time.Second/60))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	// A held cast button is not a second action edge at the bite.
	v, _ := a.View()
	for tick < int(v.Deadline) {
		if p := step(); p != nil {
			t.Fatal("held instant catch")
		}
	}
	v, _ = a.View()
	if v.Phase != r.FishingBite {
		t.Fatal(v)
	}
	if !a.Input(3, 1, false) {
		t.Fatal("release")
	}
	step()
	if !a.Input(3, 2, true) {
		t.Fatal("hook")
	}
	if step() != nil {
		t.Fatal("standard hook bypassed reel")
	}
	v, _ = a.View()
	if v.Phase != r.FishingReeling || v.ReelHits != 0 {
		t.Fatal(v)
	}
	seq := uint64(2)
	var landed *Farm
	for round := 1; round <= 2; round++ {
		seq++
		if !a.Input(3, seq, false) {
			t.Fatal("reel release")
		}
		step()
		for {
			v, ok := a.View()
			if !ok {
				t.Fatal("attempt ended before reel", round)
			}
			if int(v.ReelRound) == round && int64(tick+1) >= v.ReelTargetStart {
				break
			}
			if step() != nil {
				t.Fatal("unpressed reel landed")
			}
		}
		seq++
		if !a.Input(3, seq, true) {
			t.Fatal("reel press")
		}
		landed = step()
		if round == 1 && landed != nil {
			t.Fatal("single reel hit landed")
		}
	}
	if landed == nil {
		t.Fatal("second timed reel hit failed")
	}
	catch, e := a.ConfirmLand(2, *landed)
	if e != nil {
		t.Fatal(e)
	}
	s := decoded(t, *landed)
	s.Economy.Bag = map[r.FarmItem]int{r.RationItem: r.BagSlots * s.ItemStackLimit(r.RationItem)}
	full := fieldSnapshot(t, s)
	input := bytes.Clone(full.Data)
	_, _, e = StageFishingAction(ctx, full, full.LastSimulatedAt, r.FishNorth, FishingIntent{Action: FishingClaim, CastID: catch.CastID})
	if !errors.Is(e, ErrBagFull) || !bytes.Equal(input, full.Data) || decoded(t, full).Fishing.Progress.Pending == nil {
		t.Fatal("bag full lost pending", e)
	}
	if _, _, e = StageFishingStart(ctx, *landed, landed.LastSimulatedAt, r.FishNorth, r.FishingEasy, 4, 0); !errors.Is(e, ErrInvalidAction) {
		t.Fatal("pending blocked new cast", e)
	}
}
