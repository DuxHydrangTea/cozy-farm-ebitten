package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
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
				want := "Bắt đầu Ngày 1 · 11:00 → Xong Ngày 1 · 11:45"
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
