package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverMotionPersistentV1ThroughV5(t *testing.T) {
	for _, version := range []int{1, 2, 3, 4, 5} {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			g := farmCheckGame()
			g.ui = &Game{font: riverMetricsTestFont(t), riverMetrics: &riverTextMetrics{}}
			switch version {
			case 2:
				g.s.Player = r.FarmTownGate().Center()
				if !g.travelTown() {
					t.Fatal("town")
				}
			case 3:
				g.s.Player = g.s.Objects[0].Door().Center()
				if !g.s.EnterInterior() {
					t.Fatal("interior")
				}
			case 4:
				if err := g.prepareRiverFarmQAScene("affinity-receipt"); err != nil {
					t.Fatal(err)
				}
				g.closeAffinity(false)
			case 5:
				if err := g.prepareRiverFarmQAScene("garden-partial"); err != nil {
					t.Fatal(err)
				}
				g.closeGardenBoard()
			}
			if g.s.Version != version {
				t.Fatalf("fixture v%d", g.s.Version)
			}
			base := t.TempDir()
			folder := filepath.Join(base, "CozyFarmGolang")
			if err := os.MkdirAll(folder, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(folder, "river-v1.json")
			if err := save.SaveRiver(path, g.s); err != nil {
				t.Fatal(err)
			}
			disk, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			before, err := json.Marshal(g.s)
			if err != nil {
				t.Fatal(err)
			}
			g.motion = newNativeRiverMotionPreference(base, true)
			g.riverHelpFrame(true, false)
			in := riverMotionInput{active: true, focused: true, viewport: [2]int{960, 600}}
			for _, want := range []bool{true, false, true} {
				g.processRiverMotionHelp(in)
				tap := in
				tap.toggleTap = true
				tap.toggleDown = true
				if !g.processRiverMotionHelp(tap) {
					t.Fatal("fresh toggle not applied")
				}
				got, err := os.ReadFile(path)
				if err != nil || !bytes.Equal(got, disk) {
					t.Fatal("preference rewrote progress", err)
				}
				current, err := json.Marshal(g.s)
				if err != nil || !bytes.Equal(before, current) || g.ui.reduced != want {
					t.Fatal("preference changed state", err)
				}
				if again := newNativeRiverMotionPreference(base, true); again.reduced != want {
					t.Fatal("reload setting")
				}
				s, err := save.OpenRiver(path)
				if err != nil || s.Version != version {
					t.Fatal("reload progress", err)
				}
			}
		})
	}
}
func TestRiverMotionRealKitchenReceiptStaticNoReplay(t *testing.T) {
	g := farmCheckGame()
	g.ui = &Game{font: riverMetricsTestFont(t), riverMetrics: &riverTextMetrics{}}
	if err := g.prepareRiverFarmQAScene("kitchen-ready"); err != nil {
		t.Fatal(err)
	}
	// Start from the actual visual option helper; real kitchen claim below.
	p := newNativeRiverMotionPreference(t.TempDir(), false)
	p.toggle()
	g.applyRiverMotion(&p)
	if !g.ui.reduced {
		t.Fatal("toggle did not apply")
	}
	seq := g.s.Economy.TransactionSeq
	count := g.s.BagQty(r.OmeletteItem)
	g.kitchenActivate(kitchenCollect)
	if g.kitchenPanel.ticket == nil {
		t.Fatal("no real claim preview")
	}
	before := g.beginOriginalFX(true)
	g.kitchenActivate(kitchenConfirm)
	g.endOriginalFX(before, true)
	if g.s.Economy.TransactionSeq != seq+1 || g.s.BagQty(r.OmeletteItem) != count+5 || g.originalFX.discoveryLife != 30 || g.kitchenPanel.message == "" {
		t.Fatalf("actual claim/receipt: seq %d→%d, bag %d→%d, life=%d msg=%q", seq, g.s.Economy.TransactionSeq, count, g.s.BagQty(r.OmeletteItem), g.originalFX.discoveryLife, g.kitchenPanel.message)
	}
	for i := 0; i < 20; i++ {
		idx, ok := originalFXFrame("discovery_twinkle", i, g.originalFXReduced())
		if !ok || idx != -1 {
			t.Fatal("nonstatic feedback")
		}
	}
	receipt := g.kitchenPanel.message
	saved, _ := json.Marshal(g.s)
	p.toggle()
	g.applyRiverMotion(&p)
	after, _ := json.Marshal(g.s)
	if g.ui.reduced || !bytes.Equal(saved, after) || g.kitchenPanel.message != receipt || g.originalFX.discoveryLife != 0 {
		t.Fatal("toggle replayed/lost receipt/state")
	}
	b := g.beginOriginalFX(true)
	g.endOriginalFX(b, true)
	if g.originalFX.discoveryLife != 0 {
		t.Fatal("old cue replayed")
	}
}
