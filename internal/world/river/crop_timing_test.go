package river_test

import (
	"math"
	"testing"

	"cozyfarm.local/golang/internal/world/river"
)

func TestCropTimingUsesSeparateCanopyAndFruitCycles(t *testing.T) {
	for _, row := range []struct {
		crop           river.Crop
		grow           float64
		phase          river.CropCyclePhase
		bar, remaining float64
	}{
		{river.CropWheat, .4, river.CropCycleAnnual, .4, .6},
		{river.CropApple, 0, river.CropCycleCanopy, 0, 1.3},
		{river.CropApple, .4, river.CropCycleCanopy, .5, .9},
		{river.CropApple, .8, river.CropCycleFruit, 0, .5},
		{river.CropCherry, .9, river.CropCycleFruit, .5, .25},
		{river.CropPeach, 1, river.CropCycleFruit, 1, 0},
		{river.CropPear, 1, river.CropCycleFruit, 1, 0},
	} {
		p := river.Plot{Crop: row.crop, Growth: row.grow, Planted: true}
		got := p.Timing()
		if got.Phase != row.phase || math.Abs(got.Fraction-row.bar) > 1e-10 || math.Abs(got.WetDaysLeft-row.remaining*row.crop.WetDays()) > 1e-10 {
			t.Errorf("%s at %.2f: %+v", row.crop.Name(), row.grow, got)
		}
	}
}

func TestCropTimingAfterActualOrchardHarvest(t *testing.T) {
	s := river.New()
	s.DebugGrowth = 120
	p, d := river.At(59, 94), river.At(0, 1)
	s.SelectedCrop = river.CropApple
	if !s.BuySeeds(river.CropApple, 1) || s.Use(river.Sow, p, d, 0) != 1 {
		t.Fatal("failed to plant apple tree")
	}
	for i := 0; i < river.Day && s.Fields[p.ID()].Growth < 1; i++ {
		s.Can = s.Capacity()
		s.Use(river.Pour, p, d, 0)
		s.Advance(1)
	}
	if s.Use(river.Reap, p, d, 0) != 1 {
		t.Fatal("failed to harvest apple")
	}
	f := s.Fields[p.ID()]
	if timing := f.Timing(); !f.Planted || f.Growth != .8 || timing.Phase != river.CropCycleFruit || timing.Fraction != 0 || s.BagQty(river.ProduceItem(river.CropApple)) != 1 {
		t.Fatalf("did not start next lứa quả from 0%%, plot %+v; timing %+v", f, timing)
	}
	s.Advance(1)
	if timing := s.Fields[p.ID()].Timing(); timing.Phase != river.CropCycleFruit || timing.Fraction <= 0 || timing.Fraction >= 1 {
		t.Fatal("next crop didn't progress", timing)
	}
}

func TestIdealHarvestScheduleMatchesRealGrowAndReap(t *testing.T) {
	for _, c := range river.Crops() {
		t.Run(c.Name(), func(t *testing.T) {
			s := river.New()
			q, dir := river.At(59, 94), river.At(0, 1)
			s.SelectedCrop = c
			if !s.BuySeeds(c, 1) || s.Use(river.Sow, q, dir, 0) != 1 {
				t.Fatal("seed fixture failed")
			}
			s.Fields = map[int]river.Plot{q.ID(): s.Fields[q.ID()]}
			plan := c.IdealHarvestSchedule()
			ripe := func(wetDays float64) {
				t.Helper()
				want := wetDays * float64(river.Day)
				ticks := 0
				for s.Fields[q.ID()].Growth < 1 && ticks < int(math.Ceil(want))+3 {
					f := s.Fields[q.ID()]
					f.Moist = 60 // Explicit ideal moisture, normal 1× tick speed.
					s.Fields[q.ID()] = f
					s.Advance(1)
					ticks++
				}
				if s.Fields[q.ID()].Growth != 1 || math.Abs(float64(ticks)-want) > 2 {
					t.Fatalf("ideal schedule %.3f min vs %d actual ticks; crop=%+v", want, ticks, s.Fields[q.ID()])
				}
			}
			ripe(plan.FirstWetDays)
			before := s.Coins
			if s.Use(river.Reap, q, dir, 0) != 1 || s.Coins != before || s.BagQty(river.ProduceItem(c)) != 1 {
				t.Fatal("forecast modified harvest accounting")
			}
			if !c.Orchard() {
				if plan.RecurringWetDays != 0 || s.Fields[q.ID()].Planted {
					t.Fatal("annual incorrectly advertised as recurring")
				}
				return
			}
			after := s.Fields[q.ID()]
			if !after.Planted || plan.RecurringWetDays <= 0 || after.Timing().WetDaysLeft != plan.RecurringWetDays {
				t.Fatal("orchard repeat schedule mismatched actual Reap")
			}
			ripe(plan.RecurringWetDays)
		})
	}
}
