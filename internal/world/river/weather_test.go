package river

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestForecastRainMatchesAdvanceWithoutMutatingFarm(t *testing.T) {
	cases := []struct {
		name              string
		phase, left, at   int
		seed              uint32
		want              RainForecast
		willCrossFarmDawn bool
	}{
		{"onset before named rain crosses midnight", 1, 42, Day - 6, 123456, RainForecast{ChangeIn: 13}, false},
		{"onset before named rain crosses settlement", 1, 42, 2*Day + 355, 123456, RainForecast{ChangeIn: 13}, true},
		{"already raining in clouds ramp", 1, 29, 360, 0, RainForecast{Raining: true, ChangeIn: 276}, false},
		{"drizzle stops at transition", 4, 12, 360, 0, RainForecast{Raining: true, ChangeIn: 12}, false},
		{"skipping heavy rain remains wet", 2, 6, 360, 2, RainForecast{Raining: true, ChangeIn: 118}, false},
		{"onset at inclusive horizon", 1, 749, 360, 0, RainForecast{ChangeIn: RainForecastMinutes}, false},
		{"onset one minute outside horizon", 1, 750, 360, 0, RainForecast{}, false},
		{"wet throughout horizon", 3, 900, 360, 0, RainForecast{Raining: true}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := New()
			s.Phase, s.Remaining, s.Minutes, s.Seed = tc.phase, tc.left, tc.at, tc.seed
			s.Economy.Bag[ProduceItem(CropWheat)] = 1
			if !s.Ship(ProduceItem(CropWheat), 1) {
				t.Fatal("test shipment")
			}
			before, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			got := s.ForecastRain()
			after, err := json.Marshal(s)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("forecast mutated world fields, clock, economy, or objects")
			}
			if got != tc.want {
				t.Fatalf("forecast=%+v, want %+v", got, tc.want)
			}
			probe := New()
			probe.Phase, probe.Remaining, probe.Minutes, probe.Seed = tc.phase, tc.left, tc.at, tc.seed
			probe.Economy.Bag[ProduceItem(CropWheat)] = 1
			if !probe.Ship(ProduceItem(CropWheat), 1) {
				t.Fatal("simulation shipment")
			}
			sim := RainForecast{Raining: probe.Rain() > 0}
			for elapsed := 1; elapsed <= RainForecastMinutes; elapsed++ {
				probe.Advance(1)
				if (probe.Rain() > 0) != sim.Raining {
					sim.ChangeIn = elapsed
					break
				}
			}
			if got != sim {
				t.Fatalf("forecast=%+v, actual clock/rain=%+v", got, sim)
			}
			if tc.willCrossFarmDawn && (probe.Coins != s.Coins+6 || s.ShipmentValue() != 6 || probe.ShipmentValue() != 0) {
				t.Fatal("forecast must not pay the shipment like actual Advance")
			}
		})
	}
}

func TestWeatherCanSkipLightRain(t *testing.T) {
	s := New()
	s.Phase, s.Remaining, s.Seed = 1, 42, 4 // Hash(4) % 3 == 0.
	next := s.ForecastRain()
	if next.Raining || next.ChangeIn != 0 && next.ChangeIn <= 42 {
		t.Fatalf("scheduled cloudy-to-clear skip falsely forecasts rain: %+v", next)
	}
	s.Advance(42)
	if s.Phase != 5 || s.Remaining != 198 || s.Rain() != 0 {
		t.Fatalf("legacy phase skip changed: phase=%d remain=%d rain=%g", s.Phase, s.Remaining, s.Rain())
	}
}
