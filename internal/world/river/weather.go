package river

// RainForecastMinutes is a twelve-game-hour lookahead, including the last minute.
const RainForecastMinutes = 12 * 60

type RainForecast struct {
	Raining bool
	// ChangeIn is the number of game minutes until rain starts (if dry now)
	// or stops (if raining now). Zero means no transition within the horizon.
	ChangeIn int
}

type weatherCursor struct {
	phase, remaining int
	seed             uint32
}

var weatherDuration = [...]int{300, 100, 75, 50, 65, 100}

func (s *State) weather() weatherCursor {
	return weatherCursor{phase: s.Phase, remaining: s.Remaining, seed: s.Seed}
}

func (w weatherCursor) rain() float64 {
	peak := [...]float64{0, 0, .38, 1, .23, 0}
	return peak[w.phase] + (peak[w.nextPhase()]-peak[w.phase])*max(0, 1-float64(w.remaining)/30)
}

func (w weatherCursor) clouds() float64 {
	peak := [...]float64{0, .55, .8, 1, .75, .38}
	return peak[w.phase] + (peak[w.nextPhase()]-peak[w.phase])*max(0, 1-float64(w.remaining)/45)
}

func (w weatherCursor) nextPhase() int {
	next := (w.phase + 1) % len(weatherDuration)
	n := Hash(int(w.seed))
	if next == 2 && n%3 == 0 {
		return 5
	}
	if next == 3 && n%2 == 0 {
		return 4
	}
	return next
}

func (w *weatherCursor) advance() {
	w.remaining--
	if w.remaining == 0 {
		w.phase = w.nextPhase()
		w.seed = Hash(int(w.seed))
		d := weatherDuration[w.phase]
		w.remaining = d + int(w.seed%uint32(d))
	}
}

// ForecastRain copies and advances only the weather clock. A positive rain
// intensity counts as rain, even during a ramp between named phases. It does not
// predict a particular soil moisture: time, clouds, and use of tools also matter.
func (s *State) ForecastRain() RainForecast {
	w := s.weather()
	out := RainForecast{Raining: w.rain() > 0}
	for elapsed := 1; elapsed <= RainForecastMinutes; elapsed++ {
		w.advance()
		if (w.rain() > 0) != out.Raining {
			out.ChangeIn = elapsed
			break
		}
	}
	return out
}
