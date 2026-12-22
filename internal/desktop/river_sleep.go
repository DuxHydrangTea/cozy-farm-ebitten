package desktop

import r "cozyfarm.local/golang/internal/world/river"

const riverSleepHint = "Hướng vào cửa nhà rồi bấm E để ngủ đến 06:00."

// Nearby can pick a building even when aiming at an empty cell. Sleeping
// skips time, so require the actual doorway or house footprint instead.
func riverSleepAim(house r.Object, target r.Cell) bool {
	return target.Valid() && (house.Door() == target || house.Covers(target))
}

const riverSleepRetry = "Hướng vào cửa nhà và nhấp Tương tác lại để ngủ."

// Only the mouse HUD press needs this witness. A fresh keyboard/controller
// interaction already identifies the doorway at the moment it is performed.
type riverMouseSleepPress struct {
	source *r.State
	house  r.Cell
	aim    r.Cell
}

func (g *riverGame) riverMouseSleepAt(target r.Cell) riverMouseSleepPress {
	if g.s == nil || g.held != 0 || g.swing != nil || g.moving >= 0 || g.build || g.help ||
		g.mapOpen || g.inv.open || g.cropPicker || g.farmPanel.open || g.saveExit.open {
		return riverMouseSleepPress{}
	}
	i := g.s.Nearby(target)
	if i < 0 {
		return riverMouseSleepPress{}
	}
	house := g.s.Objects[i]
	if house.Kind != r.House || !riverSleepAim(house, target) || g.s.CanRefillAt(target) {
		return riverMouseSleepPress{}
	}
	// The porch bin takes precedence over the House case. At a reachable
	// footprint or doorway, the ordinary visitor resolver gives the house E/X.
	if bin, _ := g.farmBinAt(target); bin >= 0 {
		return riverMouseSleepPress{}
	}
	return riverMouseSleepPress{source: g.s, house: house.Foot, aim: target}
}
