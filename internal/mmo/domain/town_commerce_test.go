package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func settleFixture(t *testing.T, f Farm, at time.Time) Farm {
	t.Helper()
	for i := 0; i < 30; i++ {
		step, err := Sync(context.Background(), f, at)
		if err != nil {
			t.Fatal(err)
		}
		f = step.Farm
		if step.RemainingMinutes == 0 {
			return f
		}
	}
	t.Fatal("fixture clock catchup exceeded bound")
	return Farm{}
}
func townAtService(t *testing.T, s *r.State, service string) {
	t.Helper()
	for _, v := range rc.Active().Town.Fixtures {
		if v.Service == service && v.Approach != nil {
			s.Player = r.At(v.Approach[0], v.Approach[1]).Center()
			if !s.Fits(s.Player) || s.NearbyTownService() != service {
				t.Fatal("invalid service approach", service)
			}
			return
		}
	}
	t.Fatal("missing service", service)
}
func townAtVenue(t *testing.T, s *r.State, id string) {
	t.Helper()
	for _, v := range rc.Active().Town.Fixtures {
		if v.ID == id && v.Approach != nil {
			s.Player = r.At(v.Approach[0], v.Approach[1]).Center()
			if !s.Fits(s.Player) || s.NearbyVenue() != id {
				t.Fatal("invalid venue approach", id)
			}
			return
		}
	}
	t.Fatal("missing venue", id)
}
func townFixture(t *testing.T, at time.Time) *r.State {
	t.Helper()
	f := settleFixture(t, fresh(t), at)
	s := decoded(t, f)
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("trusted test portal failed")
	}
	return s
}

func TestM2TownTradeExactV12AndResidentDelivery(t *testing.T) {
	s := townFixture(t, epoch)
	townAtService(t, s, "seed_shop")
	seed := r.SeedItem(r.CropWheat)
	seedBefore, coins := s.BagQty(seed), s.Coins
	f := fieldSnapshot(t, s)
	rejectField(t, f, epoch, "town_trade", `{"mode":"sell","item_id":32,"quantity":1}`, ErrInvalidAction)
	rejectField(t, f, epoch, "town_trade", `{"mode":"buy","item_id":0,"quantity":100000}`, ErrBagFull)
	rejectField(t, f, epoch, "town_trade", `{"mode":"buy","item_id":0,"quantity":1,"unit_price":1}`, ErrInvalidAction)
	next, res := action(t, f, epoch, "town_trade", `{"mode":"buy","item_id":0,"quantity":2}`)
	a := decoded(t, next)
	if res.Quantity != 2 || res.Commerce.UnitPrice != 200 || res.Commerce.CoinDelta != -400 || a.Coins != coins-400 || a.BagQty(seed) != seedBefore+2 || !a.ResidentMet("lien") {
		t.Fatal(res)
	}
	if len(a.ResidentOffers()) == 0 {
		t.Fatal("successful real counter did not unlock resident offer")
	}
	o := a.ResidentOffers()[0]
	// Actual saved offer/requirements, not client-authored terms.
	townAtService(t, a, "produce_market")
	w := r.ProduceItem(r.CropWheat)
	a.Economy.Bag[w] = 400
	f = fieldSnapshot(t, a)
	rejectField(t, f, epoch, "town_trade", `{"mode":"sell","item_id":32,"quantity":401}`, ErrInvalidAction)
	next, res = action(t, f, epoch, "town_trade", `{"mode":"sell","item_id":32,"quantity":100}`)
	a = decoded(t, next)
	if res.Commerce.UnitPrice != 6 || res.Commerce.CoinDelta != 600 || a.BagQty(w) != 300 {
		t.Fatal(res)
	}
	// Wallet saturation rejects a partial/clamped sale, preserving bag.
	a.Coins = a.CoinBalanceLimit() - 5
	rejectField(t, fieldSnapshot(t, a), epoch, "town_trade", `{"mode":"sell","item_id":32,"quantity":1}`, ErrInvalidAction)
	a.Coins = coins
	a.Economy.Bag = map[r.FarmItem]int{}
	for _, n := range o.Needs {
		a.Economy.Bag[n.Item] = n.Quantity
	}
	body := fmt.Sprintf(`{"offer_id":%q}`, o.ID)
	delivery := fieldSnapshot(t, a)
	a.Player = r.TownExit().Center()
	rejectField(t, fieldSnapshot(t, a), epoch, "resident_delivery", body, ErrInvalidAction)
	townAtService(t, a, "seed_shop")
	rejectField(t, fieldSnapshot(t, a), epoch, "resident_delivery", body, ErrInvalidAction)
	delivered, res := action(t, delivery, epoch, "resident_delivery", body)
	a = decoded(t, delivered)
	if res.Commerce.OfferID != o.ID || res.Commerce.CoinDelta != o.RewardCoins || a.Coins != coins+o.RewardCoins {
		t.Fatal(res)
	}
	rejectField(t, delivered, epoch, "resident_delivery", body, ErrInvalidAction)
	f = fresh(t)
	rejectField(t, f, epoch, "town_trade", `{"mode":"buy","item_id":0,"quantity":1}`, ErrInvalidAction)
	rejectField(t, f, epoch, "resident_delivery", body, ErrInvalidAction)
}

func TestM2TownCommerceLocalOrderFarmOnlyAndV12Cap(t *testing.T) {
	s := decoded(t, fresh(t))
	o := s.LocalOrder()
	if o.Sequence != 0 || o.Lines[0].Quantity != 300 || o.Reward != 2200 {
		t.Fatal(o)
	}
	for _, line := range o.Lines {
		s.Economy.Bag[line.Item] = line.Quantity
	}
	coins := s.Coins
	f := fieldSnapshot(t, s)
	rejectField(t, f, epoch, "local_order", `{"sequence":1}`, ErrInvalidAction)
	rejectField(t, f, epoch, "local_order", `{"sequence":0,"reward":99999}`, ErrInvalidAction)
	s.Coins = s.CoinBalanceLimit() - o.Reward + 1
	rejectField(t, fieldSnapshot(t, s), epoch, "local_order", `{"sequence":0}`, ErrInvalidAction)
	next, res := action(t, f, epoch, "local_order", `{"sequence":0}`)
	a := decoded(t, next)
	if res.Commerce.CoinDelta != 2200 || res.Commerce.Bag[0].Delta != -300 || a.Coins != coins+2200 {
		t.Fatal(res)
	}
	rejectField(t, next, epoch, "local_order", `{"sequence":1}`, ErrInvalidAction)
	s = decoded(t, f)
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("portal")
	}
	rejectField(t, fieldSnapshot(t, s), epoch, "local_order", `{"sequence":0}`, ErrInvalidAction)
}

func TestM2TownCommerceStallExactEscrowAndCollection(t *testing.T) {
	at := epoch.Add(121 * time.Minute)
	s := townFixture(t, at)
	w := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[w] = 800
	townAtVenue(t, s, r.PlayerStallVenue)
	f := fieldSnapshot(t, s)
	rejectField(t, f, at, "market_deposit", `{"slot":0,"item_id":32,"quantity":1001,"percent":100}`, ErrInvalidAction)
	// Initialization on a rejected first command never persists.
	if decoded(t, f).Economy.PlayerStall != nil {
		t.Fatal("failed preview initialized stall")
	}
	next, res := action(t, f, at, "market_deposit", `{"slot":0,"item_id":32,"quantity":500,"percent":100}`)
	a := decoded(t, next)
	if res.Commerce.Slot.Quantity != 500 || res.Commerce.Slot.UnitPrice != 6 || a.BagQty(w) != 300 {
		t.Fatal(res)
	}
	rejectField(t, next, at, "market_withdraw", `{"slot":0,"quantity":501}`, ErrInvalidAction)
	next, res = action(t, next, at, "market_withdraw", `{"slot":0,"quantity":50}`)
	if res.Commerce.Slot.Quantity != 450 || res.Commerce.Bag[0].Delta != 50 {
		t.Fatal(res)
	}
	next, res = action(t, next, at, "market_reprice", `{"slot":0,"percent":110}`)
	if res.Commerce.Slot.UnitPrice != 7 {
		t.Fatal(res)
	}
	rejectField(t, next, at, "market_reprice", `{"slot":0,"percent":110}`, ErrInvalidAction)
	next, res = action(t, next, at, "market_open", `{}`)
	if res.Commerce.StallOpen == nil || !*res.Commerce.StallOpen {
		t.Fatal(res)
	}
	rejectField(t, next, at, "market_deposit", `{"slot":0,"item_id":32,"quantity":1,"percent":100}`, ErrInvalidAction)
	next, res = action(t, next, at, "market_close", `{}`)
	if res.Commerce.StallOpen == nil || *res.Commerce.StallOpen {
		t.Fatal(res)
	}
	rejectField(t, next, at, "market_close", `{}`, ErrInvalidAction)
	next, _ = action(t, next, at, "market_open", `{}`)
	later := at.Add(8 * time.Hour)
	next = settleFixture(t, next, later)
	a = decoded(t, next)
	m := a.PlayerMarketView()
	if m.UnclaimedCoins <= 0 || len(m.Sales) == 0 {
		t.Fatal("no deterministic stall sales", m)
	}
	// With only one coin of wallet headroom the existing collect action
	// intentionally pays a partial amount and keeps the rest in escrow.
	a.Coins = a.CoinBalanceLimit() - 1
	headroom := fieldSnapshot(t, a)
	partial, res := action(t, headroom, later, "market_collect", `{}`)
	a = decoded(t, partial)
	if res.Commerce.CoinDelta != 1 || a.Coins != a.CoinBalanceLimit() || a.PlayerMarketView().UnclaimedCoins != m.UnclaimedCoins-1 {
		t.Fatal(res)
	}
	rejectField(t, partial, later, "market_collect", `{}`, ErrInvalidAction)
	a.Coins = 10000 // separate server-owned QA fixture for the remaining claim
	before := a.Coins
	collected, res := action(t, fieldSnapshot(t, a), later, "market_collect", `{}`)
	a = decoded(t, collected)
	if res.Commerce.CoinDelta != m.UnclaimedCoins-1 || a.Coins != before+m.UnclaimedCoins-1 || a.PlayerMarketView().UnclaimedCoins != 0 {
		t.Fatal(res)
	}
	rejectField(t, collected, later, "market_collect", `{}`, ErrInvalidAction)
	a.Player = r.TownExit().Center()
	rejectField(t, fieldSnapshot(t, a), later, "market_collect", `{}`, ErrInvalidAction)
}

func TestM2TownCommerceFairEscrowOrderAndRewards(t *testing.T) {
	at := epoch.Add(6*24*time.Hour + 2*time.Hour)
	s := townFixture(t, at)
	townAtVenue(t, s, r.ProduceFairVenue)
	if r.FairCalendarDay(s.Minutes) != 7 {
		t.Fatal("wrong fixture fair day", s.Minutes)
	}
	w := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[w] = 400
	s.Economy.Bag[r.EggItem] = 30
	f := fieldSnapshot(t, s)
	next, res := action(t, f, at, "fair_entry", `{"item_id":32}`)
	if res.Quantity != 100 || res.Commerce.Bag[0].Delta != -100 {
		t.Fatal(res)
	}
	rejectField(t, next, at, "fair_entry", `{"item_id":33}`, ErrInvalidAction)
	next, res = action(t, next, at, "fair_entry", `{"item_id":65}`)
	if res.Quantity != 10 {
		t.Fatal(res)
	}
	next, res = action(t, next, at, "fair_order", `{}`)
	if res.Commerce.CoinDelta != 2000 || res.Commerce.FairScore == nil || *res.Commerce.FairScore != 4 {
		t.Fatal(res)
	}
	rejectField(t, next, at, "fair_order", `{}`, ErrInvalidAction)
	next, res = action(t, next, at, "fair_claim", `{"day":7,"threshold":2}`)
	if res.Commerce.CoinDelta != 1000 {
		t.Fatal(res)
	}
	next, res = action(t, next, at, "fair_claim", `{"day":7,"threshold":4}`)
	if res.Commerce.BuildStock == nil || res.Commerce.BuildStock.Kind != int(r.Bench) || res.Commerce.BuildStock.Delta != 1 {
		t.Fatal(res)
	}
	rejectField(t, next, at, "fair_claim", `{"day":7,"threshold":4}`, ErrInvalidAction)
	rejectField(t, next, at, "fair_return", `{"day":7,"slot":0}`, ErrInvalidAction)
	a := decoded(t, next)
	// Full bag at closing leaves escrow reserved; a later explicit claim
	// after freeing space must return the original V12 amount exactly once.
	a.Economy.Bag = map[r.FarmItem]int{r.RationItem: a.ItemStackLimit(r.RationItem) * r.BagSlots}
	next = fieldSnapshot(t, a)
	later := at.Add(8 * time.Hour)
	next = settleFixture(t, next, later)
	rejectField(t, next, later, "fair_return", `{"day":7,"slot":0}`, ErrBagFull)
	a = decoded(t, next)
	a.Economy.Bag = map[r.FarmItem]int{}
	next = fieldSnapshot(t, a)
	next, res = action(t, next, later, "fair_return", `{"day":7,"slot":0}`)
	if res.Quantity != 100 || res.Commerce.Bag[0].Delta != 100 {
		t.Fatal(res)
	}
	rejectField(t, next, later, "fair_return", `{"day":7,"slot":0}`, ErrInvalidAction)
}

func TestM2TownCommerceFingerprintSemantic(t *testing.T) {
	ctx := context.Background()
	a, err := PrepareCommand(ctx, epoch, 3, Command{"town_trade", json.RawMessage(`{"mode":"sell","item_id":32,"quantity":2}`)})
	if err != nil {
		t.Fatal(err)
	}
	b, err := PrepareCommand(ctx, epoch.Add(time.Hour), 3, Command{"town_trade", json.RawMessage(`{"quantity":2,"item_id":32,"mode":"sell"}`)})
	if err != nil || !bytes.Equal(a.Hash[:], b.Hash[:]) {
		t.Fatal(err)
	}
	c, err := PrepareCommand(ctx, epoch, 3, Command{"town_trade", json.RawMessage(`{"mode":"buy","item_id":32,"quantity":2}`)})
	if err != nil || a.Hash == c.Hash {
		t.Fatal(err)
	}
}

func TestM2TownCommerceRequiresSweptCounterApproach(t *testing.T) {
	s := townFixture(t, epoch)
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 300
	for _, fixture := range rc.Active().Town.Fixtures {
		var command, payload string
		switch {
		case fixture.Service == "seed_shop":
			command, payload = "town_trade", `{"mode":"buy","item_id":0,"quantity":1}`
		case fixture.Service == "produce_market":
			command, payload = "town_trade", `{"mode":"sell","item_id":32,"quantity":1}`
		case fixture.ID == r.PlayerStallVenue:
			command, payload = "market_deposit", `{"slot":0,"item_id":32,"quantity":1,"percent":100}`
		default:
			continue
		}
		if fixture.Approach == nil {
			continue
		}
		front := r.At(fixture.Approach[0], fixture.Approach[1]).Center()
		s.Player = front
		if s.NearbyVenue() != fixture.ID {
			continue
		}
		clear := fieldSnapshot(t, s)
		// Actual nearby obstructed ground; reject both possible orthogonal
		// sweeps. Both endpoints fit. The shipped booths have broad clear
		// front lanes; a witness across the real facade may also be outside
		// the 22px service radius. Both checks must deny service.
		for dx := -64; dx <= 64; dx += 2 {
			for dy := -64; dy <= 64; dy += 2 {
				pos := front.Add(world.Vec{X: float64(dx), Y: float64(dy)})
				if world.Dist2(pos, front) > 64*64 || !s.Fits(pos) {
					continue
				}
				k1 := world.Vec{X: front.X, Y: pos.Y}
				k2 := world.Vec{X: pos.X, Y: front.Y}
				if r.TownSweepClear(pos, k1) && r.TownSweepClear(k1, front) ||
					r.TownSweepClear(pos, k2) && r.TownSweepClear(k2, front) {
					continue
				}
				s.Player = pos
				if s.NearbyVenue() == fixture.ID {
					continue
				}
				blocked, err := encode(context.Background(), s)
				if err != nil {
					continue
				}
				_, res := action(t, clear, epoch, command, payload)
				if res.Affected != 1 {
					t.Fatal(res)
				}
				rejectField(t, blocked, epoch, command, payload, ErrInvalidAction)
				t.Logf("blocked authored approach %s distance squared %.0f", fixture.ID, world.Dist2(pos, front))
				return
			}
		}
	}
	t.Fatal("no actual nearby obstructed commerce counter approach witness")
}
