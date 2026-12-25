package desktop

import (
	"cozyfarm.local/golang/internal/save"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestTimedWorkshopFeelProgress(t *testing.T) {
	j := r.ProcessingJob{StartMinute: 1410, ReadyMinute: 1470}
	for _, tc := range []struct {
		now  int
		want float64
	}{
		{1400, 0}, {1410, 0}, {1425, .25}, {1440, .5}, {1470, 1}, {1500, 1},
	} {
		if got := timedJobProgress(j, tc.now); got != tc.want {
			t.Fatalf("minute %d: %v != %v", tc.now, got, tc.want)
		}
	}
	if got := timedJobProgress(r.ProcessingJob{}, 1); got != 0 {
		t.Fatal(got)
	}
	for row := 0; row < 2; row++ {
		x, y := timedFlightPosition(row, 0)
		if x != 1067 || y != 448 {
			t.Fatal(x, y)
		}
		x, y = timedFlightPosition(row, timedFlightTicks)
		if x != 1001 || y != 448 {
			t.Fatal(x, y)
		}
	}
}

func TestTimedWorkshopFeelRealEventsAndCancel(t *testing.T) {
	g := farmCheckGame()
	if ok, err := g.prepareTimedWorkshopQA("timed-workshop-idle"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	p, s := &g.farmPanel, g.s
	farmClick(t, g, fTimedStart)
	if p.timedEffectCount != 0 {
		t.Fatal("preview played effect")
	}
	farmClick(t, g, fTimedRecipe+1)
	if p.timedEffectCount != 0 || p.timedStart != nil {
		t.Fatal("cancel played effect")
	}
	farmClick(t, g, fTimedRecipe)
	farmClick(t, g, fTimedStart)
	farmClick(t, g, fTimedStart)
	if p.timedEffectCount != 1 || p.timedEffects[0].collect || s.BagQty(r.BerryJamItem) != 0 {
		t.Fatal("start feedback")
	}
	j := s.ProcessingJobs(p.object)[0]
	if s.Economy.TransactionSeq != p.timedEffects[0].sequence {
		t.Fatal("not committed event")
	}
	i := p.object
	g.farmActivate(fClose)
	g.advanceTimedWorkshopFeel()
	s.Advance(60)
	g.advanceTimedWorkshopFeel()
	key := timedReadyKey{timedStationKey(s, i), j.ID}
	if g.timedFeel.ready[key] != timedReadyTicks {
		t.Fatal("live finish missed")
	}
	g.openFarmPanel(farmWorkshop, i)
	g.farmActivate(fTimedToggle)
	g.advanceTimedWorkshopFeel()
	if g.timedFeel.ready[key] != timedReadyTicks-1 {
		t.Fatal("ready pulse not ticking")
	}
	farmClick(t, g, fTimedCollect)
	if p.timedEffectCount != 0 || p.timedCollect == nil {
		t.Fatal("collect preview played effect")
	}
	farmClick(t, g, fTimedRecipe+1)
	if p.timedEffectCount != 0 || p.timedCollect != nil {
		t.Fatal("collect cancel played effect")
	}
	farmClick(t, g, fTimedCollect)
	farmClick(t, g, fTimedCollect)
	if p.timedEffectCount != 1 || !p.timedEffects[0].collect || p.timedEffects[0].quantity != 1 || s.BagQty(r.BerryJamItem) != 1 {
		t.Fatal("collect feedback")
	}
	fx := p.timedEffects[0]
	ev := r.EconomyEvent{Sequence: fx.sequence, Transaction: r.EconomyTransaction{Outputs: j.Outputs, EventKind: r.EventItemProcessed, SourceID: "process:" + key.station + ":1:collect"}}
	g.timedCommitFeel(ev, j, 0, true)
	g.farmActivate(fTimedCollect)
	if p.timedEffectCount != 1 || s.BagQty(r.BerryJamItem) != 1 || g.timedFeel.ready[key] != 0 {
		t.Fatal("duplicate/replayed collect")
	}
	minute := s.Minutes
	for range timedFlightTicks {
		g.advanceTimedWorkshopFeel()
	}
	if p.timedEffectCount != 0 || s.Minutes != minute {
		t.Fatal("animation expired incorrectly or advanced time")
	}
	g.farmActivate(fClose)
	g.openFarmPanel(farmWorkshop, i)
	g.farmActivate(fTimedToggle)
	g.timedCommitFeel(ev, j, 0, true)
	if p.timedEffectCount != 0 {
		t.Fatal("reopen replayed event")
	}
}

func TestTimedWorkshopFeelFullAndRapidCollect(t *testing.T) {
	g := farmCheckGame()
	if ok, err := g.prepareTimedWorkshopQA("timed-workshop-queue-running"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	p, s := &g.farmPanel, g.s
	s.Advance(345)
	for range timedLoadTicks {
		g.advanceTimedWorkshopFeel()
	}
	i := p.object
	bag := s.Economy.Bag
	s.Economy.Bag = map[r.FarmItem]int{r.StoneItem: r.BagSlots * r.StackLimit}
	seq := s.Economy.TransactionSeq
	g.farmActivate(fTimedCollect)
	if p.timedEffectCount != 0 || len(s.ProcessingJobs(i)) != 2 || s.Economy.TransactionSeq != seq {
		t.Fatal("full bag emitted/spent")
	}
	s.Economy.Bag = bag
	farmClick(t, g, fTimedCollect)
	s.Economy.Bag = map[r.FarmItem]int{r.StoneItem: r.BagSlots * r.StackLimit}
	g.farmActivate(fTimedCollect)
	if p.timedEffectCount != 0 || len(s.ProcessingJobs(i)) != 2 || s.Economy.TransactionSeq != seq {
		t.Fatal("stale/full confirm emitted/spent")
	}
	s.Economy.Bag = bag
	farmClick(t, g, fTimedCollect)
	farmClick(t, g, fTimedCollect)
	for range 4 {
		g.advanceTimedWorkshopFeel()
	}
	farmClick(t, g, fTimedCollect)
	farmClick(t, g, fTimedCollect)
	if p.timedEffectCount != 2 || !p.timedEffects[0].collect || !p.timedEffects[1].collect || p.timedEffects[0].sequence == p.timedEffects[1].sequence || len(s.ProcessingJobs(i)) != 0 || s.BagQty(r.BerryJamItem) != 5 || s.BagQty(r.FruitJuiceItem) != 1 {
		t.Fatal("rapid collect")
	}
	chips, n := g.timedWorkshopFlightChips()
	if n != 2 || chips[0].fx.item != r.BerryJamItem || chips[0].fx.quantity != 5 || chips[1].fx.item != r.FruitJuiceItem || chips[1].fx.quantity != 1 || chips[0].fx.row != 0 || chips[1].fx.row != 0 {
		t.Fatal("distinct rapid receipts not shown")
	}
	for tick := 0; tick < timedFlightTicks-4; tick++ {
		chips, n = g.timedWorkshopFlightChips()
		if n != 2 || chips[0].x+timedFlightChipWidth+timedFlightChipGap > chips[1].x+.001 {
			t.Fatalf("receipt overlap tick %d: %v", tick, chips)
		}
		g.advanceTimedWorkshopFeel()
	}
	chips, n = g.timedWorkshopFlightChips()
	if n != 1 || chips[0].fx.item != r.FruitJuiceItem {
		t.Fatal("old receipt did not expire independently")
	}
	farmClick(t, g, fTimedToggle)
	if p.timedEffectCount != 0 {
		t.Fatal("toggle left effects")
	}
}

func TestTimedWorkshopFeelReadyOnLoadDoesNotPulse(t *testing.T) {
	source := farmCheckGame()
	if ok, err := source.prepareTimedWorkshopQA("timed-workshop-ready"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	// A newly opened game builds its presentation baseline from durable state.
	path := filepath.Join(t.TempDir(), "river.json")
	foot := source.s.Objects[source.farmPanel.object].Foot
	if err := save.SaveRiver(path, source.s); err != nil {
		t.Fatal(err)
	}
	loaded, err := save.OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	g := &riverGame{s: loaded}
	g.openFarmPanel(farmWorkshop, loaded.Index(foot))
	g.farmActivate(fTimedToggle)
	g.advanceTimedWorkshopFeel()
	if len(g.timedFeel.ready) != 0 || g.farmPanel.timedEffectCount != 0 {
		t.Fatal("load replayed ready or collect")
	}
	farmClick(t, g, fTimedCollect)
	farmClick(t, g, fTimedCollect)
	if g.farmPanel.timedEffectCount != 1 {
		t.Fatal("real collect after loading must animate")
	}
	if err := save.SaveRiver(path, g.s); err != nil {
		t.Fatal(err)
	}
	loaded, err = save.OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	g = &riverGame{s: loaded}
	g.openFarmPanel(farmWorkshop, loaded.Index(foot))
	g.farmActivate(fTimedToggle)
	g.advanceTimedWorkshopFeel()
	if g.farmPanel.timedEffectCount != 0 || len(g.timedFeel.ready) != 0 || loaded.BagQty(r.BerryJamItem) != 5 {
		t.Fatal("saved collection replayed")
	}
	// A different State must clear presentation, even with same minute.
	g.timedFeel.ready = map[timedReadyKey]int{{"station:1", 1}: 10}
	g.s = r.New()
	g.advanceTimedWorkshopFeel()
	if len(g.timedFeel.ready) != 0 || g.farmPanel.timedEffectCount != 0 {
		t.Fatal("owner switch leaked effects")
	}
}

func TestTimedWorkshopFeelCaptureScenes(t *testing.T) {
	for _, scene := range []string{"progress", "pulse", "flight", "rapid", "rapid-early", "rapid-late", "rapid-last"} {
		t.Run(scene, func(t *testing.T) {
			g := farmCheckGame()
			if ok, err := g.prepareTimedWorkshopQA("timed-workshop-polish-" + scene); !ok || err != nil {
				t.Fatal(ok, err)
			}
			p := &g.farmPanel
			jobs := g.s.ProcessingJobs(p.object)
			switch scene {
			case "progress":
				if len(jobs) != 1 || timedJobProgress(jobs[0], g.s.Minutes) != .5 || p.timedEffectCount != 0 {
					t.Fatal("not half done")
				}
			case "pulse":
				if len(jobs) != 1 || g.timedFeel.ready[timedReadyKey{timedStationKey(g.s, p.object), jobs[0].ID}] != 18 {
					t.Fatal("missing live pulse")
				}
			case "rapid", "rapid-early", "rapid-late", "rapid-last":
				chips, n := g.timedWorkshopFlightChips()
				if n != 2 || chips[0].fx.row != 0 || chips[1].fx.row != 0 || chips[0].fx.item != r.BerryJamItem || chips[1].fx.item != r.FruitJuiceItem || chips[0].fx.quantity != 5 || chips[1].fx.quantity != 1 || chips[0].fx.age-chips[1].fx.age != 4 || len(jobs) != 0 {
					t.Fatal("invalid rapid capture")
				}
				if scene == "rapid-late" && chips[0].fx.age != 25 || scene == "rapid-last" && chips[0].fx.age != 29 {
					t.Fatal("incorrect late fixture")
				}
				if chips[0].x+timedFlightChipWidth+timedFlightChipGap > chips[1].x+.001 {
					t.Fatal("rapid capture chip overlap")
				}
			case "flight":
				if len(jobs) != 0 || p.timedEffectCount != 2 || !p.timedEffects[1].collect || p.timedEffects[1].age != 12 {
					t.Fatal("missing committed flight")
				}
			}
		})
	}
}

func TestTimedWorkshopFeelReducedMotion(t *testing.T) {
	g := farmCheckGame()
	g.ui = &Game{reduced: true}
	if ok, err := g.prepareTimedWorkshopQA("timed-workshop-polish-flight"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if g.farmPanel.timedEffectCount != 0 || len(g.timedFeel.ready) != 0 || g.s.BagQty(r.BerryJamItem) != 5 {
		t.Fatal("reduced motion changed transaction or animated")
	}
}

// Prove the chip rectangles cannot intersect, even for same-frame input
// or different queue rows. Check every feasible simultaneous age pair.
func TestTimedWorkshopFlightChipPacking(t *testing.T) {
	for oldRow := 0; oldRow < 2; oldRow++ {
		for newRow := 0; newRow < 2; newRow++ {
			for oldAge := 0; oldAge < timedFlightTicks; oldAge++ {
				for newAge := 0; newAge <= oldAge; newAge++ {
					chips := []timedFlightChip{{fx: timedWorkshopActionFX{row: oldRow, age: oldAge, item: r.BerryJamItem, quantity: 5}}, {fx: timedWorkshopActionFX{row: newRow, age: newAge, item: r.FruitJuiceItem, quantity: 1}}}
					layoutTimedFlightChips(chips)
					x, y := timedFlightPosition(newRow, newAge)
					for _, chip := range chips {
						if chip.x-17 < 746 || chip.x+48 > 1131 || chip.y-17 <= 430 || chip.y+17 >= 468 {
							t.Fatalf("receipt covers card/control at %d/%d: %+v", oldAge, newAge, chip)
						}
					}
					if chips[1].x != x || chips[1].y != y || chips[0].x+timedFlightChipWidth+timedFlightChipGap > chips[1].x+.001 || chips[0].fx.quantity != 5 || chips[1].fx.quantity != 1 {
						t.Fatalf("overlap or mutated identity: %+v", chips)
					}
				}
			}
		}
	}
	// Bounded capacity rehearsal: four simultaneous chips remain on panel.
	chips := make([]timedFlightChip, 4)
	for i := range chips {
		chips[i].fx.age = timedFlightTicks - 1
	}
	layoutTimedFlightChips(chips)
	for i, c := range chips {
		if c.x-17 < 746 || c.x+48 > 1131 || c.y-17 <= 430 || c.y+17 >= 468 {
			t.Fatalf("chip outside readable panel: %v", c)
		}
		if i > 0 && chips[i-1].x+timedFlightChipWidth+timedFlightChipGap > c.x+.001 {
			t.Fatal("four-chip collision")
		}
	}
}

// A pulse already shown to the player is transient presentation, not a
// pending notification to replay when a panel or motion setting changes.
func TestTimedWorkshopFeelSettlesVisiblePulse(t *testing.T) {
	for _, name := range []string{"close", "instant-tab", "reduced-motion", "save-modal"} {
		t.Run(name, func(t *testing.T) {
			g := farmCheckGame()
			if ok, err := g.prepareTimedWorkshopQA("timed-workshop-polish-pulse"); !ok || err != nil {
				t.Fatal(ok, err)
			}
			i := g.farmPanel.object
			j := g.s.ProcessingJobs(i)[0]
			key := timedReadyKey{timedStationKey(g.s, i), j.ID}
			if g.timedFeel.ready[key] != 18 {
				t.Fatal("fixture must have an already-visible pulse", g.timedFeel.ready[key])
			}
			minute, seq, qty := g.s.Minutes, g.s.Economy.TransactionSeq, g.s.BagQty(r.BerryJamItem)
			switch name {
			case "close":
				g.farmActivate(fClose)
			case "instant-tab":
				g.farmActivate(fTimedToggle)
			case "reduced-motion":
				g.ui = &Game{reduced: true}
			case "save-modal":
				g.saveExit.open = true
			}
			for range timedReadyTicks + 1 {
				g.advanceTimedWorkshopFeel()
			}
			switch name {
			case "close":
				g.openFarmPanel(farmWorkshop, i)
				g.farmActivate(fTimedToggle)
			case "instant-tab":
				g.farmActivate(fTimedToggle)
			case "reduced-motion":
				g.ui.reduced = false
			case "save-modal":
				g.saveExit.open = false
			}
			g.advanceTimedWorkshopFeel()
			if n := g.timedFeel.ready[key]; n != 0 {
				t.Fatalf("old pulse replayed after %s: %d ticks", name, n)
			}
			if g.s.Minutes != minute || g.s.Economy.TransactionSeq != seq || g.s.BagQty(r.BerryJamItem) != qty || len(g.s.ProcessingJobs(i)) != 1 {
				t.Fatal("settling presentation changed gameplay")
			}
		})
	}
}

func TestTimedWorkshopFeelUnseenPulseAndReducedMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		g := farmCheckGame()
		if ok, err := g.prepareTimedWorkshopQA("timed-workshop-queue-running"); !ok || err != nil {
			t.Fatal(ok, err)
		}
		i := g.farmPanel.object
		j := g.s.ProcessingJobs(i)[0]
		key := timedReadyKey{timedStationKey(g.s, i), j.ID}
		g.farmActivate(fClose)
		g.advanceTimedWorkshopFeel()
		g.s.Advance(345)
		g.advanceTimedWorkshopFeel()
		for range timedReadyTicks + 1 {
			g.advanceTimedWorkshopFeel()
		}
		if g.timedFeel.ready[key] != timedReadyTicks {
			t.Fatal("unseen live finish should wait for first view")
		}
		if reduced {
			g.ui = &Game{reduced: true}
			g.advanceTimedWorkshopFeel()
		}
		g.openFarmPanel(farmWorkshop, i)
		g.farmActivate(fTimedToggle)
		g.advanceTimedWorkshopFeel()
		if reduced {
			g.ui.reduced = false
			g.advanceTimedWorkshopFeel()
			if len(g.timedFeel.ready) != 0 {
				t.Fatal("reduced motion replayed an earlier notification")
			}
		} else if g.timedFeel.ready[key] != timedReadyTicks-1 {
			t.Fatal("first view lost pending pulse")
		}
	}
}

// Manual F5 uses the normal observed-save path while a real receipt is
// still in flight. The durable claim persists, not its presentation.
func TestTimedWorkshopFeelF5CommittedReceipt(t *testing.T) {
	g := farmCheckGame()
	if ok, err := g.prepareTimedWorkshopQA("timed-workshop-polish-flight"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if g.farmPanel.timedEffectCount == 0 {
		t.Fatal("fixture missing committed FX")
	}
	seq := g.s.Economy.TransactionSeq
	foot := g.s.Objects[g.farmPanel.object].Foot
	g.path = filepath.Join(t.TempDir(), "river.json")
	_, rev, err := save.OpenRiverObserved(g.path)
	if err != nil {
		t.Fatal(err)
	}
	g.saveRevision = rev
	_, stop, err := g.beginRiverSaveFrame(true, false, g.writeRiverObserved)
	if stop || err != nil || g.saveNotice.failed {
		t.Fatal("F5 failed", stop, err, g.saveNotice)
	}
	loaded, _, err := save.OpenRiverObserved(g.path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.BagQty(r.BerryJamItem) != 5 || loaded.Economy.TransactionSeq != seq {
		t.Fatal("saved claim differs from committed receipt")
	}
	reopened := &riverGame{s: loaded}
	reopened.openFarmPanel(farmWorkshop, loaded.Index(foot))
	reopened.farmActivate(fTimedToggle)
	reopened.advanceTimedWorkshopFeel()
	if reopened.farmPanel.timedEffectCount != 0 || len(reopened.timedFeel.ready) != 0 {
		t.Fatal("F5 persisted cosmetic motion")
	}
}

// Check the rail against the actual pointer targets during two real
// collections; starting another batch remains responsive while chips fly.
func TestTimedWorkshopFeelRailControls(t *testing.T) {
	g := farmCheckGame()
	if ok, err := g.prepareTimedWorkshopQA("timed-workshop-polish-rapid-early"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	for range timedFlightTicks {
		chips, n := g.timedWorkshopFlightChips()
		for _, chip := range chips[:n] {
			for _, b := range g.farmButtons() {
				if chip.x-17 < float64(b.b.x+b.b.w) && chip.x+48 > float64(b.b.x) && chip.y-17 < float64(b.b.y+b.b.h) && chip.y+17 > float64(b.b.y) {
					t.Fatalf("rail receipt overlaps control %d, age %d", b.id, chip.fx.age)
				}
			}
		}
		g.advanceTimedWorkshopFeel()
	}
	g = farmCheckGame()
	if ok, err := g.prepareTimedWorkshopQA("timed-workshop-polish-rapid-early"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	g.s.Economy.Bag[r.ProduceItem(r.CropPurpleBerry)] = 10
	farmClick(t, g, fTimedRecipe)
	seq := g.s.Economy.TransactionSeq
	farmClick(t, g, fTimedStart)
	if g.s.Economy.TransactionSeq != seq || g.farmPanel.timedStart == nil {
		t.Fatal("active receipt blocked fresh preview")
	}
	farmClick(t, g, fTimedStart)
	if g.s.Economy.TransactionSeq != seq+1 || len(g.s.ProcessingJobs(g.farmPanel.object)) != 1 {
		t.Fatal("active receipt blocked or duplicated commit")
	}
}
