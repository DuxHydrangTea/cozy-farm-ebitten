package river

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"testing"

	fx "cozyfarm.local/golang/internal/testfixture/interior"
	"cozyfarm.local/golang/internal/world"
)

// The former desktop read paths projected a whole State, changed only Player,
// and asked the ordinary geometry methods. Exercise that exact read pattern
// against explicit feet, including colliders and the wrong persisted pose.
func TestPositionQueriesMatchDetachedState(t *testing.T) {
	fx.Activate(t)
	s := New()
	door := s.Objects[0].Door()
	start := s.Player
	checkDoor := func(p world.Vec, want bool) {
		t.Helper()
		cp := *s
		cp.Player = p
		got := s.NearInteriorEntranceAt(p)
		if legacy := cp.NearInteriorEntrance(); got != legacy || got != want {
			t.Fatalf("entry feet %v got=%v detached=%v want=%v", p, got, legacy, want)
		}
	}
	checkDoor(door.Center(), true)
	checkDoor(door.Add(1, 0).Center(), false)
	checkDoor(start, false)
	checkDoor(world.Vec{X: math.NaN(), Y: door.Center().Y}, false)
	// Same marker, but a real physical lamp in the sole's path.
	i := len(s.Objects)
	s.Objects = append(s.Objects, Object{Kind: Lamp, Foot: door})
	s.mark(i)
	var blocked world.Vec
	for y := 0; y < Tile && blocked == (world.Vec{}); y++ {
		for x := 0; x < Tile; x++ {
			p := world.Vec{X: float64(door.Col*Tile+x) + .5, Y: float64(door.Row*Tile+y) + .5}
			if !s.Fits(p) {
				blocked = p
				break
			}
		}
	}
	if blocked == (world.Vec{}) {
		t.Fatal("no physically blocked doorstep witness")
	}
	checkDoor(blocked, false)
	s.grid[door.ID()] = 0
	s.Objects = s.Objects[:i]

	checkSpots := func(site FishingSite) {
		t.Helper()
		before, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		for _, spot := range FishingSpots() {
			if spot.Site != site {
				continue
			}
			valid, blocked := 0, 0
			for y := -1; y <= Tile; y++ {
				for x := -1; x <= Tile; x++ {
					p := world.Vec{X: float64(spot.Stance.Col*Tile+x) + .5, Y: float64(spot.Stance.Row*Tile+y) + .5}
					cp := *s
					cp.Player = p
					for face := FishNorth; face <= FishWest; face++ {
						got, ok := s.FishingSpotAtPosition(p, face)
						old, oldOK := cp.FishingSpotAt(face)
						if ok != oldOK || !reflect.DeepEqual(got, old) {
							t.Fatalf("spot=%v feet=%v facing=%v got=%v/%v detached=%v/%v", spot.ID, p, face, got, ok, old, oldOK)
						}
						if ok {
							valid++
						} else {
							blocked++
						}
					}
				}
			}
			if valid == 0 || blocked == 0 {
				t.Fatalf("missing valid/blocked witnesses: %s %d/%d", spot.ID, valid, blocked)
			}
		}
		after, err := json.Marshal(s)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("geometry query mutated persisted State", err)
		}
	}
	checkSpots(FishingFarm)
	bridge := fishingReviewedBridge()
	target := bridge.Targets[0]
	at := bridge.Stance.Center()
	// Existing reviewed shifted-lamp witness: dry sole, but blocked ray.
	blocker := Object{Kind: Lamp, Foot: target.Add(0, -1), SubCol: 3}
	if s.Index(blocker.Foot) >= 0 {
		t.Fatal("bridge fixture conflict")
	}
	s.Objects = append(s.Objects, blocker)
	s.mark(len(s.Objects) - 1)
	if !s.Fits(at) {
		t.Fatal("ray blocker incorrectly touches sole")
	}
	cp := *s
	cp.Player = at
	_, got := s.FishingSpotAtPosition(at, bridge.Facing)
	_, old := cp.FishingSpotAt(bridge.Facing)
	if got || old || s.Player != start {
		t.Fatal("blocked ray accepted or persisted feet changed")
	}
	s.grid[blocker.Foot.ID()] = 0
	s.Objects = s.Objects[:len(s.Objects)-1]

	enterVillage(t, s)
	checkDoor(door.Center(), false)
	checkSpots(FishingTown)

	// An interior cannot accept either outdoor interaction even with matching
	// physical coordinates; preserve both entry and fishing scene gates.
	s = enterTestInterior(t)
	checkDoor(door.Center(), false)
	if _, ok := s.FishingSpotAtPosition(at, bridge.Facing); ok {
		t.Fatal("fishing inside")
	}
}

// Keep the baseline detached projection alive exactly as fishingScopeFresh
// returned it; avoid benchmarking a compiler-elided copy.
//
//go:noinline
func baselinePositionProjection(s *State, at world.Vec) *State {
	cp := *s
	cp.Player = at
	return &cp
}

var positionQuerySink bool

func BenchmarkPositionQueries(b *testing.B) {
	fx.Activate(b)
	s := New()
	door := s.Objects[0].Door().Center()
	spot := FishingSpots()[0]
	b.Run("indoor/detached", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			cp := *s
			cp.Player = door
			positionQuerySink = cp.NearInteriorEntrance()
		}
	})
	b.Run("indoor/explicit", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			positionQuerySink = s.NearInteriorEntranceAt(door)
		}
	})
	b.Run("fishing/detached", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, positionQuerySink = baselinePositionProjection(s, spot.Stance.Center()).FishingSpotAt(spot.Facing)
		}
	})
	b.Run("fishing/explicit", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_, positionQuerySink = s.FishingSpotAtPosition(spot.Stance.Center(), spot.Facing)
		}
	})
}
