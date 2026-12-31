//go:build !js

package desktop

import (
	"math"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOTownVisualCameraNeverChangesAuthority(t *testing.T) {
	a, b := visualTownSegment(t)
	now := time.Unix(100, 0)
	f := visualTownFrame(b, 12, 102, now)
	farm := r.New()
	farm.Player = r.FarmTownGate().Center()
	view, ok := mmoTownProjection(farm, f)
	if !ok {
		t.Fatal("valid projection rejected")
	}
	v := nextMMOTownPresentation(mmoTownPresentation{}, visualTownFrame(a, 11, 100, now.Add(-100*time.Millisecond)), f, 0)
	visual, _ := v.sample(f, now.Add(45*time.Millisecond), 10.5)
	if visual == a || visual == b {
		t.Fatal("no visual in-between")
	}
	g := &riverGame{s: view, mmoTown: &riverMMOTown{}}
	g.follow = riverFollow{ready: true, last: b, center: b.Add(world.Vec{X: 200})}
	before := g.townCamera()
	reachBefore := r.TownPortalReach(view.Player)
	// Native MMO Draw sets the override even when idle or debug/fishing
	// suppresses interpolation. It must not reuse stale farm follow.
	g.renderView.townPosition = &view.Player
	cols, rows := r.TownDimensions()
	if cam := g.townCamera(); cam != (riverCamera{townCamAxis(b.X, cols, 1280), townCamAxis(b.Y-42, rows, 720), int(math.Round(2 * b.X)), int(math.Round(2 * b.Y))}) {
		t.Fatal("idle/native override reused stale farm follow")
	}
	g.renderView.townPosition = &visual
	cam := g.townCamera()
	if cam != (riverCamera{townCamAxis(visual.X, cols, 1280), townCamAxis(visual.Y-42, rows, 720), int(math.Round(2 * visual.X)), int(math.Round(2 * visual.Y))}) {
		t.Fatal("visual camera not aligned with sprite")
	}
	if view.Player != b || farm.Player != r.FarmTownGate().Center() || farm.InTown() || r.TownPortalReach(view.Player) != reachBefore {
		t.Fatal("render position changed authoritative state")
	}
	g.renderView.townPosition = nil
	if g.townCamera() != before {
		t.Fatal("temporary render leaked")
	}
	g.mmoTown = nil
	g.renderView.townPosition = &visual
	if g.townCamera() != before {
		t.Fatal("offline fallback consumed online override")
	}
}
