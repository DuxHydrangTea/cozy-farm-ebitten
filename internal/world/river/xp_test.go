package river

import (
	"math"
	"testing"
)

func TestXPProgressBoundaries(t *testing.T) {
	for _, tc := range []struct {
		total int64
		want  XPProgressView
	}{
		{-1, XPProgressView{1, 0, 100, 0}},
		{0, XPProgressView{1, 0, 100, 0}},
		{99, XPProgressView{1, 99, 100, 99}},
		{100, XPProgressView{2, 0, 145, 100}},
		{244, XPProgressView{2, 144, 145, 244}},
		{245, XPProgressView{3, 0, 200, 245}},
		{246, XPProgressView{3, 1, 200, 246}},
		{710, XPProgressView{5, 0, 340, 710}},
		{3360, XPProgressView{10, 0, 865, 3360}},
	} {
		if got := XPProgress(tc.total); got != tc.want {
			t.Errorf("XPProgress(%d) = %+v, want %+v", tc.total, got, tc.want)
		}
	}
}

// Independent iterative oracle visits every exact threshold and prior XP
// through the technical bound. The production implementation never scans.
func TestXPProgressAllThresholds(t *testing.T) {
	var start int64
	for level := int64(1); start <= MaxTotalXP; level++ {
		n := level - 1
		required := 100 + 40*n + 5*n*n
		for _, current := range []int64{0, min(required-1, MaxTotalXP-start)} {
			total := start + current
			want := XPProgressView{level, current, required, total}
			if got := XPProgress(total); got != want {
				t.Fatalf("XPProgress(%d) = %+v, want %+v", total, got, want)
			}
		}
		start += required
	}
	if got, want := XPProgress(math.MaxInt64), XPProgress(MaxTotalXP); got != want {
		t.Fatalf("high view input = %+v, want %+v", got, want)
	}
	if got := testing.AllocsPerRun(100, func() { _ = XPProgress(MaxTotalXP) }); got != 0 {
		t.Fatalf("view allocations = %v, want 0", got)
	}
}

func TestXPAwardEventTable(t *testing.T) {
	for _, tc := range []struct {
		event XPEvent
		base  int64
		timed bool
	}{
		{XPCrop, 4, true}, {XPAnimal, 6, true}, {XPHive, 6, true},
		{XPProcess, 5, true}, {XPFish, 6, false}, {XPTree, 4, false},
		{XPResource, 3, false}, {0, 0, false}, {-1, 0, false}, {99, 0, false},
	} {
		for _, d := range []struct{ minutes, hours int64 }{
			{math.MinInt64, 0}, {-1, 0}, {0, 0}, {1, 1}, {59, 1},
			{60, 1}, {61, 2}, {300, 5}, {1380, 23}, {1381, 24},
			{1440, 24}, {1441, 24}, {math.MaxInt64, 24},
		} {
			want := tc.base
			if tc.timed {
				want += d.hours
			}
			if got := XPFor(tc.event, d.minutes); got != want {
				t.Errorf("XPFor(%d, %d) = %d, want %d", tc.event, d.minutes, got, want)
			}
		}
	}
}

func TestXPAwardSaturatesAndPreservesWateringLevel(t *testing.T) {
	s := &State{Level: 3, Coins: 42, Can: 35}
	s.AwardXP(246)
	s.AwardXP(0)
	s.AwardXP(math.MinInt64)
	if s.TotalXP != 246 || XPProgress(s.TotalXP).Level != 3 ||
		s.Level != 3 || s.Capacity() != 80 || s.Coins != 42 || s.Can != 35 {
		t.Fatalf("award changed unrelated state: xp=%d level=%d coins=%d can=%d", s.TotalXP, s.Level, s.Coins, s.Can)
	}
	s.AwardXP(math.MaxInt64)
	s.AwardXP(1)
	if s.TotalXP != MaxTotalXP {
		t.Fatalf("saturation = %d, want %d", s.TotalXP, MaxTotalXP)
	}
	for _, invalid := range []int64{-1, MaxTotalXP + 1} {
		s.TotalXP = invalid
		s.AwardXP(1)
		if s.TotalXP != invalid {
			t.Fatalf("award repaired invalid state %d", invalid)
		}
	}
	if fresh := New(); fresh.TotalXP != 0 || XPProgress(fresh.TotalXP).Level != 1 {
		t.Fatal("fresh farm inherited XP")
	}
}
