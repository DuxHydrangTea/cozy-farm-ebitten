package river

import (
	"cozyfarm.local/golang/internal/world"
	"encoding/json"
	"math"
	"testing"
)

func TestVisitorAnimationTripsIdleAndMovement(t *testing.T) {
	s := New()
	s.Phase = 0
	s.Remaining = 300
	route := s.VisitorRoute()
	if len(route) < 2 {
		t.Fatal("route missing")
	}
	before, _ := json.Marshal(s)
	sample := func(minute float64) VisitorPose {
		// Only change the private test clock. State is not advanced by drawing.
		s.Minutes = int(minute)
		return s.VisitorAnimation(route, minute-float64(s.Minutes))
	}
	home, well := s.doorApproach(route[0]), s.doorApproach(route[len(route)-1])
	if p := sample(572); p.Position != home || p.Walking {
		t.Fatal("9:32 must be idle at home", p)
	}
	for _, trip := range []float64{420, 660, 900} {
		a, b, c, d := sample(trip-55), sample(trip), sample(trip+60), sample(trip+120)
		if a.Position != home || a.Walking || !b.Walking || c.Position != well || c.Walking || !d.Walking {
			t.Fatal("bad trip", trip, a, b, c, d)
		}
		prev := sample(trip - 5)
		walked, columns := 0, map[int]bool{}
		for frame := 1; frame <= 1200; frame++ {
			p := sample(trip - 5 + float64(frame)/120)
			displacement := math.Sqrt(world.Dist2(prev.Position, p.Position))
			if displacement > 1.5 {
				t.Fatalf("teleport %.3f at %v", displacement, p)
			}
			if !s.Fits(p.Position) {
				t.Fatal("outside routed lane", p)
			}
			if p.Walking {
				walked++
				columns[p.Column] = true
			}
			if !p.Walking && displacement > .75 {
				t.Fatal("idle while visibly moving", p)
			}
			prev = p
		}
		if walked < 6 || len(columns) < 3 {
			t.Fatal("no real stride", walked, columns)
		}
	}
	for _, minute := range []float64{0, 360, 1080, 1439.9} {
		p := sample(minute)
		if p.Position != home || p.Walking {
			t.Fatal("night/home", minute, p)
		}
	}
	// Same position but frame may differ between idle breaths; repeated
	// rendering at the exact same time cannot advance either clock or state.
	s.Minutes = 360
	for i := 0; i < 100; i++ {
		_ = s.VisitorAnimation(route, 0)
	}
	after, _ := json.Marshal(s)
	if string(after) != string(before) {
		t.Fatal("pose mutated state")
	}
}
func TestVisitorAnimationWeatherAndSingleRoute(t *testing.T) {
	s := New()
	route := s.VisitorRoute()
	home := s.doorApproach(route[0])
	s.Minutes = 420
	s.Phase = 3
	s.Remaining = 240
	p := s.VisitorAnimation(route, .5)
	if p.Walking || p.Position != home {
		t.Fatal("rain", p)
	}
	s.Phase = 1
	s.Remaining = 240
	p = s.VisitorAnimation(route, .5)
	if world.Dist2(p.Position, home) >= world.Dist2(s.doorApproach(route[len(route)-1]), home) {
		t.Fatal("clouds don't limit excursion")
	}
	p = s.VisitorAnimation(route[:1], .5)
	if p.Walking || p.Position != home {
		t.Fatal("single route", p)
	}
	if p = s.VisitorAnimation(nil, 0); p.Walking {
		t.Fatal("empty route", p)
	}
}

func TestVisitorAnimationWeatherMinuteSeam(t *testing.T) {
	s := New()
	route := s.VisitorRoute()
	for _, minute := range []int{419, 420, 480, 539, 540} {
		for _, phase := range []int{0, 1, 2, 3, 4, 5} {
			for _, remaining := range []int{1, 10, 30, 45, 100} {
				s.Minutes, s.Phase, s.Remaining = minute, phase, remaining
				left := s.VisitorAnimation(route, 1)
				w := s.weather()
				w.advance()
				s.Minutes++
				s.Phase, s.Remaining, s.Seed = w.phase, w.remaining, w.seed
				right := s.VisitorAnimation(route, 0)
				if world.Dist2(left.Position, right.Position) > 1e-8 {
					t.Fatal("weather/clock seam teleports actor", minute, phase, remaining, left, right)
				}
			}
		}
	}
}

func TestVisitorForecastDwellDoesNotSlide(t *testing.T) {
	// Independent minute-by-minute weather cursor is the oracle. Every trip
	// must select the identical destination through phase/ramp changes, even
	// when its weather changes at a save/load or at the start of return.
	for _, phase := range []int{0, 1, 2, 3, 4, 5} {
		for _, remaining := range []int{1, 10, 30, 45, 100} {
			for _, seed := range []uint32{1, 42, 83, 12345678} {
				s := New()
				s.Phase, s.Remaining, s.Seed = phase, remaining, seed
				route := s.VisitorRoute()
				s.Minutes = 360
				for trip := 0; trip < 3; trip++ {
					end := s.Minutes + 240
					w := s.weather()
					for i := 0; i < 240; i++ {
						w.advance()
					}
					w.remaining = max(45, w.remaining)
					want := w.clouds()
					var dwell VisitorPose
					for s.Minutes < end {
						if got := s.visitorForecastClouds(end - s.Minutes); got != want {
							t.Fatalf("forecast target drift at minute %d: %v != %v", s.Minutes, got, want)
						}
						away := s.Minutes - (end - 240)
						if away >= 111 && away <= 129 {
							p := s.VisitorAnimation(route, .25)
							if p.Walking {
								t.Fatal("dwell walks", p)
							}
							if away == 111 {
								dwell = p
							} else if p.Position != dwell.Position {
								t.Fatal("dwell slides", phase, remaining, seed, s.Minutes, p, dwell)
							}
							// Read-only save reconstruction of same clock/weather/route.
							if away == 120 {
								// Visitor inputs are the saved clock, weather cursor and route.
								restored := *s
								if q := restored.VisitorAnimation(route, .25); q != p {
									t.Fatal("reload drift", p, q)
								}
							}
						}
						// Compare minute boundary including phase transitions. Exact
						// fractional pose 1 equals next minute 0 under same forecast.
						old := s.VisitorAnimation(route, 1)
						u := s.weather()
						u.advance()
						s.Minutes++
						s.Phase, s.Remaining, s.Seed = u.phase, u.remaining, u.seed
						now := s.VisitorAnimation(route, 0)
						if world.Dist2(old.Position, now.Position) > 1e-8 {
							t.Fatal("phase boundary jumps", old, now)
						}
					}
				}
			}
		}
	}
}
