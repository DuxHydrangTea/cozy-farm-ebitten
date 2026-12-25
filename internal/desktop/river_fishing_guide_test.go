package desktop

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"
)

func TestRiverFishingGuideFreshFirstCastFromRoad(t *testing.T) {
	for _, confirm := range []struct {
		name string
		raw  riverFishingRawInput
	}{
		{name: "enter"},
		{name: "space", raw: riverFishingRawInput{Keyboard: true}},
		{name: "pad", raw: riverFishingRawInput{Pad: true}},
	} {
		t.Run(confirm.name, func(t *testing.T) {
			g := farmCheckGame()
			if err := g.fishQAPublicPondRoad(); err != nil {
				t.Fatal(err)
			}
			g.fishingSyncOwner()
			g.path = filepath.Join(t.TempDir(), "river.json")
			if err := save.SaveRiver(g.path, g.s); err != nil {
				t.Fatal(err)
			}
			s, rev, err := save.OpenRiverObserved(g.path)
			if err != nil {
				t.Fatal(err)
			}
			g.s, g.saveRevision = s, rev
			g.fishingSyncOwner()

			// The ordinary road gets a guide, not a grant or open intro.
			g.fishingToggle()
			if g.fishingModal() || g.s.Fishing != nil || !strings.Contains(g.msg, "Đến ô viền sáng") {
				t.Fatal("outside the stance", g.msg)
			}
			g.fishQAWalkTown(-1, 24)
			g.fishQAWalkTown(0, 8)
			offCenter := g.s.Player.Y - r.At(32, 119).Center().Y
			if offCenter <= 7 || r.Locate(g.s.Player) != r.At(32, 119) {
				t.Fatal("walking input didn't reproduce the formerly rejected dry offset", g.s.Player)
			}
			g.fishingToggle() // dispatch of one fresh F
			if g.fishing.panel != fishPanelIntro || g.s.Fishing != nil {
				t.Fatal("F didn't open intro or granted prematurely", g.msg)
			}
			g.fishingPanelAccept(fishChoiceClaim, false, confirm.raw)
			if _, rod := g.fishingStatus(); !rod || !g.fishing.selected || g.fishingModal() ||
				!strings.Contains(g.msg, "Đã nhận và trang bị") {
				t.Fatal("confirmed intro did not auto-equip", g.msg)
			}
			disk, err := save.OpenRiver(g.path)
			if err != nil {
				t.Fatal(err)
			}
			if _, rod, err := disk.FishingStatus(); !rod || err != nil || g.s.Fishing.Progress.CastSerial != 0 {
				t.Fatal("intro did not save the rod before a cast", rod, err)
			}
			if confirm.raw.Keyboard || confirm.raw.Pad {
				for range 3 {
					g.advanceRiverFrame()
					g.stepTown(riverInput{fishRaw: confirm.raw}, false)
				}
				if g.fishQAView().Phase != r.FishingIdle || g.s.Fishing.Progress.CastSerial != 0 {
					t.Fatal("held confirmation cast unexpectedly")
				}
				g.fishQAWalkTown(0, 1)
			}
			g.advanceRiverFrame()
			g.stepTown(riverInput{fishRaw: riverFishingRawInput{Keyboard: true}}, false)
			if v := g.fishQAView(); v.Phase != r.FishingWaiting || v.Spot != r.FishingTownPond || g.s.Fishing.Progress.CastSerial != 1 {
				t.Fatal("first fresh Space after receiving failed, or wrong point", v, g.msg)
			}
			g.fishingToggle()
			if g.fishing.selected || g.fishQAView().Phase != r.FishingIdle || !strings.Contains(g.msg, "cất cần") {
				t.Fatal("F did not stow", g.msg)
			}
			g.fishingToggle()
			if !g.fishing.selected || g.s.Fishing.Progress.CastSerial != 1 {
				t.Fatal("F re-equip changed intro or cast progress")
			}
		})
	}
}

func TestRiverFishingGuideOvershootWrongFacingAndCaptions(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverFarmQAScene("fishing-guide-water-edge"); err != nil {
		t.Fatal(err)
	}
	g.fishingToggle()
	if g.fishingModal() || g.s.Fishing != nil || !strings.Contains(g.msg, "Lùi khỏi mép nước") {
		t.Fatal("overshoot must be refused with a local recovery hint", g.msg)
	}
	// Recover via ordinary movement: step south into the marked tile,
	// settle, then tap north without walking all the way to collision.
	g.fishQAWalkTown(1, 8)
	g.fishQAWalkTown(0, 8)
	g.fishingToggle()
	if r.Locate(g.s.Player) != r.At(32, 119) || g.fishingModal() ||
		!strings.Contains(g.msg, "Quay mặt") {
		t.Fatal("wrong facing not distinguished from being outside", g.s.Player, g.msg)
	}
	g.fishQAWalkTown(-1, 1)
	g.fishQAWalkTown(0, 2)
	g.fishingToggle()
	if g.fishing.panel != fishPanelIntro || g.s.Fishing != nil {
		t.Fatal("shallow shoreline recovery did not allow explicit intro", g.s.Player, g.msg)
	}
	failedWrite := false
	// Confirm after changing to a disallowed context; no write/seed path.
	g.dir = r.At(0, 1)
	g.path = filepath.Join(t.TempDir(), "never-written.json")
	g.fishingIntro(func(string, *r.State) error { failedWrite = true; return nil })
	if failedWrite || g.saveNotice.failed || g.s.Fishing != nil || !strings.Contains(g.msg, "Trở lại ô") {
		t.Fatal("wrong position reported as a save error or wrote", g.msg)
	}
}

func TestRiverFishingGuideViewportAndPointerBounds(t *testing.T) {
	font, err := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if err != nil {
		t.Fatal(err)
	}
	for _, reduced := range []bool{false, true} {
		for _, variant := range []string{"approach", "water-edge", "ready", "equipped"} {
			scene := "fishing-guide-" + variant
			if reduced {
				scene += "-reduced"
			}
			t.Run(scene, func(t *testing.T) {
				g := farmCheckGame()
				g.ui = &Game{font: font}
				if err := g.prepareRiverFarmQAScene(scene); err != nil {
					t.Fatal(err)
				}
				if g.ui.reduced != reduced {
					t.Fatal("wrong motion setting")
				}
				spot, nearby := g.fishingGuideSpot(g.fishingStatus())
				_, rod := g.fishingStatus()
				caption, ready := g.fishingGuideCaption(spot, rod)
				if !nearby || ready != (variant == "ready" || variant == "equipped") || caption == "" {
					t.Fatal("wrong cue", caption, ready)
				}
				if b, ok := g.fishingHUDBounds(); !ok || b != fishStatusHUD ||
					!g.townFishingHUDHit(b.x+1, b.y+1) || !g.townFishingHUDHit(b.x+b.w-1, b.y+b.h-1) {
					t.Fatal("guide HUD missing its actual pointer region")
				}
				cam := g.cameraPixels()
				x, y := 2*spot.Stance.Col*r.Tile-cam.x, 2*spot.Stance.Row*r.Tile-cam.y
				stand := box{x, y, 2 * r.Tile, 2 * r.Tile}
				arrow := box{x + 4, y - 18, 24, 19}
				ink := []box{stand, arrow, fishStatusHUD}
				for _, size := range [][2]float64{{1280, 720}, {960, 600}} {
					scale := size[0] / 1280
					dy := (size[1] - 720*scale) / 2
					buttons := townWorldButtons()
					for _, b := range ink {
						if b.x < 0 || float64(b.x+b.w)*scale > size[0] || float64(b.y)*scale+dy < 0 ||
							float64(b.y+b.h)*scale+dy > size[1] {
							t.Fatal("cue clips", size, b)
						}
						for _, action := range append(buttons[:], fishTownRodHUD, fishTownModeHUD) {
							if cropOverlap(b, action) != 0 {
								t.Fatal("guide obscures legacy controls", b, action)
							}
						}
					}
					if actual := 22 * min(1., (float64(fishStatusHUD.w)-32)/g.ui.measure(caption, 22)) * scale; actual < 16 {
						t.Fatal("guide caption too small", size, actual, caption)
					}
				}
				before := fishingStateBytes(t, g.s)
				g.mapOpen = true
				if _, onMap := g.fishingGuideSpot(g.fishingStatus()); onMap {
					t.Fatal("guide leaked into map")
				}
				g.mapOpen = false
				if after := fishingStateBytes(t, g.s); !bytes.Equal(before, after) {
					t.Fatal("guide mutated progress")
				}
			})
		}
	}
}
