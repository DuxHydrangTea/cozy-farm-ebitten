package desktop

import "testing"

func TestRiverPlayerNightTintOnlyLiftsNightActor(t *testing.T) {
	if got := riverPlayerDarkness(0); got != 0 {
		t.Fatalf("daylight should be unchanged: %v", got)
	}
	lastDark := float32(0)
	for step := 1; step <= 16; step++ {
		night := float32(step) / 16
		playerDark := riverPlayerDarkness(night)
		if playerDark <= lastDark || playerDark >= night {
			t.Fatalf("actor tint should gradually darken but remain lighter than scene: %v vs %v", playerDark, night)
		}
		lastDark = playerDark
		for _, dim := range []float32{0, .08, .18} {
			sr, sg, sb := riverSceneTint(night, dim)
			pr, pg, pb := riverSceneTint(playerDark, dim)
			if !(pr > sr && pg > sg && pb > sb && pr < pg && pg < pb && pb <= 1) {
				t.Fatalf("lost strong source colors or consistent cool night tone: scene %v/%v/%v actor %v/%v/%v", sr, sg, sb, pr, pg, pb)
			}
		}
	}
}
