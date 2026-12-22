package river

import (
	"fmt"
	"math"
	"reflect"
	"testing"
)

func denseAdvanceFixture(n, growth int, ledger bool) *State {
	s := New()
	s.DebugGrowth = growth
	s.Fields = make(map[int]Plot, n)
	if ledger {
		s.Economy.Bag[EggItem] = 2
		if !s.Ship(EggItem, 2) {
			panic("shipping fixture")
		}
		for i, o := range s.Objects {
			if o.Kind.Pen() {
				s.FeedPen(i)
			}
		}
		s.Stock[Mill] = 1
		found := false
		for row := 57; row < 63 && !found; row++ {
			for col := 80; col < 105; col++ {
				f := At(row, col)
				if s.Place(Object{Kind: Mill, Foot: f}, -1, true) == "" {
					s.Objects[s.Index(f)].Work = 6
					found = true
					break
				}
			}
		}
		if !found {
			panic("real workshop could not be placed")
		}
	}
	crops := Crops()
	for id := 0; id < Size && len(s.Fields) < n; id++ {
		x := From(id)
		if !s.CanCultivate(x) {
			continue
		}
		j := len(s.Fields)
		p := Plot{Moist: float64((j * 23) % 101)}
		if j%11 == 0 {
			p = Plot{Bare: true}
		} else if j%4 != 2 {
			p.Planted, p.Crop, p.Growth = true, crops[j%len(crops)], float64((j*17)%101)/100
		}
		s.Fields[id] = p
	}
	if len(s.Fields) != n {
		panic("not enough realistic soil")
	}
	return s
}

func TestRiverDenseAdvanceIsEqualToOriginalMapClock(t *testing.T) {
	for _, tc := range []struct{ plots, growth, minutes, start int }{
		{0, 0, Day, 0}, {12, 1, Day, 360}, {63, 60, Day, 359}, {64, 1, 1, 1439}, {64, 1, 59, 83}, {64, 1, 60, 359}, {64, 60, 61, 360},
		{128, 120, 0, 65}, {256, 0, Day, 100}, {257, 60, 2*Day + 1, 359}, {1024, 1, Day, 1439}, {1024, 120, Day, 1},
	} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			a, b := denseAdvanceFixture(tc.plots, tc.growth, true), denseAdvanceFixture(tc.plots, tc.growth, true)
			a.advanceMapOracle(tc.start)
			b.advanceMapOracle(tc.start)
			beforeMap := a.Fields
			a.Advance(tc.minutes)
			b.advanceMapOracle(tc.minutes)
			for id, want := range b.Fields {
				got, ok := a.Fields[id]
				if !ok || math.Float64bits(got.Moist) != math.Float64bits(want.Moist) || math.Float64bits(got.Growth) != math.Float64bits(want.Growth) {
					t.Fatalf("field %d floating-point state differed at bit level", id)
				}
			}
			if !reflect.DeepEqual(a, b) {
				for id, want := range b.Fields {
					if got := a.Fields[id]; got != want {
						t.Fatalf("field %d differed: %+v / %+v", id, got, want)
					}
				}
				t.Fatalf("clock, weather, payout, herd or machine state differed")
			}
			if !reflect.DeepEqual(beforeMap, b.Fields) {
				t.Fatal("batch replaced the original map instead of updating it")
			}
		})
	}
}

func BenchmarkRiverPlotSleepPaths(b *testing.B) {
	for _, count := range []int{12, 64, 256, 1024} {
		for _, growth := range []int{1, 60} {
			for _, impl := range []string{"prior", "dense"} {
				b.Run(fmt.Sprintf("%dplots/x%d/%s", count, growth, impl), func(b *testing.B) {
					b.ReportAllocs()
					for range b.N {
						b.StopTimer()
						s := denseAdvanceFixture(count, growth, false)
						b.StartTimer()
						if impl == "prior" {
							s.advanceMapOracle(Day)
						} else {
							s.Advance(Day)
						}
					}
				})
			}
		}
	}
}

func (s *State) advanceMapOracle(minutes int) {
	w := s.weather()
	for range minutes {
		// A dry, clear 24-hour cycle averages exactly 40 points of evaporation.
		loss := 40.0 / Day * (1 - .35*math.Cos(2*math.Pi*s.Hour()/24)) * (1 - .45*w.clouds())
		rain := w.rain()
		for id, p := range s.Fields {
			if p.Bare {
				continue
			}
			if p.Planted && p.Growth < 1 {
				for range max(1, min(120, s.DebugGrowth)) {
					p.growMinute()
					if p.Growth >= 1 {
						break
					}
				}
			}
			p.Moist = min(100, max(0, p.Moist+rain*.8-loss))
			s.Fields[id] = p
		}
		s.Minutes++
		w.advance()
		s.Phase, s.Remaining, s.Seed = w.phase, w.remaining, w.seed
		if s.Minutes%Day == 360 {
			s.settleFarm()
		}
		if s.Minutes%60 == 0 {
			for i := range s.Objects {
				o := &s.Objects[i]
				if o.Work > 0 {
					o.Work--
					if o.Work == 0 {
						o.Stored += legacyBatchOutput
					}
				}
			}
		}
	}
}
