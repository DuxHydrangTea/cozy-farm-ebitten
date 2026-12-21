package desktop

import (
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/activities"
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/trade"
	"cozyfarm.local/golang/internal/world"
)

func TestCourierForecastOrdinaryMarketAndOneRealChestWithdrawal(t *testing.T) {
	g := &Game{w: 840, h: 600, state: farm.New()}
	if err := g.setupSmoke("courier-forecast"); err != nil {
		t.Fatal(err)
	}
	q := g.commerce.stamp.order
	b := g.courierGuidance(q)
	if q.Item != farm.Melon || !strings.Contains(b.Condition, "Missing 2 · up to 1") || b.Tomorrow != "Tomorrow: 2 × Sunflower" || b.NextGate != "Requires farm level 3." {
		t.Fatalf("wrong EN forecast: %+v q:%+v", b, q)
	}
	g.vi = true
	b = g.courierGuidance(q)
	if !strings.Contains(b.Condition, "Thiếu 2 · lấy được 1") || !strings.Contains(b.Tomorrow, "Ngày mai: 2 ×") ||
		b.NextGate != "Cần trang trại cấp 3." || !strings.Contains(b.Market, "Cùng") {
		t.Fatalf("wrong VI forecast: %+v", b)
	}
	before := g.state
	parcelStep(t, g, input{slot: -1, down: true})
	parcelEdge(t, g, input{slot: -1, ok: true})
	if g.commerce.armed || g.state != before {
		t.Fatal("read-only preview spent stock or chest")
	}
	parcelStep(t, g, input{slot: -1, back: true})
	parcelStep(t, g, input{slot: -1, back: true})
	g.state.Area, g.state.Player = farm.Farm, world.ChestPos
	parcelStep(t, g, input{slot: -1, openChest: true})
	if g.menu != chest {
		t.Fatal("chest did not open")
	}
	parcelStep(t, g, input{slot: -1, nav: true})
	parcelStep(t, g, input{slot: -1, sourceToggle: true})
	neutralActivity(g)
	if q := g.activities.transfer; q.Item != farm.Melon || q.Deposit {
		t.Fatalf("expected real Melon withdrawal: %+v", q)
	}
	parcelStep(t, g, input{slot: -1, ok: true})
	if g.state.Inv[farm.Melon] != before.Inv[farm.Melon]+1 || g.state.Stash[farm.Melon] != 0 {
		t.Fatal("ordinary chest withdrawal did not move exactly one")
	}
	parcelStep(t, g, input{slot: -1, back: true})
	parcelOpen(t, g, trade.Market)
	parcelStep(t, g, input{slot: -1, commerceShortcut: true})
	g.commercePaint()
	b = g.courierGuidance(g.commerce.stamp.order)
	if !strings.Contains(b.Condition, "Thiếu 1 · lấy được 0") || g.state.OrderClaimDay != before.OrderClaimDay || g.state.Coins != before.Coins {
		t.Fatal("reopened board did not read fresh post-withdrawal state", b)
	}
}

func TestCourierForecastShowsBothMixedCapsAndCommitsExactFit(t *testing.T) {
	g := &Game{w: 840, h: 600, state: farm.New()}
	g.state.Day = 2
	g.state.Inv[farm.Wheat], g.state.Inv[farm.Fertilizer], g.state.Coins = 4, farm.InventoryLimit-1, orders.CoinMax-31
	parcelOpen(t, g, trade.Market)
	parcelStep(t, g, input{slot: -1, commerceShortcut: true})
	parcelEdge(t, g, input{slot: -1, parcelMix: true})
	parcelStep(t, g, input{slot: -1, down: true})
	parcelEdge(t, g, input{slot: -1, ok: true})
	b := g.courierGuidance(g.commerce.stamp.order)
	if b.Condition != "Coin space needed: 1." || b.Fertilizer != "Make room for 1 more fertilizer." || !strings.Contains(b.Market, "Market 36 / Courier 32") ||
		g.commerce.armed || g.state.OrderClaimDay != 0 {
		t.Fatalf("both real limits should be visible and refuse: %+v", b)
	}
	g.state.Inv[farm.Fertilizer]--
	g.state.Coins--
	parcelEdge(t, g, input{slot: -1, ok: true})
	b = g.courierGuidance(g.commerce.stamp.order)
	if !g.commerce.armed || b.Fertilizer != "" || !strings.Contains(b.Condition, "1 left · 1000000000 coins") || g.state.OrderClaimDay != 0 {
		t.Fatal("exact-cap preview", b)
	}
	parcelEdge(t, g, input{slot: -1, ok: true})
	if g.state.OrderClaimDay != 2 || g.state.Coins != orders.CoinMax || g.state.Inv[farm.Wheat] != 1 ||
		g.state.Inv[farm.Fertilizer] != farm.InventoryLimit || g.courierGuidance(orders.Quote(&g.state, true)).Condition != "Already delivered today." {
		t.Fatal("eligible actual review did not match projection")
	}
}

func TestAnimalLastSlotRealPurchaseRehomeUpgradeAndBee(t *testing.T) {
	g := &Game{w: 840, h: 600, state: farm.New()}
	if err := g.setupSmoke("animal-last-slot"); err != nil {
		t.Fatal(err)
	}
	g.state.Coins = 240 + 790 + 405
	g.state.Inv[farm.Cheese], g.state.Inv[farm.Wool], g.state.Inv[farm.Bread] = 3, 3, 3
	selectShop(t, g, "buy-animal", farm.Chicken)
	if g.animalSlotPreview(g.market.quote) != "Last space: no room left for Bee." {
		t.Fatal(g.animalSlotPreview(g.market.quote))
	}
	g.vi = true
	if g.animalSlotPreview(g.market.quote) != "Chỗ cuối: sẽ hết chỗ cho Ong." {
		t.Fatal(g.animalSlotPreview(g.market.quote))
	}
	parcelStep(t, g, input{slot: -1, ok: true})
	if g.state.Coins != 1195 || g.state.Animals[4].Kind != farm.Chicken ||
		!strings.Contains(g.market.result, "trả 240 xu.\nHết chỗ cho Ong.") ||
		!strings.Contains(g.market.result, "Chăm vật nuôi → Tìm nhà mới.") {
		t.Fatal("actual purchase missing typed remedy", g.market.result, g.state.Coins)
	}
	parcelStep(t, g, input{slot: -1, back: true})
	parcelOpen(t, g, trade.Land)
	selectShop(t, g, "upgrade", 0)
	parcelStep(t, g, input{slot: -1, ok: true})
	if g.state.Level != 4 || g.state.Coins != 405 {
		t.Fatal("actual deed")
	}
	parcelStep(t, g, input{slot: -1, back: true})
	parcelOpen(t, g, trade.Livestock)
	if bee := g.counterRows()[farm.Bee-1]; bee.Reason != "Farm animal cap reached (20)" ||
		trade.LastSlotWarning(bee) != farm.BeastNone {
		t.Fatalf("full farm didn't block Bee or should not warn twice: %+v", bee)
	}
	parcelStep(t, g, input{slot: -1, back: true})
	g.state.Area, g.state.Player = farm.Farm, world.PenPos(farm.Chicken)
	parcelStep(t, g, input{slot: -1, openCare: true})
	parcelStep(t, g, input{slot: -1, openRehome: true})
	if g.menu != rehomePanel {
		t.Fatal("normal Animal Care did not reach Rehome")
	}
	rosterEdge(g, input{slot: -1, ok: true})
	rosterEdge(g, input{slot: -1, ok: true})
	if g.rehome.feedback != activities.RehomeDone || g.state.Animals[0].Kind != farm.BeastNone || g.state.Coins != 405 {
		t.Fatal("remedy should open exactly one slot without coin fees")
	}
	parcelStep(t, g, input{slot: -1, back: true})
	parcelStep(t, g, input{slot: -1, back: true})
	parcelOpen(t, g, trade.Livestock)
	selectShop(t, g, "buy-animal", farm.Bee)
	if g.animalSlotPreview(g.market.quote) != "" {
		t.Fatal("all species already present or planned; should not warn")
	}
	parcelStep(t, g, input{slot: -1, ok: true})
	if g.state.Coins != 0 || g.state.Animals[0].Kind != farm.Bee || strings.Contains(g.market.result, "Hết chỗ") {
		t.Fatal("Bee at exact original price or false cap warning", g.market.result)
	}
}
