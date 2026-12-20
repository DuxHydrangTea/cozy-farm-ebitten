package save

import "cozyfarm.local/golang/internal/farm"

// Farm maps the playable Go domain. Keep this snapshot as the baseline when writing
// it back: unported Market Supply and NPC quest fields otherwise have no domain owner.
func (v Snapshot) Farm() (farm.State, error) {
	if e := v.Validate(); e != nil {
		return farm.State{}, e
	}
	s := farm.New()
	s.Day = v.Day
	s.Level = v.Level
	s.Coins = v.Coins
	s.Slot = v.Slot
	s.Clock = v.Clock
	s.Area = v.Area
	s.Player = farm.Vec{X: v.Player[0], Y: v.Player[1]}
	s.Inv = v.Inv
	s.Stash = v.Stash
	s.FieldCells = v.FieldCells
	s.OrderClaimDay = v.OrderClaimDay
	s.MarketSupplyDay = v.MarketSupplyDay
	for i, p := range v.Plots {
		s.Plots[i] = farm.Plot{Crop: p.Crop, Growth: p.Growth, Fertilized: p.Fertilized}
	}
	for i, a := range v.Animals {
		s.Animals[i] = farm.Animal{Kind: a.Kind, Feed: a.Feed, Progress: a.Progress}
	}
	return s, nil
}
func FromFarm(s farm.State, baseline *Snapshot) (Snapshot, error) {
	v := Snapshot{}
	if baseline != nil {
		v = *baseline
	}
	v.Day = s.Day
	v.Level = s.Level
	v.Coins = s.Coins
	v.Slot = s.Slot
	v.Clock = s.Clock
	v.Area = s.Area
	v.Player = [2]float64{s.Player.X, s.Player.Y}
	v.Inv = s.Inv
	v.Stash = s.Stash
	v.FieldCells = s.FieldCells
	v.OrderClaimDay = s.OrderClaimDay
	v.MarketSupplyDay = s.MarketSupplyDay
	for i, p := range s.Plots {
		v.Plots[i] = Plot{Crop: p.Crop, Growth: p.Growth, Fertilized: p.Fertilized}
	}
	for i, a := range s.Animals {
		v.Animals[i] = Animal{Kind: a.Kind, Feed: a.Feed, Progress: a.Progress}
	}
	if e := v.Validate(); e != nil {
		return Snapshot{}, e
	}
	v.SourceVersion = versionFor(v)
	return v, nil
}
