package river

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"

	"cozyfarm.local/golang/internal/world"
)

func TestRealtimeLivestockRealSecondsAndSafeGeometry(t *testing.T) {
	s, custom, _ := customPastureFixture(t)
	pens := []int{s.Index(At(65, 80)), s.Index(At(65, 105)), custom}
	for j, i := range pens {
		n := 4
		if j == 2 {
			n = 12
		}
		fillLivestock(s, i, n)
	}
	s.Minutes, s.Phase, s.Remaining = 720, 0, 300
	s.PreparePenLayouts()
	before, _ := json.Marshal(s)
	for _, i := range pens {
		n := len(s.Objects[i].Herd)
		var prev [12]LivestockPose
		moved, forage, idle := 0, 0, 0
		// Within a single unchanged calendar minute, many real-time walking
		// episodes must complete. Legacy 2s/min projection would freeze here.
		for sample := 0; sample < 3600; sample++ {
			sec := float64(sample) / 60
			var points [12]world.Vec
			for j := range n {
				p, ok := s.LivestockPoseAtRealtime(i, j, sec)
				if !ok || !s.livestockSweep(s.Objects[i].Kind, p.Position, p.Position) {
					t.Fatal("unsafe realtime pose", i, j, sec, p)
				}
				for _, q := range points[:j] {
					if world.Dist2(q, p.Position) < 32*32-1e-6 {
						t.Fatal("overlap", i, j, sec, p)
					}
				}
				points[j] = p.Position
				if p.Action == LivestockWalk {
					moved++
				}
				if p.Action == LivestockForage {
					forage++
				}
				if p.Action == LivestockIdle {
					idle++
				}
				if sample > 0 {
					d := math.Sqrt(world.Dist2(prev[j].Position, p.Position))
					if d > 22.8/60+1e-6 {
						t.Fatal("walk too fast or teleport", i, j, sec, d, prev[j], p)
					}
					if p.Action == LivestockWalk && prev[j].Action == LivestockWalk && p.Facing == prev[j].Facing && d > .01 && math.Abs(d-(p.Distance-prev[j].Distance)) > 1e-6 {
						t.Fatal("distance not actual step", p, prev[j])
					}
				}
				prev[j] = p
			}
		}
		if moved < n*30 || forage == 0 || idle == 0 {
			t.Fatal("missing real-time cycle", i, n, moved, forage, idle)
		}
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("visual projection mutated calendar/save")
	}
}

func TestRealtimeLivestockWeatherNightAndMinuteSeam(t *testing.T) {
	s := New()
	i := s.Index(At(65, 105))
	fillLivestock(s, i, 4)
	s.PreparePenLayouts()
	for _, mode := range []struct{ minute, phase, remaining int }{{720, 0, 300}, {359, 0, 300}, {1139, 0, 300}, {720, 3, 300}, {720, 3, 1}, {1250, 0, 300}} {
		s.Minutes, s.Phase, s.Remaining = mode.minute, mode.phase, mode.remaining
		var a [4]LivestockPose
		for j := range 4 {
			a[j], _ = s.LivestockPoseAtRealtime(i, j, 60)
			if (mode.phase == 3 && mode.remaining > 2) || mode.minute >= 1250 {
				first, ok := s.LivestockPoseAtRealtime(i, j, 0)
				if !ok || first.Action != LivestockIdle || a[j].Action != LivestockIdle || first.Position != a[j].Position {
					t.Fatal("rain/night must rest at stable home", mode, j, first, a[j])
				}
			}
		}
		w := s.weather()
		w.advance()
		s.Minutes++
		s.Phase, s.Remaining, s.Seed = w.phase, w.remaining, w.seed
		for j := range 4 {
			b, ok := s.LivestockPoseAtRealtime(i, j, 0)
			if !ok || world.Dist2(a[j].Position, b.Position) > 1e-8 {
				t.Fatal("realtime seam jump", mode, j, a[j], b)
			}
			if restored := *s; true {
				q, ok2 := restored.LivestockPoseAtRealtime(i, j, 0)
				if !ok2 || q != b {
					t.Fatal("reload projection changed", q, b)
				}
			}
		}
	}
}
func TestRealtimeMiraTripCadenceAndCalendar(t *testing.T) {
	s := New()
	s.Phase, s.Remaining = 0, 300
	route := s.VisitorRoute()
	if len(route) < 2 {
		t.Fatal("route")
	}
	home, well := s.doorApproach(route[0]), s.doorApproach(route[len(route)-1])
	for _, trip := range []int{420, 660, 900} {
		sample := func(sec float64) VisitorPose {
			s.Minutes = int(sec / 60)
			return s.VisitorAnimationRealtime(route, sec-float64(s.Minutes)*60)
		}
		if p := sample(float64(trip*60) - 60); p.Position != home || p.Walking {
			t.Fatal("before trip", p)
		}
		walking := 0
		columns := map[int]bool{}
		prev := sample(float64(trip*60) - 20)
		for k := 1; k <= 2400; k++ {
			p := sample(float64(trip*60) - 20 + float64(k)/60)
			dist := math.Sqrt(world.Dist2(prev.Position, p.Position))
			if dist > 40./60+1e-6 || !s.Fits(p.Position) {
				t.Fatal("visitor path/speed", trip, k, p, dist)
			}
			if p.Walking {
				walking++
				columns[p.Column] = true
			}
			prev = p
		}
		if prev.Position != well || prev.Walking || walking < 6 || len(columns) < 3 {
			t.Fatal("realtime trip is missing or stretched", trip, walking, columns, prev)
		}
		if p := sample(float64((trip+120)*60) + 30); p.Position != home || p.Walking {
			t.Fatal("return trip not home", p)
		}
	}
	s.Minutes, s.Phase, s.Remaining = 420, 3, 300
	if p := s.VisitorAnimationRealtime(route, 0); p.Walking || p.Position != home {
		t.Fatal("rain must shorten excursion", p)
	}
	s.Minutes, s.Phase, s.Remaining = 1320, 0, 300
	if p := s.VisitorAnimationRealtime(route, 40); p.Walking || p.Position != home {
		t.Fatal("night visitor wandered", p)
	}
	b, _ := json.Marshal(s)
	_ = s.VisitorAnimationRealtime(route, .2)
	a, _ := json.Marshal(s)
	if !bytes.Equal(a, b) {
		t.Fatal("realtime visitor mutated save")
	}
}
