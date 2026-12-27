package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

const riverSleepHint = "Hướng vào cửa nhà rồi bấm E để ngủ đến 06:00."

// Nearby can pick a building even when aiming at an empty cell. Sleeping
// skips time, so require the actual doorway or house footprint instead.
func riverSleepAim(house r.Object, target r.Cell) bool {
	return target.Valid() && (house.Door() == target || house.Covers(target))
}

const riverSleepRetry = "Hướng vào cửa nhà và nhấp Tương tác lại để ngủ."

// A calendar day can be zero (the first morning of a legacy farm), so the
// key/controller wake plan must distinguish a real day zero from no witness.
type riverDawnPlan struct {
	day      int
	observed bool
}

// Mouse sleep promises both the originally aimed doorway and its current
// wake day. Keep those checks separate so a natural dawn can explain why a
// still-valid doorway needs a fresh click.
type riverMouseSleepPress struct {
	source *r.State
	house  r.Cell
	aim    r.Cell
	dawn   int
}

func (p riverMouseSleepPress) sameTarget(q riverMouseSleepPress) bool {
	return p.source != nil && p.source == q.source && p.house == q.house && p.aim == q.aim
}

func (g *riverGame) riverSleepDawnReached(day int) {
	if g.riverRealClockActive() {
		g.say(riverRealtimeSleepNotice)
		return
	}
	if e := g.s.Economy; e.LastPaidDay == day && e.LastPayment > 0 {
		g.say(fmt.Sprintf("06:00 · Đã nhận %d xu. Bấm lại nếu muốn ngủ tới sáng mai.", e.LastPayment))
		return
	}
	g.say("Đã qua mốc 06:00. Bấm lại nếu muốn ngủ tới 06:00 tiếp theo.")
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
	return riverMouseSleepPress{source: g.s, house: house.Foot, aim: target, dawn: g.s.NextDawnDay()}
}
