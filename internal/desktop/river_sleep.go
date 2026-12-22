package desktop

import r "cozyfarm.local/golang/internal/world/river"

const riverSleepHint = "Hướng vào cửa nhà rồi bấm E để ngủ đến 06:00."

// Nearby can pick a building even when aiming at an empty cell. Sleeping
// skips time, so require the actual doorway or house footprint instead.
func riverSleepAim(house r.Object, target r.Cell) bool {
	return target.Valid() && (house.Door() == target || house.Covers(target))
}
