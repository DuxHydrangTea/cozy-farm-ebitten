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
