package desktop

import (
	"bytes"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
	"strings"
	"testing"
	"time"
)

func livestockPanelFixture(t *testing.T) (*riverGame, int) {
	t.Helper()
	g := farmCheckGame()
	rt, err := g.s.StageRealtimeMigration(time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC), realtime.Vietnam, r.DefaultRealtimeProductionRules())
	if err != nil {
		t.Fatal(err)
	}
	g.s, err = rt.StageLivestockMigration()
	if err != nil {
		t.Fatal(err)
	}
	g.realtimeSession.view.Active = true
	i := g.s.Index(r.At(65, 105))
	g.s.Coins = 1000
	g.s.Player = g.s.Objects[i].Door().Center()
	g.openFarmPanel(farmPen, i)
	return g, i
}

func TestLivestockPanelPurchaseAndDetail(t *testing.T) {
	g, i := livestockPanelFixture(t)
	s := g.s
	before := penUIBytes(t, s)
	farmClick(t, g, fAct+2)
	if !bytes.Equal(before, penUIBytes(t, s)) || !strings.Contains(g.farmPanel.message, "Con non") || !strings.Contains(g.farmPanel.message, "đủ cám") {
		t.Fatal("purchase preview", g.farmPanel.message)
	}
	farmClick(t, g, fAct+2)
	if len(s.Objects[i].Herd) != 3 || s.Objects[i].Herd[2].LifeStage != r.AnimalJuvenile {
		t.Fatal("not juvenile")
	}
	for _, width := range []int{960, 1280} {
		g.motionViewport.Store(uint64(width)<<32 | 720)
		farmClick(t, g, fLifeCard+2)
		v, _, ok := g.lifeDetail()
		if !ok || v.Stage != r.AnimalJuvenile || v.GrowthRequired != 2 || g.lifeDetailButtons()[0].enabled {
			t.Fatal("juvenile review", v)
		}
		b := penUIBytes(t, s)
		g.farmActivate(fLifeRetire)
		if g.farmPanel.life.ticket != nil || !bytes.Equal(b, penUIBytes(t, s)) {
			t.Fatal("juvenile retired")
		}
		g.farmActivate(fClose)
	}
}

func TestLivestockPanelRetirementSafeConfirmation(t *testing.T) {
	g, i := livestockPanelFixture(t)
	s := g.s
	// Exact domain timer and expiry settlement, with products held.
	s.Objects[i].Herd[0].Goods = 3
	s.Objects[i].Feed = 6
	now := time.Unix(s.Realtime.AppliedUnix+int64(14*r.Day)*60, 0)
	chunk, err := s.Realtime.Plan(now, 14*r.Day)
	if err != nil {
		t.Fatal(err)
	}
	s, err = s.StageRealtimeChunk(chunk)
	if err != nil {
		t.Fatal(err)
	}
	g.s = s
	g.openFarmPanel(farmPen, i)
	first := s.Objects[i].Herd[0].ID
	second := s.Objects[i].Herd[1].ID
	farmClick(t, g, fLifeCard)
	v, _, ok := g.lifeDetail()
	if !ok || v.ID != first || v.Stage != r.AnimalRetired || g.lifeDetailButtons()[0].enabled {
		t.Fatal("retire with goods", v)
	}
	g.farmActivate(fClose)
	farmClick(t, g, fAct+1)
	farmClick(t, g, fLifeCard)
	before := penUIBytes(t, s)
	feedBefore := s.Objects[i].Feed
	farmClick(t, g, fLifeRetire)
	if g.farmPanel.focus != fLifeCancel || g.farmPanel.life.ticket == nil || !bytes.Equal(before, penUIBytes(t, s)) {
		t.Fatal("retire preview changed save")
	}
	g.farmActivate(g.farmPanel.focus)
	if g.farmPanel.life.ticket != nil || !bytes.Equal(before, penUIBytes(t, s)) {
		t.Fatal("default focus not safe cancel")
	}
	farmClick(t, g, fLifeRetire)
	g.interruptFarmPanelInput()
	if g.farmPanel.life.ticket != nil || !bytes.Equal(before, penUIBytes(t, s)) {
		t.Fatal("save/focus interrupt")
	}
	farmClick(t, g, fLifeCard)
	farmClick(t, g, fLifeRetire)
	// Navigate keyboard focus from Cancel to Confirm without committing.
	g.farmNavigate(1, 0)
	if g.farmPanel.focus != fLifeConfirm || g.farmPanel.life.ticket == nil || !bytes.Equal(before, penUIBytes(t, s)) {
		t.Fatal("navigation armed wrong")
	}
	g.farmActivate(g.farmPanel.focus)
	if len(s.Objects[i].Herd) != 1 || s.Objects[i].Herd[0].ID != second || s.Objects[i].Feed != feedBefore || g.farmPanel.life.open {
		t.Fatal("retired wrong identity/feed", s.Objects[i])
	}
	after := penUIBytes(t, s)
	g.farmActivate(fLifeConfirm)
	if !bytes.Equal(after, penUIBytes(t, s)) {
		t.Fatal("replay changed")
	}
}

func TestLivestockPanelExpiryCopy(t *testing.T) {
	v := r.AnimalLifecycleView{Stage: r.AnimalAdult, RetireMinute: 1000, NextReadyMinute: 1000, MinutesToRetire: 60, NearExpiry: true}
	if got := livestockNextText(v); !strings.Contains(got, "Hết tuổi") || strings.Contains(got, "Mẻ") {
		t.Fatal(got)
	}
	if got := livestockForecastText(v, r.PenWillRetire); !strings.Contains(got, "hết tuổi") {
		t.Fatal(got)
	}
}

func TestUnitV12LivestockPanelPurchaseCollectRetire(t *testing.T) {
	g, i := livestockPanelFixture(t)
	g.s.Objects[i].Herd[0].Goods = 3
	s, err := g.s.StageUnitEconomyMigration()
	if err != nil {
		t.Fatal(err)
	}
	g.s = s
	g.openFarmPanel(farmPen, i)
	if !g.livestockPanelActive() || s.Objects[i].Herd[0].Goods != 30 {
		t.Fatal("V12 lifecycle not active")
	}
	before := s.Coins
	farmClick(t, g, fAct+2)
	farmClick(t, g, fAct+2)
	if len(s.Objects[i].Herd) != 3 || s.Coins != before-3600 {
		t.Fatal("V12 buy", s.Coins, s.Objects[i].Herd)
	}
	farmClick(t, g, fLifeCard+2)
	if v, _, ok := g.lifeDetail(); !ok || v.Stage != r.AnimalJuvenile {
		t.Fatal("V12 juvenile detail", v)
	}
	g.farmActivate(fClose)
	target := time.Unix(s.Realtime.AppliedUnix+int64(14*r.Day)*60, 0)
	chunk, err := s.Realtime.Plan(target, 14*r.Day)
	if err != nil {
		t.Fatal(err)
	}
	s, err = s.StageRealtimeChunk(chunk)
	if err != nil {
		t.Fatal(err)
	}
	g.s = s
	g.openFarmPanel(farmPen, i)
	first := s.Objects[i].Herd[0].ID
	farmClick(t, g, fLifeCard)
	if v, _, ok := g.lifeDetail(); !ok || v.ID != first || v.Stage != r.AnimalRetired || v.Goods != 30 || g.lifeDetailButtons()[0].enabled {
		t.Fatal("V12 retired goods protection", v)
	}
	g.farmActivate(fClose)
	farmClick(t, g, fAct+1)
	if s.BagQty(r.EggItem) < 30 {
		t.Fatal("V12 collection failed")
	}
	farmClick(t, g, fLifeCard)
	farmClick(t, g, fLifeRetire)
	if g.farmPanel.focus != fLifeCancel || g.farmPanel.life.ticket == nil {
		t.Fatal("V12 retirement confirmation")
	}
	g.farmNavigate(1, 0)
	g.farmActivate(g.farmPanel.focus)
	if len(s.Objects[i].Herd) != 2 || s.Objects[i].Herd[0].ID == first {
		t.Fatal("V12 retirement failed")
	}
}
