package desktop

import (
	"bytes"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestTimedWorkshopUIFlowAndConfirm(t *testing.T) {
	g := farmCheckGame()
	s := g.s
	s.Stock[r.Mill] = 1
	i := -1
	for row := 53; row <= 76 && i < 0; row++ {
		for col := 72; col <= 121; col++ {
			o := r.Object{Kind: r.Mill, Foot: r.At(row, col)}
			if !s.Fits(o.Door().Center()) || s.Place(o, -1, false) != "" || s.Place(o, -1, true) != "" {
				continue
			}
			i = s.Index(o.Foot)
			s.Player = o.Door().Center()
			break
		}
	}
	if i < 0 {
		t.Fatal("no mill")
	}
	g.openFarmPanel(farmWorkshop, i)
	s.Economy.Bag[r.ProduceItem(r.CropPurpleBerry)] = 2
	farmClick(t, g, fTimedToggle)
	if !g.farmPanel.timedOpen {
		t.Fatal("open timed")
	}
	farmClick(t, g, fTimedStart)
	if g.farmPanel.timedStart == nil || s.BagQty(r.ProduceItem(r.CropPurpleBerry)) != 2 {
		t.Fatal("preview changed bag")
	}
	farmClick(t, g, fTimedRecipe+1)
	if g.farmPanel.timedStart != nil {
		t.Fatal("recipe change must cancel")
	}
	farmClick(t, g, fTimedRecipe)
	farmClick(t, g, fTimedStart)
	farmClick(t, g, fTimedStart)
	if s.BagQty(r.ProduceItem(r.CropPurpleBerry)) != 0 || len(s.ProcessingJobs(i)) != 1 {
		t.Fatal("start")
	}
	g.farmActivate(fClose)
	s.Advance(60)
	g.openFarmPanel(farmWorkshop, i)
	farmClick(t, g, fTimedToggle)
	farmClick(t, g, fTimedCollect)
	if s.BagQty(r.BerryJamItem) != 0 || g.farmPanel.timedCollect == nil {
		t.Fatal("collect preview")
	}
	farmClick(t, g, fTimedCollect)
	if s.BagQty(r.BerryJamItem) != 1 || len(s.ProcessingJobs(i)) != 0 {
		t.Fatal("collect")
	}
	g.farmActivate(fTimedCollect)
	if s.BagQty(r.BerryJamItem) != 1 {
		t.Fatal("duplicate collect")
	}
	farmClick(t, g, fTimedToggle)
	if g.farmPanel.timedOpen {
		t.Fatal("return instant workshop")
	}
}

func TestTimedWorkshopReviewScenesAndQueueTime(t *testing.T) {
	for _, suffix := range []string{"juice-ready", "queue-preview", "queue-running", "queue-second"} {
		t.Run(suffix, func(t *testing.T) {
			g := farmCheckGame()
			matched, err := g.prepareTimedWorkshopQA("timed-workshop-" + suffix)
			if !matched || err != nil {
				t.Fatalf("scene: %v %v", matched, err)
			}
			if suffix == "queue-preview" {
				ticket := g.farmPanel.timedStart
				if ticket == nil {
					t.Fatal("missing queued preview")
				}
				want := "Bắt đầu Ngày 1 · 11:00 · Xong Ngày 1 · 11:45"
				if got := processingSchedule(ticket.Job()); got != want {
					t.Fatalf("preview schedule %q != %q", got, want)
				}
				if !strings.Contains(g.farmPanel.message, want) {
					t.Fatal("confirmation missing exact schedule")
				}
				if g.s.BagQty(r.ProduceItem(r.CropApple)) != 10 {
					t.Fatal("preview spent apples")
				}
			}
		})
	}
}

func TestTimedWorkshopSaveExitDisarmsOldConfirm(t *testing.T) {
	for _, action := range []string{"start", "collect", "legacy"} {
		for _, modal := range []string{"failed-save", "quit-confirm"} {
			t.Run(action+"/"+modal, func(t *testing.T) {
				g := farmCheckGame()
				if ok, err := g.prepareTimedWorkshopQA("timed-workshop-idle"); !ok || err != nil {
					t.Fatal(ok, err)
				}
				s := g.s
				i := g.farmPanel.object
				berry := r.ProduceItem(r.CropPurpleBerry)
				s.Economy.Bag[berry] = 2
				id := fTimedStart
				if action == "collect" {
					farmClick(t, g, fTimedStart)
					farmClick(t, g, fTimedStart)
					g.farmActivate(fClose)
					s.Advance(60)
					g.openFarmPanel(farmWorkshop, i)
					farmClick(t, g, fTimedToggle)
					id = fTimedCollect
				} else if action == "legacy" {
					farmClick(t, g, fTimedToggle)
					id = fLegacyStart
				}
				farmClick(t, g, id) // preview, not commit
				var x, y int
				found := false
				for _, b := range g.farmButtons() {
					if b.id == id {
						x, y = b.b.x+b.b.w/2, b.b.y+b.b.h/2
						found = true
						break
					}
				}
				if !found {
					t.Fatal("confirmation missing")
				}
				g.farmPointer(x, y, true, false)
				before, err := json.Marshal(s)
				if err != nil {
					t.Fatal(err)
				}
				g.path = filepath.Join(t.TempDir(), "synthetic.json")
				writer := func(string, *r.State) error { return errors.New("test save failure") }
				if modal == "failed-save" {
					_, closing, err := g.beginRiverSaveFrame(false, true, writer)
					if !closing || err != nil || !g.saveExit.open {
						t.Fatal("fixture failed to enter save modal", err)
					}
				} else {
					g.saveExit = riverSaveExit{open: true, saveBeforeExit: true}
				}
				if err := g.Update(); err != nil {
					t.Fatal(err)
				}
				chosen := g.stepRiverSaveExit(riverSaveExitInput{confirm: true})
				if chosen || g.saveExit.open {
					t.Fatal("stay failed")
				}
				if err := g.finishRiverSaveExit(chosen, false, writer); err != nil {
					t.Fatal(err)
				}
				g.farmPointer(x, y, false, true)
				after, err := json.Marshal(s)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(before, after) {
					t.Fatal("old mouse release committed gameplay", action, modal)
				}
				if g.farmPanel.timedStart != nil || g.farmPanel.timedCollect != nil || g.farmPanel.legacyStartArmed || g.farmPanel.pressed != 0 {
					t.Fatal("old confirmation survived overlay")
				}
				seq := s.Economy.TransactionSeq
				wood := s.Wood
				farmClick(t, g, id)
				if s.Economy.TransactionSeq != seq || s.Wood != wood {
					t.Fatal("fresh preview spent resources")
				}
				farmClick(t, g, id)
				switch action {
				case "start":
					if s.BagQty(berry) != 0 || len(s.ProcessingJobs(i)) != 1 || s.Economy.TransactionSeq != seq+1 {
						t.Fatal("fresh start failed")
					}
				case "collect":
					if s.BagQty(r.BerryJamItem) != 1 || len(s.ProcessingJobs(i)) != 0 || s.Economy.TransactionSeq != seq+1 {
						t.Fatal("fresh collect failed")
					}
				case "legacy":
					if s.Wood >= wood || s.Objects[i].Work == 0 {
						t.Fatal("fresh legacy start failed")
					}
				}
			})
		}
	}
}
