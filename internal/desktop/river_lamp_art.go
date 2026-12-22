package desktop

// The existing upright lantern row is 16×48 per frame. Frames 1 and 2
// differ from frame 0 only in the glass (local x=6,7,9,10, y=13..17).
// Using those colors in the normal depth queue preserves silhouettes,
// translucency around the player, weather tint and foreground occlusion.
func riverLampArtKey(night float32) string {
	switch {
	case night >= .67:
		return "lampNight"
	case night >= .18:
		return "lampDusk"
	default:
		return "lamp"
	}
}
