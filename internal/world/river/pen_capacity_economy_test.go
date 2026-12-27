package river

import (
	"fmt"
	"slices"
	"testing"
)

// This constructs a herd of any supported size without assuming which
// enclosure geometry can admit it. Care and collection must continue even
// after an enclosure shrinks or becomes invalid. The tests intentionally use
// the old starter enclosure (Standard, capacity four) with larger herds.
func fixturePenHerd(t *testing.T, kind Kind, n int) (*State, int) {
	t.Helper()
	s := New()
	i := penIndex(t, s, kind)
	o := &s.Objects[i]
	o.Herd = nil
	for range n {
		s.NextAnimal++
		o.Herd = append(o.Herd, Animal{ID: s.NextAnimal})
	}
	return s, i
}

func TestPenCapacityDawnCareSoak(t *testing.T) {
	for _, kind := range []Kind{Coop, Barn} {
		for _, n := range []int{4, 8, MaxPenHerd} {
			t.Run(fmt.Sprintf("%v_%d", kind, n), func(t *testing.T) {
				s, i := fixturePenHerd(t, kind, n)
				item := EggItem
				if kind == Barn {
					item = MilkItem
				}
				o := &s.Objects[i]
				s.Economy.Bag = map[FarmItem]int{RationItem: 3 * n * 14}
				wantHerd := slices.Clone(o.Herd)
				wantFeed, wantBagFeed, totalProducts := 0, s.BagQty(RationItem), 0
				fullDays, shortDays, hungryDays := 0, 0, 0
				for day := 1; day <= 14; day++ {
					// Day 1 fills the trough. Days 2–3 drain it and fill
					// storage. Day 4 refills an already-full herd (no rations
					// consumed). Days 5–7 drain that trough; days 8–12 then
					// force partial, zero and dawn-only rations. Collect each
					// day from day 4 so any new product can be observed.
					switch day {
					case 1, 4, 13:
						if quote := s.PlanPenFeed(i); quote.Capacity != 3*n || quote.ToMax != 3*n-wantFeed {
							t.Fatalf("day %d full feed quote = %+v; want trough/cap %d/%d", day, quote, wantFeed, 3*n)
						}
						wantBagFeed -= 3*n - wantFeed
						if got := s.FeedPen(i); got != 3*n-wantFeed {
							t.Fatalf("day %d fill=%d want %d", day, got, 3*n-wantFeed)
						}
						wantFeed = 3 * n
					case 8, 11:
						// Load a short supply through the normal feed action,
						// using a deliberately limited bag quantity temporarily.
						before := s.BagQty(RationItem)
						short := n / 3
						if before < short {
							t.Fatal("fixture feed depleted")
						}
						s.Economy.Bag[RationItem] = short
						wantAdded := min(short, 3*n-wantFeed)
						if got := s.FeedPen(i); got != wantAdded {
							t.Fatalf("day %d short load=%d want %d", day, got, wantAdded)
						}
						s.Economy.Bag[RationItem] += before - short
						wantFeed += wantAdded
						wantBagFeed -= wantAdded
					case 10, 14:
						// Dawn-only feed tops up eligible animals, skipping full
						// storage and using rations already in the trough first.
						eligible := 0
						for _, a := range wantHerd {
							if a.Goods < 3 {
								eligible++
							}
						}
						wantAdded := min(max(0, eligible-wantFeed), wantBagFeed)
						if q := s.PlanPenFeed(i); q.ForDawn != wantAdded {
							t.Fatalf("day %d dawn quote = %+v; want %d", day, q, wantAdded)
						}
						if got := s.FeedPenForDawn(i); got != wantAdded {
							t.Fatalf("day %d dawn load=%d want %d", day, got, wantAdded)
						}
						wantFeed += wantAdded
						wantBagFeed -= wantAdded
					}
					if o.Feed != wantFeed || s.BagQty(RationItem) != wantBagFeed {
						t.Fatalf("day %d feed balance", day)
					}
					beforeHerd := slices.Clone(o.Herd)
					forecast := s.NextPenDawn(i)
					if o.Feed != wantFeed || !slices.Equal(o.Herd, beforeHerd) {
						t.Fatalf("day %d forecast mutated herd", day)
					}
					var expected PenDawnForecast
					for j := range wantHerd {
						k := (s.NextDawnDay() + j) % n
						switch {
						case wantHerd[k].Goods == 3:
							expected.Status[k] = PenStorageFull
							expected.Full++
						case wantFeed > 0:
							expected.Status[k] = PenWillProduce
							expected.Producing++
							wantHerd[k].Goods++
							wantFeed--
							totalProducts++
						default:
							expected.Status[k] = PenNeedsFeed
							expected.NeedsFeed++
						}
					}
					if forecast.Full == n {
						fullDays++
					}
					if forecast.Producing > 0 && forecast.NeedsFeed > 0 {
						shortDays++
					}
					if forecast.NeedsFeed == n {
						hungryDays++
					}
					if forecast != expected {
						t.Fatalf("day %d forecast=%+v want %+v", day, forecast, expected)
					}
					// Use the real game advancement through 06:00, not a direct
					// invocation of the settlement helper.
					s.Advance((s.NextDawnDay()*Day + 360) - s.Minutes)
					if o.Feed != wantFeed || !slices.Equal(o.Herd, wantHerd) {
						t.Fatalf("day %d settlement feed/herd=%d/%v want %d/%v", day, o.Feed, o.Herd, wantFeed, wantHerd)
					}
					if day >= 4 {
						stored := 0
						for j := range wantHerd {
							stored += wantHerd[j].Goods
							wantHerd[j].Goods = 0
						}
						if p := s.CollectPenYield(i); p.Taken() != stored || p.Item != item || p.Left() != 0 {
							t.Fatalf("day %d collection=%+v want %d", day, p, stored)
						}
						if !slices.Equal(o.Herd, wantHerd) {
							t.Fatalf("day %d collection mutated herd identity or retained goods", day)
						}
					}
					if stored := s.PenCollection(i).ProductOnHand + s.BagQty(item); stored != totalProducts {
						t.Fatalf("day %d lost/duplicated products: %d want %d", day, stored, totalProducts)
					}
				}
				if want := 9*n + 2*(n/3); totalProducts != want || fullDays != 1 || shortDays != 2 || hungryDays != 2 {
					t.Fatalf("soak total=%d want=%d; full/short/hungry days=%d/%d/%d want 1/2/2", totalProducts, want, fullDays, shortDays, hungryDays)
				}
			})
		}
	}
}

func TestPenCapacityCollectionRetainsOverflowTwelve(t *testing.T) {
	for _, kind := range []Kind{Coop, Barn} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			s, i := fixturePenHerd(t, kind, MaxPenHerd)
			item := EggItem
			if kind == Barn {
				item = MilkItem
			}
			o := &s.Objects[i]
			for j := range o.Herd {
				o.Herd[j].Goods = 3
			}
			o.Feed = 36
			o.LegacyGoods = 5
			s.Economy.Bag = map[FarmItem]int{ProduceItem(CropWheat): (BagSlots - 1) * StackLimit, item: StackLimit - 7}
			before := slices.Clone(o.Herd)
			q := s.PenCollection(i)
			if q.ProductOnHand != 36 || q.ProductToBag != 7 || q.LegacyToBag != 0 || !slices.Equal(o.Herd, before) {
				t.Fatalf("quote = %+v", q)
			}
			p := s.CollectPenYield(i)
			if p != q || p.Left() != 34 || o.Feed != 36 || o.LegacyGoods != 5 || s.BagQty(item) != StackLimit {
				t.Fatalf("commit = %+v", p)
			}
			if repeat := s.CollectPenYield(i); repeat.Taken() != 0 || repeat.Left() != 34 {
				t.Fatalf("repeat=%+v", repeat)
			}
			for j, a := range o.Herd {
				want := 3 - max(0, min(3, 7-j*3))
				if a.Goods != want || a.ID != before[j].ID {
					t.Fatalf("stall %d=%+v want goods=%d", j, a, want)
				}
			}
			if !s.Ship(ProduceItem(CropWheat), 2*StackLimit) {
				t.Fatal("could not free two inventory slots")
			}
			if got := s.CollectPenYield(i); got.ProductToBag != 29 || got.LegacyToBag != 5 || got.Left() != 0 || s.BagQty(item) != StackLimit+29 || s.BagQty(LegacyItem) != 5 {
				t.Fatalf("overflow collection: %+v", got)
			}
			if o.Feed != 36 || o.LegacyGoods != 0 {
				t.Fatal("feed or legacy mutated incorrectly")
			}
		})
	}
}

// A one-ration dawn for each index of the largest herd is a direct fairness
// witness: the scarce ration visits every stable stall exactly once, including
// indices 4–11 that the prior fixed-four forecast could not reach.
func TestPenCapacitySingleRationRotatesThroughAllTwelve(t *testing.T) {
	s, i := fixturePenHerd(t, Coop, MaxPenHerd)
	o := &s.Objects[i]
	s.Economy.Bag = map[FarmItem]int{}
	wins := make(map[int]int)
	for d := 0; d < MaxPenHerd; d++ {
		s.Economy.Bag[RationItem] = 1
		if got := s.FeedPenForDawn(i); got != 1 {
			t.Fatalf("day %d loaded %d", d, got)
		}
		j := s.NextDawnDay() % MaxPenHerd
		p := s.NextPenDawn(i)
		if p.Producing != 1 || p.NeedsFeed != MaxPenHerd-1 || p.Full != 0 || p.Status[j] != PenWillProduce {
			t.Fatalf("day %d forecast %+v", d, p)
		}
		id := o.Herd[j].ID
		s.Advance(s.NextDawnDay()*Day + 360 - s.Minutes)
		for k, a := range o.Herd {
			want := 0
			if k == j {
				want = 1
			}
			if a.Goods != want {
				t.Fatalf("day %d wrong stall %d: %+v", d, k, a)
			}
		}
		wins[id]++
		if got := s.CollectPenYield(i); got.Taken() != 1 || got.Left() != 0 {
			t.Fatalf("day %d collection %+v", d, got)
		}
	}
	if len(wins) != MaxPenHerd || s.BagQty(EggItem) != MaxPenHerd {
		t.Fatalf("fairness failed: %v", wins)
	}
	for _, a := range o.Herd {
		if wins[a.ID] != 1 {
			t.Fatalf("ID %d received %d rations", a.ID, wins[a.ID])
		}
	}
}
