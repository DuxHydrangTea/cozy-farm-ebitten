package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

func riverHUDWeather(s *r.State) string {
	// Rain begins ramping while the calendar still names a dry phase.
	// Match the real rain and F4's present-state threshold without making
	// a claim about intensity, crop moisture, or when the shower will end.
	if s.Phase < 2 && s.Rain() > 0 {
		return "Có mưa"
	}
	return r.Weather[s.Phase]
}

func (g *riverGame) prepareRiverWeatherHUD(wet bool) error {
	s := g.s
	for elapsed := 0; elapsed < 3*r.Day; elapsed++ {
		if s.Phase < 2 && s.Remaining == 30 && s.Rain() == 0 && s.ForecastRain().ChangeIn == 1 {
			phase := s.Phase
			if wet {
				s.Advance(1)
			}
			if s.Phase != phase || (s.Rain() > 0) != wet ||
				(s.ForecastRain().Raining != wet) || (riverHUDWeather(s) == "Có mưa") != wet {
				return fmt.Errorf("river-debug: ordinary HUD disagrees with real weather onset")
			}
			fmt.Printf("River weather HUD: minute %d, old %s, rain %.4f, label %s\n", s.Minutes, r.Weather[s.Phase], s.Rain(), riverHUDWeather(s))
			return nil
		}
		s.Advance(1)
	}
	return fmt.Errorf("river-debug: no natural rain onset during fixture")
}
