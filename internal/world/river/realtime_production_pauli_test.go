package river

import (
	"math"
	"reflect"
	"testing"
)

func pauliRTConfig() *RealtimeProductionRules {
	r := &RealtimeProductionRules{HiveCycleMinutes: 360, OakGrowMinutes: 1080, BirchGrowMinutes: 1440, SpruceGrowMinutes: 1800}
	for c := Crop(0); c < cropCount; c++ {
		r.CropMinutes[c] = 300
		if c.Orchard() {
			r.CropMinutes[c] = 1300
			r.OrchardRegrowMinutes[c] = 400
		}
	}
	return r
}
func TestPauliRealtimeCropPhaseAndMoisture(t *testing.T) {
	s := New()
	s.RealtimeRules = pauliRTConfig()
	p := Plot{Crop: CropWheat, Planted: true, Moist: 100}
	for range 299 {
		s.GrowCropMinute(&p)
	}
	if !(p.Growth < 1 && p.Growth > .99) {
		t.Fatal(p)
	}
	s.GrowCropMinute(&p)
	if p.Growth != 1 {
		t.Fatal(p)
	}
	p = Plot{Crop: CropApple, Planted: true, Moist: 100}
	for range 799 {
		s.GrowCropMinute(&p)
	}
	if p.Growth >= .8 || s.CropTiming(p).Phase != CropCycleCanopy {
		t.Fatal(p, s.CropTiming(p))
	}
	s.GrowCropMinute(&p)
	if math.Abs(p.Growth-.8) > 1e-12 || s.CropTiming(p).Phase != CropCycleFruit {
		t.Fatal(p, s.CropTiming(p))
	}
	if eta := s.CropTiming(p).WetDaysLeft * Day; math.Abs(eta-500) > 1e-8 {
		t.Fatal(eta)
	}
	for range 499 {
		s.GrowCropMinute(&p)
	}
	if p.Growth >= 1 {
		t.Fatal("early first fruit")
	}
	s.GrowCropMinute(&p)
	if p.Growth != 1 {
		t.Fatal(p)
	}
	p.Growth = .8
	p.OrchardPicked = true
	if eta := s.CropTiming(p).WetDaysLeft * Day; math.Abs(eta-400) > 1e-8 {
		t.Fatal(eta)
	}
	for range 399 {
		s.GrowCropMinute(&p)
	}
	if p.Growth >= 1 {
		t.Fatal("early regrow")
	}
	s.GrowCropMinute(&p)
	if p.Growth != 1 {
		t.Fatal(p)
	}
	p = Plot{Crop: CropApple, Planted: true, Moist: 0, Growth: .7999}
	s.GrowCropMinute(&p)
	if p.Growth <= .8 {
		t.Fatal("lost crossing budget", p)
	}
	want := .8 + (.25-.1)*.2/500
	if math.Abs(p.Growth-want) > 1e-12 {
		t.Fatal(p.Growth, want)
	}
	// Wet-day ideal schedule is consistent with direct minute steps.
	sch := s.CropHarvestSchedule(CropApple)
	if math.Abs(sch.FirstWetDays*Day-1300) > 1e-8 || math.Abs(sch.RecurringWetDays*Day-400) > 1e-8 {
		t.Fatal(sch)
	}
	legacy := New()
	q := Plot{Crop: CropApple, Moist: 0, Growth: .79}
	copy := q
	legacy.GrowCropMinute(&q)
	copy.growMinute()
	if q != copy || legacy.CropTiming(q) != q.Timing() {
		t.Fatal("legacy changed")
	}
}
func TestPauliRealtimeHiveCycleAndRebase(t *testing.T) {
	s := cleanPastureFixture(t)
	s.Coins = 500
	hiveDo(t, s, HiveActionRequest{Action: HiveBuy, Quantity: 1})
	place := HiveActionRequest{Action: HivePlace}
	place.ToCell = hiveSpot(t, s, place)
	v := hiveDo(t, s, place).Hive
	oldNow := s.Minutes
	s.Advance(720)
	oldNow += 720
	s.RealtimeRules = pauliRTConfig()
	s.Minutes = oldNow - 100
	if err := s.RebaseRealtimeHives(oldNow); err != nil {
		t.Fatal(err)
	}
	after := rtHiveView(s, v.ID)
	if after.Honey != 0 || after.NextReadyMinute != s.Minutes+180 {
		t.Fatal(after)
	}
	s.Advance(179)
	if rtHiveView(s, v.ID).Honey != 0 {
		t.Fatal("early honey")
	}
	s.Advance(1)
	if rtHiveView(s, v.ID).Honey != 3 {
		t.Fatal("due honey")
	}
	s.Advance(360 * 10)
	full := rtHiveView(s, v.ID)
	if full.Honey != 8 || full.NextReadyMinute != s.Minutes+360 {
		t.Fatal(full)
	}
	s.Player = s.Objects[s.Index(full.Cell)].Door().Center()
	hiveDo(t, s, HiveActionRequest{Action: HiveCollect, HiveID: v.ID, FromCell: v.Cell})
	s.Advance(359)
	if rtHiveView(s, v.ID).Honey != 0 {
		t.Fatal("debt")
	}
	s.Advance(1)
	if rtHiveView(s, v.ID).Honey != 3 {
		t.Fatal("next cycle")
	}
	hiveDo(t, s, HiveActionRequest{Action: HiveBuy, Quantity: 1})
	req := HiveActionRequest{Action: HivePlace}
	req.ToCell = hiveSpot(t, s, req)
	hiveDo(t, s, req)
	newV, _ := s.HiveViewAt(req.ToCell)
	if newV.NextReadyMinute != s.Minutes+361 {
		t.Fatal(newV)
	}
}
func TestPauliRealtimeWoodMinuteAndMigration(t *testing.T) {
	s := New()
	s.RealtimeRules = pauliRTConfig()
	for _, sp := range TreeCatalog() {
		s.Minutes = 360
		o := s.newPlantedTree(sp, At(70, 120))
		mid, mature := o.PlantedTree.MidMinute, o.PlantedTree.MatureMinute
		if mature != 361+s.TreeGrowMinutes(sp.ID) || mid != (361+(s.TreeGrowMinutes(sp.ID)+1)/2) {
			t.Fatal(o.PlantedTree)
		}
		for _, x := range []struct {
			at   int
			want TreeStage
		}{{mid - 1, TreeYoung}, {mid, TreeMid}, {mature - 1, TreeMid}, {mature, TreeMature}} {
			s.Minutes = x.at
			if s.TreeStage(o) != x.want {
				t.Fatal(sp.ID, x, s.TreeStage(o))
			}
		}
	}
	// Same care-day alignment back by 100min, young/mid/mature preserved.
	for _, stage := range []TreeStage{TreeYoung, TreeMid, TreeMature} {
		legacy := New()
		legacy.Minutes = 360
		sp := TreeCatalog()[0]
		o := legacy.newPlantedTree(sp, At(70, 120))
		legacy.Objects = append(legacy.Objects, o)
		oldMid := o.PlantedTree.MidDawn*Day + 360
		oldMature := o.PlantedTree.MatureDawn*Day + 360
		oldNow := 360 + Day/2
		if stage == TreeMid {
			oldNow = oldMid + Day/2
		}
		if stage == TreeMature {
			oldNow = oldMature + Day/2
			o.ChopDamage = 2
			legacy.Objects[len(legacy.Objects)-1] = o
		}
		legacy.Minutes = oldNow
		if legacy.TreeStage(o) != stage {
			t.Fatal("fixture")
		}
		old := *o.PlantedTree
		legacy.RealtimeRules = pauliRTConfig()
		legacy.Minutes = oldNow - 100
		if err := legacy.RebaseRealtimeTrees(oldNow); err != nil {
			t.Fatal(err)
		}
		after := legacy.Objects[len(legacy.Objects)-1]
		if legacy.TreeStage(after) != stage || after.PlantedTree.ID != old.ID || after.ChopDamage != o.ChopDamage || after.PlantedTree.MidDawn != old.MidDawn || after.PlantedTree.MatureDawn != old.MatureDawn || !reflect.DeepEqual(*o.PlantedTree, old) {
			t.Fatal(stage, after)
		}
		if stage == TreeYoung && after.PlantedTree.MidMinute-legacy.Minutes != 405 {
			t.Fatal("young phase fraction", after.PlantedTree)
		}
		if stage == TreeMid && after.PlantedTree.MatureMinute-legacy.Minutes != 270 {
			t.Fatal("mid fraction", after.PlantedTree)
		}
	}
}

func rtHiveView(s *State, id uint64) HiveView { v, _ := s.HiveView(id); return v }

// Compare the actual map loop and dense path on the same authored logical
// weather timeline. The pre-step moisture rate is observed on the first tick.
func TestPauliRealtimeDenseDryRainEquivalence(t *testing.T) {
	build := func() *State {
		s := New()
		s.RealtimeRules = pauliRTConfig()
		s.Minutes, s.Phase, s.Remaining = 720, 0, 20
		s.Fields = map[int]Plot{}
		for id := 0; id < Size && len(s.Fields) < 80; id++ {
			cell := From(id)
			if Land(cell) != Grass || s.Index(cell) >= 0 {
				continue
			}
			crop := CropWheat
			if len(s.Fields)%3 == 0 {
				crop = CropApple
			}
			s.Fields[id] = Plot{Moist: float64(len(s.Fields)%4) * 20, Growth: float64(len(s.Fields)%8) / 10, Crop: crop, Planted: true}
		}
		if len(s.Fields) != 80 {
			t.Fatal("fixture")
		}
		return s
	}
	dense, step := build(), build()
	rain, dry := false, false
	dense.Advance(720)
	for range 720 {
		if step.Rain() > 0 {
			rain = true
		} else {
			dry = true
		}
		step.Advance(1)
	}
	if !rain || !dry {
		t.Fatalf("weather witness rain=%v dry=%v", rain, dry)
	}
	if !reflect.DeepEqual(dense.Fields, step.Fields) || dense.Minutes != step.Minutes || dense.Phase != step.Phase || dense.Remaining != step.Remaining || dense.Seed != step.Seed {
		t.Fatal("batch differs from minute replay")
	}
}
