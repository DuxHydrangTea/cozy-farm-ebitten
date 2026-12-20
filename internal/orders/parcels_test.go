package orders_test

import (
	"testing"

	f "cozyfarm.local/golang/internal/farm"
	o "cozyfarm.local/golang/internal/orders"
	"cozyfarm.local/golang/internal/save"
	w "cozyfarm.local/golang/internal/world"
)

func parcelFarm() f.State {
	g := f.New()
	g.Day = 2
	g.Level = 4
	g.Area = f.Town
	g.Player = w.Stalls[3].Add(w.Vec{Y: 62})
	g.Coins = 0
	for _, i := range []int{f.Bread, f.Milk, f.MoonPreserve, f.Wool, f.SunflowerCrunch, f.Honey} {
		g.Inv[i] = 2
	}
	g.Inv[f.Wheat] = 9
	return g
}
func TestCourierR25ParcelScheduleTierItemsAndRoundUp(t *testing.T) {
	g := parcelFarm()
	for _, r := range []struct {
		kind               o.CourierKind
		day, value, reward int
		goods              [2]int
	}{
		{o.Breakfast, 2, 92, 102, [2]int{f.Bread, f.Milk}},
		{o.Specialty, 2, 192, 208, [2]int{f.MoonPreserve, f.Wool}},
		{o.Specialty, 3, 161, 174, [2]int{f.SunflowerCrunch, f.Honey}},
	} {
		g.Day = r.day
		q := o.QuoteParcel(&g, r.kind)
		if q.Status != o.Ready || q.Goods != r.goods || q.Separate != r.value || q.Reward != r.reward {
			t.Fatal(r, q)
		}
	}
	for lv := 0; lv <= 4; lv++ {
		g.Level = lv
		if o.NextCourier(lv, o.CropOrder, 1) != o.Breakfast {
			t.Fatal("preview Breakfast even when locked", lv)
		}
		want := o.CropOrder
		if lv >= 4 {
			want = o.Specialty
		}
		if o.NextCourier(lv, o.Breakfast, 1) != want || o.NextCourier(lv, o.CropOrder, -1) != o.CourierKind(o.CourierChoices(lv)-1) {
			t.Fatal("selection cycle", lv)
		}
		for day := 1; day <= 29; day++ {
			g.Day = day
			for _, kind := range []o.CourierKind{o.Breakfast, o.Specialty} {
				q := o.QuoteParcel(&g, kind)
				if day < 2 || lv < kind.Level() {
					if q.Status != o.Unavailable {
						t.Fatal("unexpected locked ready", day, lv, q)
					}
					continue
				}
				value := f.MarketQuote(q.Goods[0], day) + f.MarketQuote(q.Goods[1], day)
				premium := (value + 9) / 10
				if kind == o.Specialty {
					premium = (value*8 + 99) / 100
				}
				if q.Separate != value || q.Reward != value+premium || q.Status != o.Ready {
					t.Fatal(day, lv, q)
				}
			}
		}
	}
	g.Level = 4
	g.Day = f.LastDay
	if o.QuoteParcel(&g, o.Specialty).Status != o.Ready {
		t.Fatal("existing final-day delivery OK")
	}
	g.Day++
	if o.QuoteParcel(&g, o.Specialty).Status != o.Unavailable {
		t.Fatal("beyond playable")
	}

}
func TestCourierParcelAtomicBagPouchVenueAndRelaunch(t *testing.T) {
	for _, kind := range []o.CourierKind{o.Breakfast, o.Specialty} {
		g := parcelFarm()
		q := o.QuoteParcel(&g, kind)
		a, b := q.Goods[0], q.Goods[1]
		g.Inv[b] = 0
		g.Stash[b] = 22
		before := g
		if o.QuoteParcel(&g, kind).Status != o.MissingStock {
			t.Fatal("chest is not bag")
		}
		if _, ok := o.DeliverParcel(&g, q); ok || g != before {
			t.Fatal("cannot partially deliver")
		}
		g.Inv[b] = 1
		g.Coins = o.CoinMax - q.Reward + 1
		before = g
		if o.QuoteParcel(&g, kind).Status != o.PouchFull {
			t.Fatal("not full")
		}
		if _, ok := o.DeliverParcel(&g, o.QuoteParcel(&g, kind)); ok || g != before {
			t.Fatal("partially paid")
		}
		g.Coins--
		g.Player = w.Stalls[3].Add(w.Vec{Y: 130.01})
		q = o.QuoteParcel(&g, kind)
		before = g
		if _, ok := o.DeliverParcel(&g, q); ok || g != before {
			t.Fatal("remote handoff")
		}
		g.Player.Y -= .01
		g.Area = f.Farm
		if _, ok := o.DeliverParcel(&g, q); ok {
			t.Fatal("wrong map area")
		}
		g.Area = f.Town
		before = g
		if r, ok := o.DeliverParcel(&g, q); !ok || r.Qty != 2 || r.Coins != q.Reward || r.Day != g.Day || r.Goods != q.Goods || g.Inv[a] != before.Inv[a]-1 || g.Inv[b] != 0 || g.Coins != o.CoinMax || g.OrderClaimDay != g.Day || g.Stash != before.Stash || g.Inv[f.Fertilizer] != before.Inv[f.Fertilizer] {
			t.Fatal(r, g)
		}
		committed := g
		if _, ok := o.DeliverParcel(&g, q); ok || g != committed {
			t.Fatal("double delivered")
		}
		snap, e := save.FromFarm(g, nil)
		if e != nil {
			t.Fatal(e)
		}
		store, e := save.OpenStore(t.TempDir())
		if e != nil {
			t.Fatal(e)
		}
		if e = store.SaveNew(snap); e != nil {
			t.Fatal(e)
		}
		stored, e := store.Load()
		if e != nil {
			t.Fatal(e)
		}
		r, e := stored.Farm()
		if e != nil {
			t.Fatal(e)
		}
		if o.QuoteParcel(&r, o.Breakfast).Status != o.Claimed || o.QuoteParcel(&r, o.Specialty).Status != o.Claimed || o.Quote(&r, false).Status != o.Claimed || o.Quote(&r, true).Status != o.Claimed {
			t.Fatal("shared claim lost on native profile reopen")
		}
	}
}
func TestCropCashAndMixedBothBlockSameDayParcels(t *testing.T) {
	for _, mix := range []bool{false, true} {
		g := parcelFarm()
		stale := o.QuoteParcel(&g, o.Breakfast)
		if !o.Deliver(&g, o.Quote(&g, mix)) {
			t.Fatal("ordinary delivery")
		}
		before := g
		if _, ok := o.DeliverParcel(&g, stale); ok || g != before || o.QuoteParcel(&g, o.Specialty).Status != o.Claimed {
			t.Fatal("cash or mixed admitted second order")
		}
		g.Day++
		if o.QuoteParcel(&g, o.Breakfast).Status != o.Ready || o.QuoteParcel(&g, o.Specialty).Status != o.Ready {
			t.Fatal("tomorrow should open options")
		}
	}
}
