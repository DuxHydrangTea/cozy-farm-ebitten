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
		if x != 782 || y != 310+77*float64(row) {
			t.Fatal(x, y)
		}
		x, y = timedFlightPosition(row, timedFlightTicks)
		if x != 650 || y < 118.99 || y > 119.01 {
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
	farmClick(t, g, fTimedCollect)
	farmClick(t, g, fTimedCollect)
	if p.timedEffectCount != 2 || !p.timedEffects[0].collect || !p.timedEffects[1].collect || p.timedEffects[0].sequence == p.timedEffects[1].sequence || len(s.ProcessingJobs(i)) != 0 || s.BagQty(r.BerryJamItem) != 5 || s.BagQty(r.FruitJuiceItem) != 1 {
		t.Fatal("rapid collect")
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
	for _, scene := range []string{"progress", "pulse", "flight"} {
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
