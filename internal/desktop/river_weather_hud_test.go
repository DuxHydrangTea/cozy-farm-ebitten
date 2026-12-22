package desktop

import (
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverHUDRecognizesRainBeforeCalendarPhaseChanges(t *testing.T) {
	dry, wet := &riverGame{s: r.New()}, &riverGame{s: r.New()}
	if err := dry.prepareRiverWeatherHUD(false); err != nil {
		t.Fatal(err)
	}
	if err := wet.prepareRiverWeatherHUD(true); err != nil {
		t.Fatal(err)
	}
	a, b := dry.s, wet.s
	if a.Minutes+1 != b.Minutes || a.Phase != 1 || a.Phase != b.Phase || r.Weather[a.Phase] != "Mây" || a.Rain() != 0 || b.Rain() <= 0 {
		t.Fatal("controlled forecast did not reproduce the original dry-name/wet-world discrepancy")
	}
	if riverHUDWeather(a) != "Mây" || riverHUDWeather(b) != "Có mưa" {
		t.Fatal("ordinary weather affordance is not synchronized with real rain")
	}
	for steps := 0; steps < r.Day*2; steps++ {
		p, m := b.Phase, b.Minutes
		raining := b.Rain() > 0
		if got := riverHUDWeather(b); p >= 2 || !raining {
			if got != r.Weather[p] {
				t.Fatalf("unrelated weather phase renamed: %q", got)
			}
		} else if got != "Có mưa" {
			t.Fatal("indicator still claims dry weather during ramp")
		}
		if b.Minutes != m || b.Phase != p {
			t.Fatal("display advanced simulation")
		}
		b.Advance(1)
	}
}
