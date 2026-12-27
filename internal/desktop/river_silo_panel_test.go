package desktop

import (
	"bytes"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"testing"
)

func siloUISnapshot(t *testing.T, s *r.State) []byte {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Uses a synthetic placed marker to isolate the modal; the common lane
// runs real geometry, stock and V7 save tests with the actual registry.
func TestSiloPanelReviewAndExactTransfers(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	s.Silo = &r.SiloReserve{}
	i := len(s.Objects)
	var foot r.Cell
	found := false
	for row := 80; row <= 99 && !found; row++ {
		for col := 120; col <= 150; col++ {
			c := r.At(row, col)
			if s.Index(c) < 0 && s.Fits(c.Add(1, 0).Center()) {
				foot = c
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no clear service tile")
	}
	s.Objects = append(s.Objects, r.Object{Kind: r.Silo, Foot: foot})
	s.Player = s.Objects[i].Door().Center()
	if !g.openSiloPanel(i) {
		t.Fatal("local silo open")
	}
	before := siloUISnapshot(t, s)
	g.activateSilo(siloDeposit5)
	if g.siloPanel.ticket == nil || g.siloPanel.focus != siloCancel || !bytes.Equal(before, siloUISnapshot(t, s)) {
		t.Fatal("preview mutated or unsafe focus")
	}
	g.activateSilo(siloCancel)
	if g.siloPanel.ticket != nil || !bytes.Equal(before, siloUISnapshot(t, s)) {
		t.Fatal("cancel changed state")
	}
	g.activateSilo(siloDeposit5)
	g.activateSilo(siloConfirm)
	if s.Silo.Rations != 5 || s.BagQty(r.RationItem) != 4 {
		t.Fatal("deposit wrong")
	}
	after := siloUISnapshot(t, s)
	g.activateSilo(siloConfirm)
	g.activateSilo(siloDeposit5) // only 4 remain; never partially send
	if g.siloPanel.ticket != nil || !bytes.Equal(after, siloUISnapshot(t, s)) {
		t.Fatal("repeat/disabled button changed state")
	}
	g.activateSilo(siloWithdrawMax)
	g.activateSilo(siloConfirm)
	if s.Silo.Rations != 0 || s.BagQty(r.RationItem) != 9 {
		t.Fatal("withdraw mismatch")
	}
	g.activateSilo(siloAuto)
	g.interruptSiloInput()
	before = siloUISnapshot(t, s)
	g.activateSilo(siloConfirm)
	if s.Silo.Auto || !bytes.Equal(before, siloUISnapshot(t, s)) {
		t.Fatal("interrupted quote committed")
	}
	g.activateSilo(siloAuto)
	g.activateSilo(siloConfirm)
	if !s.Silo.Auto {
		t.Fatal("confirmed toggle not saved")
	}
	g.activateSilo(siloDeposit1)
	// Even a one-pixel relocation inside service range invalidates the
	// modal, not merely its ticket: no action can be issued against the
	// previous interaction after a movement/teleport.
	s.Player.X++
	if !s.SiloView(i).Near {
		t.Fatal("fixture should remain locally in range")
	}
	before = siloUISnapshot(t, s)
	g.activateSilo(siloConfirm)
	if g.siloPanel.open || !bytes.Equal(before, siloUISnapshot(t, s)) {
		t.Fatal("movement kept stale modal open or committed")
	}
	// A genuinely remote player cannot open or confirm a silo transaction.
	door := s.Objects[i].Door().Center()
	remote := false
	for row := 80; row <= 99 && !remote; row++ {
		for col := 120; col <= 150; col++ {
			v := r.At(row, col).Center()
			if world.Dist2(v, door) > 25*25 && s.Fits(v) {
				s.Player = v
				remote = true
				break
			}
		}
	}
	if !remote || world.Dist2(s.Player, door) <= 25*25 || s.SiloView(i).Near {
		t.Fatal("no measured remote fit point")
	}
	before = siloUISnapshot(t, s)
	if g.openSiloPanel(i) {
		t.Fatal("remote silo opened")
	}
	g.activateSilo(siloConfirm)
	if g.siloPanel.open || !bytes.Equal(before, siloUISnapshot(t, s)) {
		t.Fatal("remote commit accepted")
	}
}

func TestSiloPreviewCoverageAndUnits(t *testing.T) {
	g := farmCheckGame()
	g.build = true
	g.preview = r.Object{Kind: r.Silo, Foot: r.At(90, 130)}
	g.s.Objects = append(g.s.Objects, r.Object{Kind: r.Coop, Foot: r.At(90, 106), Herd: []r.Animal{{ID: 99}}}, r.Object{Kind: r.Barn, Foot: r.At(90, 105), Herd: []r.Animal{{ID: 100}}})
	if got := g.siloPreviewSummary(); got != "Vùng 24 ô · 1 chuồng · 1 con" {
		t.Fatalf("24 vs 25: %q", got)
	}
	if got := siloDaysLine(r.SiloView{Reserve: 120, CoveredHerd: 12}); got != "Dự trữ riêng: đủ 10 ngày cho 12 con" {
		t.Fatal(got)
	}
	if got := siloDaysLine(r.SiloView{Reserve: 120}); got != "Không có đàn trong vùng phục vụ." {
		t.Fatal(got)
	}
}
