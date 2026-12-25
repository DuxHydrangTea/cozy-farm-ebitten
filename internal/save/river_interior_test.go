package save

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	fx "cozyfarm.local/golang/internal/testfixture/interior"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverInteriorObservedSaveLegacyAndRelocatedHouse(t *testing.T) {
	fx.Activate(t)
	path := filepath.Join(t.TempDir(), "interior.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Version != 1 || s.Interior != nil {
		t.Fatal("legacy migration fabricated furniture")
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() || s.Version != 2 {
		t.Fatal("legacy town")
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil || !s.InTown() || s.Interior != nil || s.Version != 2 {
		t.Fatal("legacy town changed", err)
	}
	s.Player = r.TownExit().Center()
	if !s.TryTravel() {
		t.Fatal("town return")
	}
	s.Player = s.Objects[0].Door().Center()
	if !s.EnterInterior() {
		t.Fatal("enter")
	}
	minute := s.Minutes
	buy, err := s.PreviewInterior(r.InteriorRequest{Operation: r.InteriorBuy, Decor: "test.bed"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitInterior(buy); err != nil {
		t.Fatal(err)
	}
	place, err := s.PreviewInterior(r.InteriorRequest{Operation: r.InteriorPlace, Decor: "test.bed", X: 48, Y: 64})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitInterior(place); err != nil {
		t.Fatal(err)
	}
	s.MoveInterior(8, -12)
	expected := s.InteriorPosition()
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil || s.Version != r.InteriorSaveVersion || !s.InInterior() || s.InteriorPosition() != expected || s.Minutes != minute || s.Coins != 88 || s.InteriorStock("test.bed") != 0 || len(s.InteriorPlacements()) != 1 || s.InteriorPlacements()[0].ID != 1 {
		t.Fatal("inside reload", err)
	}
	if _, err = s.CommitInterior(place); !errors.Is(err, r.ErrInteriorStale) {
		t.Fatal("old placement replay", err)
	}
	s.MoveInterior(-8, 12)
	if !s.LeaveInterior() {
		t.Fatal("exit")
	}
	old := s.Objects[0].Foot
	moved := false
	for row := 45; row < 59 && !moved; row++ {
		for col := 86; col < 101; col++ {
			p := r.At(row, col)
			if p == old {
				continue
			}
			o := s.Objects[0]
			o.Foot = p
			if s.Place(o, 0, false) == "" && s.Place(o, 0, true) == "" {
				moved = true
				break
			}
		}
	}
	if !moved {
		t.Fatal("no valid move")
	}
	cur := s.Objects[0].Door().Center()
	s.Player = cur
	if !s.EnterInterior() || !s.LeaveInterior() || s.Player != cur || s.InteriorPlacements()[0].ID != 1 {
		t.Fatal("house move lost interior or old anchor")
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil || s.Player != cur || s.InteriorPlacements()[0].ID != 1 {
		t.Fatal("moved reload", err)
	}
	if !s.EnterInterior() {
		t.Fatal("reenter")
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Corrupt only local feet in a disposable wire snapshot. Loader recovers
	// inside, never rewrites/deletes a placement or changes the wallet.
	var raw r.State
	if err = json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	raw.Interior.Visit.Position = world.Vec{X: 48, Y: 64}
	b, err = json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || !s.NearInteriorExit() || !reflect.DeepEqual(s.InteriorPlacements(), raw.Interior.Placements) || s.Coins != raw.Coins {
		t.Fatal("local recovery", err)
	}
}

// The real bundled catalog has a one-time starter bed. No atlas or art
// decoder is needed for this domain/save witness, and no gameplay user save
// is read. Reclaim returns exactly one decor stock, never refund or regrant.
func TestRiverInteriorBundledStarterOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "starter.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s.Player = s.Objects[0].Door().Center()
	before := s.Coins
	if !s.EnterInterior() || len(s.InteriorPlacements()) != 1 || s.InteriorPlacements()[0].Decor != "interior.bed" || s.InteriorPlacements()[0].ID != 1 || s.Interior.NextPlacementID != 1 || s.Economy.TransactionSeq != 0 || s.Coins != before {
		t.Fatal("starter not exactly once")
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.InteriorPlacements()) != 1 || !s.LeaveInterior() || !s.EnterInterior() || len(s.InteriorPlacements()) != 1 {
		t.Fatal("starter replay")
	}
	ticket, err := s.PreviewInterior(r.InteriorRequest{Operation: r.InteriorReclaim, PlacementID: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitInterior(ticket); err != nil {
		t.Fatal(err)
	}
	if s.Coins != before || s.InteriorStock("interior.bed") != 1 || len(s.InteriorPlacements()) != 0 {
		t.Fatal("starter reclaimed as coins or lost")
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil || !s.LeaveInterior() || !s.EnterInterior() || len(s.InteriorPlacements()) != 0 || s.InteriorStock("interior.bed") != 1 || s.Interior.NextPlacementID != 1 {
		t.Fatal("reclaimed bed regenerated", err)
	}
	buy, err := s.PreviewInterior(r.InteriorRequest{Operation: r.InteriorBuy, Decor: "interior.bed"})
	if err != nil || buy.Quote().Price != 60 {
		t.Fatal("extra bed price", err)
	}
	if _, err = s.CommitInterior(buy); err != nil || s.Coins != before-60 || s.InteriorStock("interior.bed") != 2 || s.Stock[r.Bench] != 0 {
		t.Fatal("additional bed/bench ledger", err)
	}
}
