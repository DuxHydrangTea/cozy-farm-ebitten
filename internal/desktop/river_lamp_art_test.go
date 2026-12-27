package desktop

import "testing"

func TestRiverLampKeepsDayArtAndUsesExistingDuskNightFrames(t *testing.T) {
	for _, tc := range []struct {
		dark float32
		want string
	}{
		{0, "lamp"}, {.17, "lamp"}, {.18, "lampDusk"}, {.66, "lampDusk"},
		{.67, "lampNight"}, {1, "lampNight"},
	} {
		if actual := riverLampArtKey(tc.dark); actual != tc.want {
			t.Errorf("darkness %.2f art = %q, want %q", tc.dark, actual, tc.want)
		}
	}
}

func TestRiverLampIntensityAndHalo(t *testing.T) {
	for _, night := range []float32{0, .17, .18, .4, .67, 1} {
		got := riverLampIntensity(night)
		if night <= .18 && got != 0 || night > .18 && (got <= 0 || got > 1) {
			t.Fatalf("night %v intensity %v", night, got)
		}
		c := riverLampHaloColor(56, got)
		if c.R > c.A || c.G > c.A || c.B > c.A || c.A > 56 {
			t.Fatalf("invalid premultiplied halo: %+v", c)
		}
	}
}
