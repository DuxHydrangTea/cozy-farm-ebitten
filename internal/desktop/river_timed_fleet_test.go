package desktop

import (
	"bytes"
	"encoding/json"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func placeFleetTestStation(t *testing.T, g *riverGame, kind r.Kind) int {
	t.Helper()
	s := g.s
	s.Stock[kind]++
	for row := 53; row <= 91; row++ {
		for col := 60; col <= 135; col++ {
			o := r.Object{Kind: kind, Foot: r.At(row, col)}
			if s.Place(o, -1, false) != "" {
				continue
			}
			if s.Place(o, -1, true) != "" {
				t.Fatal("placement changed after preview")
			}
			return s.Index(o.Foot)
		}
	}
	t.Fatal("no placeable test station")
	return -1
}

func fleetSaveBytes(t *testing.T, s *r.State) []byte {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTimedFleetOverviewReadOnlyAndPaging(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	first := placeFleetTestStation(t, g, r.Mill)
	for _, k := range []r.Kind{r.Windmill, r.Mill, r.Windmill, r.Mill} {
		placeFleetTestStation(t, g, k)
	}
	s.Stock[r.Mill] = 4 // Purchased and unplaced stock must never count as a lane.
	s.Player = s.Objects[first].Door().Center()
	s.Economy.Bag[r.ProduceItem(r.CropPurpleBerry)] = 4
	g.openFarmPanel(farmWorkshop, first)
	farmClick(t, g, fTimedToggle)
	farmClick(t, g, fTimedStart)
	if g.farmPanel.timedStart == nil {
		t.Fatal("expected pending local preview")
	}
	before := fleetSaveBytes(t, s)
	farmClick(t, g, fTimedFleet)
	if !g.farmPanel.timedFleetOpen || g.farmPanel.timedStart != nil {
		t.Fatal("fleet must cancel pending local preview")
	}
	view := s.ProcessingFleet()
	if view.Mill.Placed != 3 || view.Windmill.Placed != 2 || len(view.Stations) != 5 || view.Mill.Free != 6 || view.Windmill.Free != 4 {
		t.Fatalf("unexpected fleet: %+v", view)
	}
	if timedFleetPageCount(len(view.Stations)) != 2 {
		t.Fatal("paging")
	}
	farmClick(t, g, fTimedFleetNext)
	if g.farmPanel.timedFleetPage != 1 {
		t.Fatal("next page")
	}
	g.farmPage(-1)
	if g.farmPanel.timedFleetPage != 0 {
		t.Fatal("keyboard page")
	}
	// Hidden actions cannot start or collect even when directly invoked.
	g.farmActivate(fTimedStart)
	g.farmActivate(fTimedCollect)
	g.farmActivate(fAct)
	if !bytes.Equal(before, fleetSaveBytes(t, s)) {
		t.Fatal("overview mutated durable state")
	}
	farmClick(t, g, fTimedFleet)
	if g.farmPanel.timedFleetOpen || !g.farmPanel.timedOpen || g.farmPanel.timedStart != nil {
		t.Fatal("return to timed local screen")
	}
	farmClick(t, g, fTimedStart)
	farmClick(t, g, fTimedStart)
	if len(s.ProcessingJobs(first)) != 1 || s.BagQty(r.ProduceItem(r.CropPurpleBerry)) != 2 {
		t.Fatal("local start after return")
	}
	g.openFarmPanel(farmWorkshop, -1)
	before = fleetSaveBytes(t, s)
	farmClick(t, g, fTimedFleet)
	if !g.farmPanel.timedFleetOpen || g.farmPanel.timedOpen {
		t.Fatal("global journal can see read-only fleet")
	}
	view = s.ProcessingFleet()
	if view.Mill.Working != 1 || view.Mill.Free != 5 || view.Windmill.Working != 0 {
		t.Fatal("fleet doesn't reflect placed local job", view)
	}
	g.farmActivate(fTimedStart)
	if !bytes.Equal(before, fleetSaveBytes(t, s)) {
		t.Fatal("global overview started remote job")
	}
}
