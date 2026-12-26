package river

import (
	"fmt"
	"slices"
	"testing"
)

func TestPenForecastMatchesDawn(t *testing.T) {
	cases := []struct {
		name  string
		feed  int
		goods [4]int
	}{
		{"partial_mixed", 1, [4]int{3, 3, 0, 2}},
		{"full_stock_keeps_feed", 4, [4]int{3, 3, 3, 3}},
		{"enough_for_non_full", 3, [4]int{1, 3, 2, 3}},
		{"no_feed", 0, [4]int{2, 2, 0, 3}},
		{"short_rations_rotate", 1, [4]int{0, 0, 0, 0}},
	}
	for _, tc := range cases {
		for day := 1; day <= 4; day++ {
			t.Run(fmt.Sprintf("%s_day%d", tc.name, day), func(t *testing.T) {
				s := New()
				idx := -1
				for i, o := range s.Objects {
					if o.Kind == Coop {
						idx = i
						break
					}
				}
				if idx < 0 {
					t.Fatal("starter coop not present")
				}
				o := &s.Objects[idx]
				for len(o.Herd) < 4 {
					if !s.BuyAnimal(idx) {
						t.Fatal("could not fill fixture coop")
					}
				}
				o.Feed = tc.feed
				for i, g := range tc.goods {
					o.Herd[i].Goods = g
				}
				s.Advance(day*Day - 1)
				// Set the feed and stock just before 06:00; prior dawns in this
				// disposable fixture must not alter the measured scenarios.
				o.Feed = tc.feed
				for i, g := range tc.goods {
					o.Herd[i].Goods = g
				}
				herd := slices.Clone(o.Herd)
				forecast := s.NextPenDawn(idx)
				if !slices.Equal(o.Herd, herd) || o.Feed != tc.feed {
					t.Fatal("forecast changed the state")
				}
				wantFeed := tc.feed
				want := [MaxPenHerd]PenDawnStatus{}
				wantReady, wantFull, wantHungry := 0, 0, 0
				for j := range tc.goods {
					k := (day + j) % len(tc.goods)
					if tc.goods[k] >= 3 {
						want[k] = PenStorageFull
						wantFull++
					} else if wantFeed > 0 {
						want[k] = PenWillProduce
						wantReady++
						wantFeed--
					} else {
						want[k] = PenNeedsFeed
						wantHungry++
					}
				}
				if forecast.Status != want || forecast.Producing != wantReady || forecast.Full != wantFull || forecast.NeedsFeed != wantHungry {
					t.Fatalf("forecast = %+v; want statuses %v and %d/%d/%d counts", forecast, want, wantReady, wantFull, wantHungry)
				}
				s.Advance(1)
				if o.Feed != wantFeed {
					t.Fatalf("feed left=%d, want %d", o.Feed, wantFeed)
				}
				for i, a := range o.Herd {
					expected := tc.goods[i]
					if want[i] == PenWillProduce {
						expected++
					}
					if a.ID != herd[i].ID || a.Goods != expected {
						t.Fatalf("stall %d = %+v; expected ID %d and %d goods", i, a, herd[i].ID, expected)
					}
				}
			})
		}
	}
}

func TestPenForecastNonPenIsEmpty(t *testing.T) {
	s := New()
	for i, o := range s.Objects {
		if !o.Kind.Pen() && s.NextPenDawn(i) != (PenDawnForecast{}) {
			t.Fatalf("non-pen %v had a forecast", o.Kind)
		}
	}
	if s.NextPenDawn(-1) != (PenDawnForecast{}) {
		t.Fatal("invalid pen index was not empty")
	}
}
