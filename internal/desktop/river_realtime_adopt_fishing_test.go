package desktop

import (
	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
	"path/filepath"
	"testing"
	"time"
)

func maiIntroActualRod(t *testing.T, s *r.State) {
	t.Helper()
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("town portal")
	}
	s.Player = r.At(32, 119).Center()
	in := r.FishingInput{Facing: r.FishNorth}
	ok, e := s.FishingIntroduce(true, in, func() (uint64, error) { return 1234, nil }, func(v *r.State) error { return v.Validate() })
	if !ok || e != nil {
		t.Fatal("actual rod introduction", ok, e)
	}
}
func TestMaiRealtimeDesktopAdoptFishingOwner(t *testing.T) {
	for _, mode := range []string{"legacy-migration", "offline-catch-up"} {
		t.Run(mode, func(t *testing.T) {
			g, clock := newRealtimeAdapterTest(t)
			writer := func(_ string, s *r.State) error { return s.Validate() }
			if mode == "legacy-migration" {
				maiIntroActualRod(t, g.s)
			} else {
				if g.stepRiverRealtime(writer) {
					t.Fatal(g.realtimeView())
				}
				maiIntroActualRod(t, g.s)
				clock.Advance(2 * time.Minute)
			}
			if g.stepRiverRealtime(writer) {
				t.Fatal("migration/catchup failed", g.realtimeView())
			}
			_, rod, e := g.s.FishingStatus()
			if e != nil || !rod {
				t.Fatalf("adopted State lost fishing ownership: rod=%t err=%v", rod, e)
			}
			if e = g.s.Validate(); e != nil {
				t.Fatalf("next observed native save would be rejected: %v", e)
			}
		})
	}
}

func TestRiverRealtimeAdoptPendingCatchAndSave(t *testing.T) {
	fixture := farmCheckGame()
	if err := fixture.prepareRiverFarmQAScene("fishing-pending"); err != nil {
		t.Fatal(err)
	}
	pending := fixture.fishQAView().Pending
	if pending == nil {
		t.Fatal("no genuine pending catch")
	}
	g, clock := newRealtimeAdapterTest(t)
	g.path = filepath.Join(t.TempDir(), "river-v9.json")
	if err := save.SaveRiver(g.path, fixture.s); err != nil {
		t.Fatal(err)
	}
	s, revision, err := save.OpenRiverObserved(g.path)
	if err != nil {
		t.Fatal(err)
	}
	g.s, g.saveRevision = s, revision
	old := g.s
	g.fishing = riverFishingUI{owner: old, selected: true, panel: fishPanelConfirm}
	g.farmPanel = riverFarmPanel{open: true, pressed: 123}
	g.held = 9
	g.moving = 1
	g.pressedHUD = 99
	if g.stepRiverRealtime(g.writeRiverObserved) {
		t.Fatal(g.realtimeView())
	}
	if g.s == old || g.fishing.owner != g.s || g.fishing.selected || g.fishing.panel != fishPanelNone || g.farmPanel.open || g.held != 0 || g.moving != -1 || g.pressedHUD != 0 {
		t.Fatal("old owner input escaped after migration")
	}
	v, rod, err := g.s.FishingStatus()
	if err != nil || !rod || v.Pending == nil || *v.Pending != *pending {
		t.Fatalf("migration lost pending catch: %+v %t %v", v, rod, err)
	}
	afterMigration := g.s
	clock.Advance(2 * time.Minute)
	if g.stepRiverRealtime(g.writeRiverObserved) || g.s == afterMigration {
		t.Fatal("catch-up did not adopt")
	}
	v, rod, err = g.s.FishingStatus()
	if err != nil || !rod || v.Pending == nil || *v.Pending != *pending {
		t.Fatalf("catch-up lost pending catch: %+v %t %v", v, rod, err)
	}
	if err := g.writeRiverObserved(g.path, g.s); err != nil {
		t.Fatal("subsequent observed save", err)
	}
	disk, err := save.OpenRiver(g.path)
	if err != nil {
		t.Fatal(err)
	}
	v, rod, err = disk.FishingStatus()
	if err != nil || !rod || v.Pending == nil || *v.Pending != *pending {
		t.Fatalf("reload lost pending catch: %+v %t %v", v, rod, err)
	}
	if _, err := g.s.FishingClaim(pending.CastID); err != nil {
		t.Fatal("legitimate pending claim", err)
	}
	if _, err := g.s.FishingClaim(pending.CastID); err == nil {
		t.Fatal("duplicate pending claim")
	}
	if err := g.writeRiverObserved(g.path, g.s); err != nil {
		t.Fatal(err)
	}
	disk, err = save.OpenRiver(g.path)
	if err != nil {
		t.Fatal(err)
	}
	v, rod, err = disk.FishingStatus()
	if err != nil || !rod || v.Pending != nil {
		t.Fatalf("claimed catch replay: %+v %t %v", v, rod, err)
	}
}
func TestMaiRealtimeDesktopPendingCatchAdoptExactlyOnce(t *testing.T) {
	for _, mode := range []string{"legacy-migration", "offline-catch-up"} {
		t.Run(mode, func(t *testing.T) {
			g, clock := newRealtimeAdapterTest(t)
			writer := func(_ string, s *r.State) error { return s.Validate() }
			if mode == "offline-catch-up" && g.stepRiverRealtime(writer) {
				t.Fatal(g.realtimeView())
			}
			maiIntroActualRod(t, g.s)
			spot, ok := g.s.FishingSpotAt(r.FishNorth)
			if !ok {
				t.Fatal("pond")
			}
			down := r.FishingInput{Facing: spot.Facing, ActionDown: true}
			if e := g.s.FishingCast(spot.ID, spot.Targets[0], down, r.FishingEasy, 1, true); e != nil {
				t.Fatal(e)
			}
			v, rod, e := g.s.FishingStatus()
			if !rod || e != nil {
				t.Fatal(e)
			}
			if e = g.s.FishingAdvance(2, r.FishingInput{Facing: spot.Facing}); e != nil {
				t.Fatal(e)
			}
			if e = g.s.FishingAdvance(v.Deadline, down); e != nil {
				t.Fatal(e)
			}
			old, rod, e := g.s.FishingStatus()
			if e != nil || !rod || old.Pending == nil {
				t.Fatal("pending", e)
			}
			cast := *old.Pending
			seq := g.s.Economy.TransactionSeq
			if mode == "offline-catch-up" {
				clock.Advance(2 * time.Minute)
			}
			if g.stepRiverRealtime(writer) {
				t.Fatal(g.realtimeView())
			}
			now, rod, e := g.s.FishingStatus()
			if !rod || e != nil || now.Pending == nil || *now.Pending != cast {
				t.Fatalf("pending durable catch lost after adopting: %v rod=%v [%+v]", e, rod, now.Pending)
			}
			event, e := g.s.FishingClaim(cast.CastID)
			if e != nil || event.Sequence != seq+1 {
				t.Fatal("claim", event, e)
			}
			if _, e = g.s.FishingClaim(cast.CastID); e == nil || g.s.Economy.TransactionSeq != seq+1 {
				t.Fatal("claim replay")
			}
			if e = g.s.Validate(); e != nil {
				t.Fatal("post-claim save", e)
			}
		})
	}
}
