package desktop

import (
	"bytes"
	"math"
	"slices"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"
)

func TestRiverFishingVisualQAActualAges(t *testing.T) {
	for _, tc := range []struct {
		scene         string
		phase         r.FishingPhase
		age           int64
		frame         int
		town, reduced bool
	}{
		{"fishing-town-cast-early", r.FishingWaiting, 0, 0, true, false},
		{"fishing-town-cast-mid", r.FishingWaiting, 24, 4, true, false},
		{"fishing-town-cast-late", r.FishingWaiting, 48, 8, true, false},
		{"fishing-town-reel-mid", r.FishingReeling, 36, 4, true, false},
		{"fishing-farm-cast-early", r.FishingWaiting, 0, 0, false, false},
		{"fishing-farm-cast-mid", r.FishingWaiting, 24, 4, false, false},
		{"fishing-farm-cast-late", r.FishingWaiting, 48, 8, false, false},
		{"fishing-farm-reel-mid", r.FishingReeling, 36, 4, false, false},
		{"fishing-town-cast-reduced", r.FishingWaiting, 0, 8, true, true},
		{"fishing-farm-reel-reduced", r.FishingReeling, 36, 7, false, true},
		{"fishing-farm-layout-f8", r.FishingReeling, 36, 4, false, false},
		{"fishing-town-bite-reduced", r.FishingBite, 0, 7, true, true},
		{"fishing-farm-bite-reduced", r.FishingBite, 0, 7, false, true},
		{"fishing-wait", r.FishingWaiting, 48, 8, true, false},
		{"fishing-assist", r.FishingWaiting, 48, 8, true, false},
		{"fishing-reel", r.FishingReeling, 36, 4, true, false},
	} {
		t.Run(tc.scene, func(t *testing.T) {
			g := farmCheckGame()
			if err := g.prepareRiverFarmQAScene(tc.scene); err != nil {
				t.Fatal(err)
			}
			v := g.fishQAView()
			age := v.Tick - g.fishing.phaseTick
			if tc.phase == r.FishingWaiting {
				age = v.Tick - g.fishing.castTick
			}
			reduced := g.ui != nil && g.ui.reduced
			reel, frame, ok := fishingPoseFrame(v, g.fishing.castTick, g.fishing.phaseTick, reduced)
			if v.Phase != tc.phase || age != tc.age || !ok || frame != tc.frame || reel != (tc.phase != r.FishingWaiting) || reduced != tc.reduced || g.s.InTown() != tc.town || !g.fishing.selected {
				t.Fatalf("capture phase=%v age=%d reel=%v frame=%d reduced=%v town=%v", v.Phase, age, reel, frame, reduced, g.s.InTown())
			}
			if v.Tick != int64(g.frame) || v.Pending != nil || g.path != "" || g.s.Economy.TransactionSeq != 0 {
				t.Fatal("capture fabricated age, reward or save")
			}
			before := fishingStateBytes(t, g.s)
			b, ok := g.fishingVisualBounds(g.cameraPixels())
			if !ok || b.w < 128 || b.h < 128 {
				t.Fatal("physical actor/rod bounds missing", b)
			}
			if after := fishingStateBytes(t, g.s); !bytes.Equal(before, after) || g.fishQAView().Tick != v.Tick {
				t.Fatal("render projection advanced or changed state")
			}
			if tc.phase == r.FishingBite && fishingBiteRadius(v.Tick, g.fishing.phaseTick, reduced) != 8 {
				t.Fatal("reduced bite cue not static")
			}
		})
	}
	if fishingBiteRadius(0, 0, false) == fishingBiteRadius(10, 0, false) || fishingBiteRadius(0, 0, true) != fishingBiteRadius(10, 0, true) {
		t.Fatal("normal and reduced bite cue motion not differentiated")
	}
}

func TestRiverFishingVisualChatterAvoidsActualPond(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("fishing-town-cast-early"); err != nil {
		t.Fatal(err)
	}
	cam := g.cameraPixels()
	life := g.s.TownLife(g.frame%r.TownLifeTicksPerMinute, true)
	avoid, active := g.fishingVisualBounds(cam)
	if !active {
		t.Fatal("pond protection absent")
	}
	for _, actor := range life.Actors[:life.Count] {
		if actor.ID != "duc" || actor.Line == "" {
			continue
		}
		px, py := 2*math.Round(actor.Pos.X)-float64(cam.x), 2*math.Round(actor.Pos.Y)-float64(cam.y)
		// This is a conservative 209px bubble from the observed native
		// capture. Also check shorter speech and the 320px cap.
		for _, tw := range []float64{183, 84, 400} {
			ox, oy, ow, oldOK := townBubbleBox(px, py, tw)
			if !oldOK || tw == 183 && !townBubbleOverlaps(ox, oy, ow, avoid) {
				t.Fatal("original reported overlap not reproduced", ox, oy, ow, avoid)
			}
			x, y, w, ok := townFishingBubbleBox(px, py, tw, avoid, active)
			if !ok || w != ow || townBubbleOverlaps(x, y, w, avoid) || x < 10 || x+w+2 > 1270 || y < 90 || y+40 > 620 {
				t.Fatalf("speech clipped, dropped or overlaps rod: old=(%v,%v,%v) new=(%v,%v,%v) avoid=%+v", ox, oy, ow, x, y, w, avoid)
			}
			if townBubbleOverlaps(ox, oy, ow, avoid) && (x < 300 || x+w+2 > 970 || y+40 > float64(fishReelHUD.y)) {
				t.Fatal("relocated speech crossed side controls or reel timing area")
			}
			nx, ny, nw, nok := townFishingBubbleBox(px, py, tw, avoid, false)
			if !nok || nx != ox || ny != oy || nw != ow {
				t.Fatal("nonfishing speech placement changed")
			}
			// Both real viewports letterbox the same logical 1280×720 frame.
			// Transform and assert the complete bubble/target stay disjoint.
			for _, size := range [][2]float64{{1280, 720}, {960, 600}} {
				scale := min(size[0]/1280, size[1]/720)
				dx, dy := (size[0]-1280*scale)/2, (size[1]-720*scale)/2
				if x*scale+dx < 0 || (x+w+2)*scale+dx > size[0] || y*scale+dy < 0 || (y+40)*scale+dy > size[1] {
					t.Fatal("viewport speech outside window", size)
				}
				if x*scale+dx < float64(avoid.x+avoid.w)*scale+dx && (x+w+2)*scale+dx > float64(avoid.x)*scale+dx && y*scale+dy < float64(avoid.y+avoid.h)*scale+dy && (y+40)*scale+dy > float64(avoid.y)*scale+dy {
					t.Fatal("viewport speech covers rod", size)
				}
			}
		}
		caption := g.townActionCaption()
		g.fishingToggle() // existing stow: no new chatter state
		if _, active := g.fishingVisualBounds(cam); active || g.townActionCaption() != caption {
			t.Fatal("stow preserved protection or changed NPC interaction caption")
		}
		return
	}
	t.Fatal("authored pond NPC speech not present in actual early cast")
}

func TestRiverFishingVisualReticlesPreserveContext(t *testing.T) {
	for _, scene := range []string{"fishing-lake-pier", "fishing-river-bridge"} {
		t.Run(scene, func(t *testing.T) {
			g := farmCheckGame()
			if err := g.prepareRiverFarmQAScene(scene); err != nil {
				t.Fatal(err)
			}
			g.notice = 0
			legacy := g.s.Targets(g.tool, g.aim, g.dir, g.charge())
			if len(legacy) == 0 || len(g.riverToolReticleTargets()) != 0 {
				t.Fatal("equipped rod exposes old target")
			}
			if text := g.riverHUDText(false); !strings.Contains(text, "E") || !strings.Contains(text, "Châm nước") {
				t.Fatal("lost E contextual hint", text)
			}
			g.inputHints.pad = true
			if text := g.riverHUDText(false); !strings.Contains(text, "X") || !strings.Contains(text, "Châm nước") {
				t.Fatal("lost X contextual hint", text)
			}
			g.fishingDisarm(true) // cancel cast, still equipped
			if !g.fishing.selected || g.fishQAView().Phase != r.FishingIdle || len(g.riverToolReticleTargets()) != 0 {
				t.Fatal("selected idle rod displays legacy marks")
			}
			g.fishingToggle() // stow
			if g.fishing.selected || !slices.Equal(legacy, g.riverToolReticleTargets()) {
				t.Fatal("legacy reticle did not return exactly")
			}
		})
	}
}

// These are the actual known reservations from #11's reviewed receipt; the
// frozen #13 base does not include #11 and this test does not fabricate a
// mining transaction. F8 and waypoint are the actual existing draw regions.
func TestRiverFishingVisualFarmRailAndReadableReel(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("fishing-farm-layout-f8"); err != nil {
		t.Fatal(err)
	}
	if !g.riverCollisionVisible() || g.riverMapPinBearing() == "" {
		t.Fatal("layout witness must exercise real F8 and waypoint together")
	}
	reserved := []box{
		{1050, 252, 155, 32}, {1050, 290, 155, 32}, // future mineral receipts
		{1050, 250, 155, 48}, {1019, 312, 238, 103}, // waypoint & F8 panel
		riverGuideBox, {22, 100, 260, 38}, {22, 20, 306, 70}, {1050, 110, 155, 134}, riverTray,
	}
	rodInk, modeInk := fishControlInkBounds(fishFarmRodHUD), fishControlInkBounds(fishFarmModeHUD)
	if cropOverlap(rodInk, modeInk) != 0 {
		t.Fatal("farm rod glow overlaps mode")
	}
	for _, c := range []box{rodInk, modeInk, fishReelHUD, fishStatusHUD} {
		for _, b := range reserved {
			if cropOverlap(c, b) != 0 {
				t.Fatalf("fishing control/HUD overlaps reserved region: %+v %+v", c, b)
			}
		}
	}
	for _, b := range []box{fishFarmRodHUD, fishFarmModeHUD} {
		x, y := b.x+b.w/2, b.y+b.h/2
		want := rhRod
		if b == fishFarmModeHUD {
			want = rhFishMode
		}
		if g.hitHUD(x, y) != want {
			t.Fatal("relocated draw/button hitbox disagree", b)
		}
		var in riverInput
		g.routeMouse(&in, x, y, true, true, false)
		_, cmd := g.routeMouse(&in, x, y, false, false, true)
		if cmd != want || in.use || in.down || in.number != 0 {
			t.Fatal("relocated command leaked into world", cmd, in)
		}
	}
	for _, b := range []box{fishReelHUD, fishStatusHUD} {
		for _, scene := range []string{"farm", "town"} {
			for _, size := range [][2]float64{{1280, 720}, {960, 600}} {
				scale := min(size[0]/1280, size[1]/720)
				dx, dy := (size[0]-1280*scale)/2, (size[1]-720*scale)/2
				if float64(b.x)*scale+dx < 0 || float64(b.x+b.w)*scale+dx > size[0] || float64(b.y)*scale+dy < 0 || float64(b.y+b.h)*scale+dy > size[1] {
					t.Fatal("HUD clipped", scene, size, b)
				}
				if scene == "town" {
					for _, btn := range townWorldButtons() {
						if cropOverlap(b, btn) != 0 {
							t.Fatal("timing strip overlays town action", b, btn)
						}
					}
				}
			}
		}
	}
	if b, visible := g.fishingHUDBounds(); !visible || b != fishReelHUD {
		t.Fatal("real reel not using expanded bounds")
	}
	// Entire new strip, including newly expanded margins, owns mouse input.
	for _, pt := range [][2]int{{fishReelHUD.x + 1, fishReelHUD.y + 1}, {fishReelHUD.x + fishReelHUD.w - 1, fishReelHUD.y + fishReelHUD.h - 1}} {
		var in riverInput
		over, cmd := g.routeMouse(&in, pt[0], pt[1], true, true, false)
		if !over || cmd != 0 || in.use || in.down {
			t.Fatal("expanded reel border clicked through to world", pt)
		}
		g.routeMouse(&in, pt[0], pt[1], false, false, true)
	}
	// Reserve the exact same padded button/timing regions in crop placement.
	q := r.At(59, 94)
	f := r.Plot{Planted: true, Growth: 1}
	for _, xy := range [][2]int{{250, 320}, {250, 370}, {650, 495}} {
		card := g.placeCropHover(q, f, 78, q.Col*32-xy[0], q.Row*32-xy[1], box{})
		if card.w > 0 && (cropOverlap(card, rodInk) != 0 || cropOverlap(card, modeInk) != 0 || cropOverlap(card, fishReelHUD) != 0) {
			t.Fatal("crop card covered by fishing UI", card)
		}
	}
	font, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		t.Fatal(err)
	}
	g.ui = &Game{font: font}
	caption := fishingReelCaption(g.fishQAView())
	w := g.ui.measure(caption, fishReelTextSize)
	actual := fishReelTextSize * min(1., float64(fishReelHUD.w-32)/w)
	if actual*.75 < 17 || float64(fishReelBar.h)*.75 < 20 || fishReelBar.y+fishReelBar.h+4 >= fishReelHUD.y+fishReelHUD.h {
		t.Fatalf("960px reel cue too small or cursor clipped: font %.1f physical, bar %.1f physical", actual*.75, float64(fishReelBar.h)*.75)
	}
	// Town uses the unchanged right-hand buttons and identical expanded
	// timing strip ownership. Farm relocation never changes their hit area.
	town := farmCheckGame()
	if err := town.prepareRiverFarmQAScene("fishing-town-reel-mid"); err != nil {
		t.Fatal(err)
	}
	for _, b := range []box{fishTownRodHUD, fishTownModeHUD, fishReelHUD} {
		if !town.townFishingHUDHit(b.x+1, b.y+1) || !town.townFishingHUDHit(b.x+b.w-1, b.y+b.h-1) {
			t.Fatal("town fishing UI edges route to world", b)
		}
	}
}
