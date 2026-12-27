package save

import (
	"path/filepath"
	"testing"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverAutoDetourSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Stock[r.Fence]++
	if why := s.Place(r.Object{Kind: r.Fence, Foot: r.At(72, 100)}, -1, true); why != "" {
		t.Fatal(why)
	}
	s.Player = world.Vec{X: 1615.75, Y: 1157.75}
	coins, objects, version := s.Coins, len(s.Objects), s.Version
	var a r.DetourAssist
	var v world.Vec
	n := 0
	for range 20 {
		var helped bool
		v, helped = s.MoveWithDetour(v, world.Vec{Y: 1}, false, false, true, &a)
		if helped {
			n++
		}
	}
	if n == 0 || !s.Fits(s.Player) {
		t.Fatal("no safe detour")
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := OpenRiverObserved(path)
	if err != nil || loaded.Player != s.Player || loaded.Version != version || loaded.Coins != coins || len(loaded.Objects) != objects {
		t.Fatal("save round trip altered detour or persistent state", err)
	}
	// New controller is zero; a reloaded save never resumes a sidestep.
	var fresh r.DetourAssist
	before := loaded.Player
	loaded.MoveWithDetour(world.Vec{}, world.Vec{}, false, false, true, &fresh)
	if fresh.Active() || loaded.Player != before {
		t.Fatal("load resumed automatic motion")
	}
}
