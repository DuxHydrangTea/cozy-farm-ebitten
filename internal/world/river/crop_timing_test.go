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
