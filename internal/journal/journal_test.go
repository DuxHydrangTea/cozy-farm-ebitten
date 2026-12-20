package journal

import (
	"testing"

	"cozyfarm.local/golang/internal/activities"
	f "cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
)

func TestRecordsOnlyRealStockTransfersAndAnimalActions(t *testing.T) {
	g := f.New()
	var log Book
	g.Area = f.Town
	g.Player = world.Stalls[trade.Livestock]
	g.Coins = 240
	start := Probe(&g)
	offers := trade.Rows(&g, trade.Livestock, false)
	if _, ok := trade.Apply(&g, offers[0]); !ok {
		t.Fatal("could not buy chicken")
	}
	log.Record(start, &g, Trade)
	start = Probe(&g)
	if _, ok := trade.Apply(&g, offers[0]); ok {
		t.Fatal("old shop offer should be stale")
	}
	log.Record(start, &g, Trade)
	if s := log.Summary(1); s.Events != 2 || s.Arrivals != 1 || s.CoinOut != 240 || s.CoinIn != 0 {
		t.Fatal(s)
	}
	g.Area = f.Farm
	g.Player = world.PenPos(f.Chicken)
	start = Probe(&g)
	preview, s := activities.RehomePreview(&g, f.Chicken, 0)
	if s != activities.RehomeEligible {
		t.Fatal(s)
	}
	log.Record(start, &g, Farm)
	if activities.RehomeConfirm(&g, &preview) != activities.RehomeDone {
		t.Fatal("could not rehome")
	}
	log.Record(start, &g, Farm)
	start = Probe(&g)
	if activities.RehomeConfirm(&g, &preview) != activities.RehomeInvalid {
		t.Fatal("duplicate rehome")
	}
	log.Record(start, &g, Farm)
	g.Player = world.ChestPos
	start = Probe(&g)
	q := activities.ChestQuote(&g, f.WheatSeed, 1, true)
	if !activities.ChestApply(&g, q) {
		t.Fatal(q)
	}
	log.Record(start, &g, Farm)
	start = Probe(&g)
	q = activities.ChestQuote(&g, f.WheatSeed, 1, false)
	if !activities.ChestApply(&g, q) {
		t.Fatal(q)
	}
	log.Record(start, &g, Farm)
	if s := log.Summary(1); s.Events != 5 || s.Rehomes != 1 || s.UnitIn != 1 || s.UnitOut != 1 || s.Top != 0 {
		t.Fatal(s)
	}
	todays := log.Visible(TradeOnly, EveryNeighbor)
	if len(todays) != 2 || todays[0].Kind != Arrived || todays[0].Beast != f.Chicken || todays[1].Kind != Coins {
		t.Fatal(todays)
	}
}
func TestExactDateQuestCreditsTravelAndTerminalDay(t *testing.T) {
	g := f.New()
	g.Day = 2
	g.Quests.Refresh(g.Day, g.Level)
	var log Book
	q := g.Quests[0][0]
	g.Inv[q.Item] = q.Qty
	p := Probe(&g)
	if !g.Quests.Accept(0, 0, g.Day) {
		t.Fatal("accept")
	}
	log.Record(p, &g, Quest)
	p = Probe(&g)
	if !g.Quests.Deliver(0, 0, g.Day, &g.Coins, &g.Inv) {
		t.Fatal("deliver")
	}
	log.Record(p, &g, Quest)
	p = Probe(&g)
	if !g.Quests.Accept(1, 1, g.Day) {
		t.Fatal("accept Theo")
	}
	log.Record(p, &g, Quest)
	if m := log.Visible(QuestOnly, MiraOnly); len(m) != 2 || m[0].Kind != Delivered || m[1].Kind != Accepted {
		t.Fatal(m)
	}
	p = Probe(&g)
	g.Player = world.GateFarm
	g.Interact(false)
	log.Record(p, &g, Farm)
	g.Player = world.Stalls[3]
	g.Inv[f.Wheat] = 8
	p = Probe(&g)
	if !orders.Deliver(&g, orders.Quote(&g, false)) {
		t.Fatal("courier")
	}
	log.Record(p, &g, Quest)
	if a := log.Summary(2); a.CoinIn != int64(q.Reward+42) || a.Courier != 1 || a.Gates != 1 || a.Accepted != 2 || a.Delivered != 1 {
		t.Fatal(a)
	}
	if m := log.Visible(QuestOnly, TheoOnly); len(m) != 1 || m[0].Kind != Accepted {
		t.Fatal(m)
	}
	if m := log.Visible(TravelOnly, MiraOnly); len(m) != 1 || m[0].Kind != Gate {
		t.Fatal(m)
	}
	g.Area = f.Farm
	g.Player = world.BedPos
	g.Clock = f.Dusk
	g.Day = 3
	p = Probe(&g)
	if !g.Sleep() {
		t.Fatal("sleep")
	}
	log.Record(p, &g, Farm)
	s := log.Summary(4)
	if s.Rests != 1 || s.Expired != 1 {
		t.Fatal(s)
	}
	if log.Summary(1).Events != 0 {
		t.Fatal("fabricated historical rows")
	}
	g.Day = f.LastDay
	g.Clock = f.Dusk
	p = Probe(&g)
	if g.Sleep() {
		t.Fatal("terminal day advanced")
	}
	log.Record(p, &g, Farm)
	if log.Summary(f.LastDay).Events != 0 {
		t.Fatal("logged a refused action")
	}
}
func TestJournalRingRetentionNetAndTime(t *testing.T) {
	var b Book
	b.Add(Event{Kind: Item, Source: Farm, Item: f.Wheat, Delta: 20, Day: 3})
	for i := 0; i < 36; i++ {
		b.Add(Event{Kind: Item, Source: Trade, Item: f.Berry, Delta: -1, Day: 4})
	}
	if !b.Limited() || b.Count() != 36 || len(b.Visible(All, EveryNeighbor)) != 36 {
		t.Fatal("ring")
	}
	if s := b.Summary(3); !s.Limited || s.Events != 0 || s.UnitIn != 0 {
		t.Fatal(s)
	}
	if s := b.Summary(4); s.Events != 36 || s.Top != f.Berry || s.TopDelta != -36 || s.UnitOut != 36 || s.BySource[Trade] != 36 {
		t.Fatal(s)
	}
	var a Book
	for _, event := range []Event{{Item, Farm, f.Berry, 4, 1, 0, 0, 0}, {Item, Trade, f.Wheat, -4, 1, 0, 0, 0}, {Coins, Quest, 0, -5, 1, 0, 0, 0}, {Coins, Farm, 0, 7, 2, 0, 0, 0}} {
		a.Add(event)
	}
	if s := a.Summary(1); s.Top != f.Wheat || s.TopDelta != -4 || s.CoinOut != 5 || s.CoinIn != 0 {
		t.Fatal(s)
	}
	for c, w := range map[float64]int{0: 360, 100: 535, 479: 1198, 480: 1200, 600: 1439} {
		if m := Minute(c); m != w {
			t.Fatal(c, m, w)
		}
	}
}
