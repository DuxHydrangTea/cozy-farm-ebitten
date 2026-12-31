//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func presentationFixture() *mmoShell {
	s := r.New()
	pos := s.Player.Add(world.Vec{X: 24.25, Y: -8.5})
	return &mmoShell{
		mmoWorldView: mmoWorldView{preview: &riverGame{s: s}},
		mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{
			enabled: true, hasPose: true, from: pos, to: pos,
			lastVisual: pos.Add(world.Vec{X: -4}), at: time.Now(),
		}},
	}
}

func presentationWorldBytes(t *testing.T, s *r.State) []byte {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func assertReleasedPresentation(t *testing.T, g *mmoShell, original *r.State) {
	t.Helper()
	pres := g.movement.presentation
	if g.preview.s != original || g.preview.renderView != (riverRenderView{}) || pres == nil || pres.busy || !reflect.DeepEqual(pres.state, r.State{}) {
		t.Fatal("presentation did not restore the original pointer and discard borrowed references")
	}
	if g.preview.penPathCache.owner == &pres.state {
		t.Fatal("presentation leaked its identity to the pen cache")
	}
}

func TestMMOFarmPresentationScratchAndNestedCamera(t *testing.T) {
	g := presentationFixture()
	p := g.preview
	original := p.s
	before := presentationWorldBytes(t, original)
	originalCamera := p.cameraPixels()
	g.withFarmPose(func() {
		if p.s != original {
			t.Fatal("visual pose replaced authority")
		}
		outer := p.renderState()
		if outer == original || outer.Player != g.movement.to {
			t.Fatal("draw used incorrect presentation pose")
		}
		if original.Player == outer.Player {
			t.Fatal("canonical player was overwritten")
		}
		// Nested camera should use last rendered feet, then restore the
		// outer borrowed view. Nested scope must not overwrite its State.
		wantState := *original
		wantState.Player = g.movement.lastVisual
		want := (&riverGame{s: &wantState, follow: p.follow}).cameraPixels()
		if got := g.mmoCamera(); got != want || p.renderState() != outer || outer.Player != g.movement.to {
			t.Fatalf("nested camera mismatch: got %+v want %+v", got, want)
		}
		g.withFarmPose(func() {
			if p.renderState() == outer || p.renderState() == original || p.renderState().Player != g.movement.to {
				t.Fatal("nested draw aliased active scratch")
			}
		})
		if p.renderState() != outer || !g.movement.presentation.busy {
			t.Fatal("nested draw released outer borrow")
		}
	})
	assertReleasedPresentation(t, g, original)
	if !bytes.Equal(before, presentationWorldBytes(t, original)) || p.cameraPixels() != originalCamera {
		t.Fatal("presentation changed durable world bytes or canonical camera")
	}

	// A second snapshot with different world contents must reuse memory,
	// not the previous State or pointer-keyed visual cache.
	scratch := g.movement.presentation
	second := r.New()
	second.Coins += 47
	second.Stock[r.Fence] += 9
	second.Fields[r.At(60, 94).ID()] = r.Plot{Moist: 12}
	secondBefore := presentationWorldBytes(t, second)
	p.s = second
	g.withFarmPose(func() {
		if p.renderState() != &scratch.state || p.renderState().Coins != second.Coins || p.renderState().Stock != second.Stock ||
			!reflect.DeepEqual(p.renderState().Fields, second.Fields) {
			t.Fatal("scratch reused stale snapshot contents")
		}
	})
	assertReleasedPresentation(t, g, second)
	if !bytes.Equal(secondBefore, presentationWorldBytes(t, second)) || !bytes.Equal(before, presentationWorldBytes(t, original)) {
		t.Fatal("snapshot switch changed world bytes")
	}
}

// Map identity is the witness for reuse; DeepEqual alone also accepts an
// equivalent newly allocated map.
func penPlansIdentity(plans map[int]penPathPlan) uintptr {
	return uintptr(reflect.ValueOf(plans).UnsafePointer())
}

func TestMMOFarmPresentationPenCacheIdentity(t *testing.T) {
	g := presentationFixture()
	p := g.preview
	first := p.s
	var firstPlans map[int]penPathPlan
	g.withFarmPose(func() {
		firstPlans = p.penPathPlans(p.customPenRenderStatus())
		if p.penPathCache.owner != p.renderState() || len(firstPlans) == 0 {
			t.Fatal("expected real pen cache built on borrowed pointer")
		}
	})
	assertReleasedPresentation(t, g, first)
	if p.penPathCache.owner != first || penPlansIdentity(p.penPathCache.plans) != penPlansIdentity(firstPlans) {
		t.Fatal("cache not restored to canonical owner")
	}
	g.withFarmPose(func() {
		if got := p.penPathPlans(p.customPenRenderStatus()); penPlansIdentity(got) != penPlansIdentity(firstPlans) {
			t.Fatal("unchanged snapshot rebuilt pen plans")
		}
	})
	assertReleasedPresentation(t, g, first)

	second := r.New()
	// Same opaque structure/layout revision; change visible pen ground
	// in a separate synthetic snapshot without bumping that revision.
	var changed bool
	for _, plan := range firstPlans {
		for c := range plan.cells {
			if _, ok := second.Fields[c.ID()]; !ok {
				second.Fields[c.ID()] = r.Plot{Moist: 80}
				changed = true
				break
			}
		}
		if changed {
			break
		}
	}
	if !changed || second.PenVisualRevision() != first.PenVisualRevision() {
		t.Fatal("invalid equal-revision cache witness")
	}
	// Do not warm the live cache with the new owner before the borrow.
	// An independent canonical renderer is the geometry oracle.
	p.s = second
	oracle := &riverGame{s: second}
	expect := oracle.penPathPlans(oracle.customPenRenderStatus())
	if reflect.DeepEqual(expect, firstPlans) {
		t.Fatal("cache witness did not change pen geometry")
	}
	g.withFarmPose(func() {
		if got := p.penPathPlans(p.customPenRenderStatus()); !reflect.DeepEqual(got, expect) || penPlansIdentity(got) == penPlansIdentity(firstPlans) {
			t.Fatal("reused pointer returned previous snapshot's pen geometry")
		}
	})
	assertReleasedPresentation(t, g, second)
}

func TestMMOFarmPresentationPenCacheLayoutNestedPanic(t *testing.T) {
	s, _, gap := customRenderPenFixture(t, r.Barn)
	g := presentationFixture()
	p := g.preview
	p.s = s
	before := presentationWorldBytes(t, s)
	first := p.penPathPlans(p.customPenRenderStatus())
	g.withFarmPose(func() {
		outer := p.renderState()
		g.withFarmPose(func() {
			if got := p.penPathPlans(p.customPenRenderStatus()); penPlansIdentity(got) != penPlansIdentity(first) || p.penPathCache.owner != p.renderState() {
				t.Fatal("nested borrow rebuilt unchanged layout")
			}
		})
		if p.penPathCache.owner != outer || p.renderState() != outer {
			t.Fatal("nested borrow failed to restore owner")
		}
	})
	assertReleasedPresentation(t, g, s)
	if p.penPathCache.owner != s || penPlansIdentity(p.penPathCache.plans) != penPlansIdentity(first) {
		t.Fatal("outer cache not restored")
	}
	func() {
		defer func() {
			if recover() != "pen panic" {
				t.Fatal("unexpected panic")
			}
		}()
		g.withFarmPose(func() {
			g.withFarmPose(func() {
				_ = p.penPathPlans(p.customPenRenderStatus())
				panic("pen panic")
			})
		})
	}()
	assertReleasedPresentation(t, g, s)
	if p.penPathCache.owner != s || penPlansIdentity(p.penPathCache.plans) != penPlansIdentity(first) || !bytes.Equal(before, presentationWorldBytes(t, s)) {
		t.Fatal("panic changed durable world or cache owner")
	}
	// Real removal opens the custom pen and changes its visual path while
	// keeping the same State pointer. Compare to a fresh canonical oracle.
	if !s.Remove(s.Index(gap)) {
		t.Fatal("fixture fence removal")
	}
	s.PreparePenLayouts()
	oracle := &riverGame{s: s}
	expect := oracle.penPathPlans(oracle.customPenRenderStatus())
	if reflect.DeepEqual(expect, first) {
		t.Fatal("fixture layout did not change")
	}
	changedBytes := presentationWorldBytes(t, s)
	g.withFarmPose(func() {
		if got := p.penPathPlans(p.customPenRenderStatus()); penPlansIdentity(got) == penPlansIdentity(first) || !reflect.DeepEqual(got, expect) {
			t.Fatal("layout revision failed to rebuild exact plan")
		}
	})
	assertReleasedPresentation(t, g, s)
	if p.penPathCache.owner != s || p.penPathCache.revision != s.PenVisualRevision() || !bytes.Equal(changedBytes, presentationWorldBytes(t, s)) {
		t.Fatal("layout revision or durable bytes not restored")
	}
	// Explicit reset during a borrow must not resurrect a stale cache.
	g.withFarmPose(func() { p.penPathCache = riverPenPathCache{} })
	if p.penPathCache.owner != nil || p.penPathCache.plans != nil {
		t.Fatal("reset resurrected cache")
	}
}

func TestMMOFarmPresentationPanicAndMovementClose(t *testing.T) {
	g := presentationFixture()
	original := g.preview.s
	before := presentationWorldBytes(t, original)
	func() {
		defer func() {
			if recover() != "draw panic" {
				t.Fatal("draw did not propagate original panic")
			}
		}()
		g.withFarmPose(func() {
			g.withFarmPose(func() { panic("draw panic") })
		})
	}()
	assertReleasedPresentation(t, g, original)
	scratch := g.movement.presentation
	g.withFarmPose(func() {
		g.closeFarmMovement()
		if g.movement.presentation != nil {
			t.Fatal("movement close retained session-owned scratch")
		}
	})
	if g.preview.s != original || scratch.busy || !reflect.DeepEqual(scratch.state, r.State{}) ||
		g.movement.presentation != nil || !bytes.Equal(before, presentationWorldBytes(t, original)) {
		t.Fatal("movement close during draw failed restoration/scrub")
	}
}

func TestMMOFarmPresentationExportAndCameraParity(t *testing.T) {
	g := presentationFixture()
	p := g.preview
	original := p.s
	bytesBefore := presentationWorldBytes(t, original)
	// Edge clamps, fractional 2x pixels, and the exact follow-ready branch
	// should match the legacy detached-state camera.
	for _, pos := range []world.Vec{{X: 12.25, Y: 8.75}, {X: 1234.5, Y: 802.25}, {X: 3199.75, Y: 2047.2}} {
		g.movement.lastVisual = pos
		p.follow.reset(pos)
		p.follow.center = pos.Add(world.Vec{X: 1.25, Y: -2.5})
		if got, want := g.mmoCamera(), legacyMMOPresentationCamera(g); got != want {
			t.Fatalf("camera changed at %+v: got %+v want %+v", pos, got, want)
		}
	}
	// Full map/JPEG remains on its separate exact server-pose adapter.
	pose := client.FarmPose{X: original.Player.X + 1, Y: original.Player.Y + 2, Facing: protocol.DirectionLeft}
	p.mapOpen = true
	frame, follow, cam := p.frame, p.follow, p.cameraPixels()
	g.withMMOMapPose(p, pose, time.Unix(1700000000, 0), func() {
		mapState := p.renderState()
		if p.s != original || mapState == original || mapState == &g.movement.presentation.state ||
			mapState.Player != (world.Vec{X: pose.X, Y: pose.Y}) {
			t.Fatal("export replaced its exact server-pose presentation")
		}
		p.stepRiverMapPin(riverMapPinInput{jpeg: true})
	})
	if p.s != original || p.frame != frame || p.follow != follow || p.cameraPixels() != cam ||
		p.farmJPEG.phase != farmJPEGQueued || !bytes.Equal(bytesBefore, presentationWorldBytes(t, original)) {
		t.Fatal("export queue changed durable world or presentation restoration")
	}
	assertReleasedPresentation(t, g, original)
}

// Exact old allocation route as an A/B oracle, not production code.
func legacyMMOPresentationCamera(g *mmoShell) riverCamera {
	p := g.preview
	original := p.s
	presentation := *original
	presentation.Player = g.movement.lastVisual
	p.s = &presentation
	defer func() { p.s = original }()
	return p.cameraPixels()
}

func legacyMMOPresentationDraw(g *mmoShell, draw func()) {
	p := g.preview
	original := p.s
	presentation := *original
	presentation.Player = g.movement.visualAt(time.Now())
	p.s = &presentation
	defer func() { p.s = original }()
	draw()
}

func TestMMOFarmPresentationWarmAllocations(t *testing.T) {
	g := presentationFixture()
	var camera riverCamera
	draw := func() { camera = g.preview.cameraPixels() }
	newAllocs := testing.AllocsPerRun(100, func() {
		g.withFarmPose(draw)
		camera = g.mmoCamera()
	})
	oldAllocs := testing.AllocsPerRun(100, func() {
		legacyMMOPresentationDraw(g, draw)
		camera = legacyMMOPresentationCamera(g)
	})
	if newAllocs != 0 || oldAllocs < 2 || camera == (riverCamera{}) {
		t.Fatalf("allocation regression: warm scratch=%f legacy=%f camera=%+v", newAllocs, oldAllocs, camera)
	}
}

func BenchmarkMMOFarmPresentationCameraPair(b *testing.B) {
	for _, legacy := range []bool{true, false} {
		name := "scratch"
		if legacy {
			name = "legacy"
		}
		b.Run(name, func(b *testing.B) {
			g := presentationFixture()
			var camera riverCamera
			draw := func() { camera = g.preview.cameraPixels() }
			g.withFarmPose(draw) // warm bounded allocation
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if legacy {
					legacyMMOPresentationDraw(g, draw)
					camera = legacyMMOPresentationCamera(g)
				} else {
					g.withFarmPose(draw)
					camera = g.mmoCamera()
				}
			}
			if camera == (riverCamera{}) {
				b.Fatal("missing camera")
			}
		})
	}
}

func TestMMOWaypointFeetParity(t *testing.T) {
	g := presentationFixture()
	p := g.preview
	p.mapPin.hasPin = true
	p.mapPin.pin = r.Locate(p.s.Player)
	for _, predicted := range []bool{false, true} {
		g.movement.prediction.rendered = predicted
		g.movement.prediction.renderedFrame = g.frame
		g.movement.lastVisual = p.s.Player.Add(world.Vec{X: 90})
		at := time.Unix(700, 0)
		g.clock.visual = func() time.Time { return at }
		feet := g.farmHUDFeet()
		want := g.movement.visualAt(at)
		if predicted {
			want = g.movement.lastVisual
		}
		if feet != want {
			t.Fatalf("feet %v want %v", feet, want)
		}
		got := p.riverMapPinBearingAt(feet)
		g.withFarmProjection(want, func() {
			if p.riverMapPinBearing() != got {
				t.Fatal("pin bearing")
			}
		})
	}
}
func BenchmarkMMOWaypointCamera(b *testing.B) {
	for _, old := range []bool{true, false} {
		name := "feet"
		if old {
			name = "copy"
		}
		b.Run(name, func(b *testing.B) {
			g := presentationFixture()
			g.movement.prediction.rendered = true
			g.movement.prediction.renderedFrame = g.frame
			var pos world.Vec
			var cam riverCamera
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if old {
					g.withFarmPose(func() { pos = g.preview.renderState().Player })
				} else {
					pos = g.farmHUDFeet()
				}
				cam = g.mmoCamera()
			}
			if pos != g.movement.lastVisual || cam == (riverCamera{}) {
				b.Fatal(pos, cam)
			}
		})
	}
}
