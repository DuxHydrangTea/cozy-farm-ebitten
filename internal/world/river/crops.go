package river

// Crop is a stable save-file ID. Append new IDs without reordering. The zero
// value is wheat, so planted fields from older Riverside saves stay wheat.
type Crop uint8

const (
	CropWheat Crop = iota
	CropTomato
	CropCarrot
	CropEggplant
	CropCorn
	CropPumpkin
	CropWhiteCarrot
	CropCabbage
	CropCucumber
	CropChili
	CropRedPepper
	CropYellowPepper
	CropGreenPepper
	CropWatermelon
	CropSunflower
	CropGarlic
	CropPotato
	CropStrawberry
	CropBeetroot
	CropBrownOnion
	CropLeek
	CropGrape
	CropPurpleBerry
	CropApple
	CropCherry
	CropPeach
	CropPear
	CropRedBerry
	cropCount
)

const (
	CropOrangePepper = CropYellowPepper
	CropGreenSquash  = CropWatermelon
	CropWhiteOnion   = CropGarlic
	CropRadish       = CropBeetroot
)

type cropRule struct {
	name  string
	days  float64 // At full moisture; the shared moisture rule varies actual growth.
	coins int
}

var cropRules = [cropCount]cropRule{
	CropWheat:        {"Lúa mì", 3, 6},
	CropTomato:       {"Cà chua", 3.5, 7},
	CropCarrot:       {"Cà rốt", 2.5, 5},
	CropEggplant:     {"Cà tím", 3.5, 7},
	CropCorn:         {"Ngô", 4, 8},
	CropPumpkin:      {"Bí ngô", 4.5, 9},
	CropWhiteCarrot:  {"Cà rốt trắng", 2.5, 5},
	CropCabbage:      {"Bắp cải", 3, 6},
	CropCucumber:     {"Dưa leo", 3, 6},
	CropChili:        {"Ớt", 3, 6},
	CropRedPepper:    {"Ớt chuông đỏ", 3.5, 7},
	CropYellowPepper: {"Ớt chuông vàng", 3.5, 7},
	CropGreenPepper:  {"Ớt chuông xanh", 3.5, 7},
	CropWatermelon:   {"Dưa hấu", 4, 8},
	CropSunflower:    {"Hướng dương", 4, 8},
	CropGarlic:       {"Tỏi", 3, 6},
	CropPotato:       {"Khoai tây", 3.5, 7},
	CropStrawberry:   {"Dâu tây", 3, 6},
	CropBeetroot:     {"Củ dền", 2.5, 5},
	CropBrownOnion:   {"Hành tây", 3, 6},
	CropLeek:         {"Tỏi tây", 3.5, 7},
	CropGrape:        {"Nho", 4.5, 9},
	CropPurpleBerry:  {"Quả mọng tím", 4, 8},
	CropApple:        {"Táo", 6, 12},
	CropCherry:       {"Anh đào", 6, 12},
	CropPeach:        {"Đào", 6, 12},
	CropPear:         {"Lê", 6, 12},
	CropRedBerry:     {"Quả mọng đỏ", 4, 8},
}

func (c Crop) Valid() bool { return c < cropCount && cropRules[c].name != "" }

func (c Crop) rule() cropRule {
	if !c.Valid() {
		c = CropWheat
	}
	return cropRules[c]
}

func (c Crop) Name() string         { return c.rule().name }
func (c Crop) HarvestCoins() int    { return c.rule().coins }
func (c Crop) growMinutes() float64 { return c.rule().days * Day }

// Crops returns the selectable crop types in planting order.
func Crops() []Crop {
	out := make([]Crop, 0, cropCount)
	for c := Crop(0); c < cropCount; c++ {
		if c.Valid() {
			out = append(out, c)
		}
	}
	return out
}

// CycleCrop changes the session-only sowing selection, wrapping at both ends.
func (s *State) CycleCrop(dir int) Crop {
	if !s.SelectedCrop.Valid() {
		s.SelectedCrop = CropWheat
	}
	if dir == 0 {
		return s.SelectedCrop
	}
	step := 1
	if dir < 0 {
		step = -1
	}
	n := int(cropCount)
	for i := 0; i < n; i++ {
		s.SelectedCrop = Crop((int(s.SelectedCrop) + n + step) % n)
		if s.SelectedCrop.Valid() {
			return s.SelectedCrop
		}
	}
	return CropWheat
}

// Orchard crops stay rooted after fruit is picked and can be removed with Clear.
func (c Crop) Orchard() bool { return c >= CropApple && c <= CropPear }

const orchardFruitingStart = .8
const orchardFruitSlowdown = 2.5

// CropCyclePhase separates the canopy and fruiting parts of a perennial
// crop's existing progress meter. It does not change saved growth units.
type CropCyclePhase uint8

const (
	CropCycleAnnual CropCyclePhase = iota
	CropCycleCanopy
	CropCycleFruit
)

// CropTiming exposes a phase-local progress bar and an estimate to harvest
// under ideal moisture. The same fruiting boundary and rate drive growMinute.
type CropTiming struct {
	Phase       CropCyclePhase
	Fraction    float64
	WetDaysLeft float64
}

// HarvestSchedule is expressed in game days of continuous ideal moisture.
// RecurringWetDays is zero when the plant is harvested only once.
type HarvestSchedule struct {
	FirstWetDays, RecurringWetDays float64
}

// IdealHarvestSchedule uses the simulation's existing canopy and fruit phases
// and the same reset point as Reap. It does not predict weather or a date.
func (c Crop) IdealHarvestSchedule() HarvestSchedule {
	if !c.Valid() {
		return HarvestSchedule{}
	}
	first := Plot{Crop: c}.Timing().WetDaysLeft
	var recurring float64
	if c.Orchard() {
		recurring = Plot{Crop: c, Growth: orchardFruitingStart}.Timing().WetDaysLeft
	}
	return HarvestSchedule{FirstWetDays: first, RecurringWetDays: recurring}
}

func (p Plot) Timing() CropTiming {
	progress := min(1., max(0., p.Growth))
	out := CropTiming{Phase: CropCycleAnnual, Fraction: progress, WetDaysLeft: (1 - progress) * p.Crop.WetDays()}
	if !p.Crop.Orchard() {
		return out
	}
	if progress < orchardFruitingStart {
		out.Phase = CropCycleCanopy
		out.Fraction = progress / orchardFruitingStart
	} else {
		out.Phase = CropCycleFruit
		out.Fraction = (progress - orchardFruitingStart) / (1 - orchardFruitingStart)
	}
	out.WetDaysLeft = p.Crop.WetDays() * (max(0., orchardFruitingStart-progress) +
		orchardFruitSlowdown*(1-max(progress, orchardFruitingStart)))
	return out
}

func (p *Plot) growMinute() {
	duration := p.Crop.growMinutes()
	if p.Crop.Orchard() && p.Growth >= orchardFruitingStart {
		// Give both a fresh tree and a picked tree time to set and ripen fruit.
		duration *= orchardFruitSlowdown
	}
	p.Growth += GrowthRate(p.Moist) / duration
	if p.Growth >= 1-1e-12 {
		p.Growth = 1
	}
}
