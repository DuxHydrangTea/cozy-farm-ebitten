package desktop

import (
	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func yardWriteTestSheet(t *testing.T, dir, asset string, sz [2]int, opaque bool) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(asset))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	im := image.NewNRGBA(image.Rect(0, 0, sz[0], sz[1]))
	if opaque {
		for y := 0; y < sz[1]; y++ {
			for x := 0; x < sz[0]; x++ {
				im.SetNRGBA(x, y, color.NRGBA{R: 90, G: 124, B: 201, A: 255})
			}
		}
	}
	if err = png.Encode(f, im); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTownOptionalYardOldPackAndClipAtlas(t *testing.T) {
	// Uses actual legacy metadata and only synthetic pixels in a disposable root.
	// No owner artwork or player save.
	for _, bad := range []string{"old-pack", "missing", "wrong-size", "transparent", "truncated-override", "valid", "required-missing", "required-truncated"} {
		t.Run(bad, func(t *testing.T) {
			dir := t.TempDir()
			old := c.Active().TownAnimals
			d := &c.TownAnimals{}
			required := map[string]bool{"hen": true, "rooster": true, "duck": true, "goose": true, "ewe": true, "pig": true, "honeybee": true}
			for _, look := range old.Looks {
				if look.Optional {
					continue
				}
				if !required[look.ID] {
					t.Fatal("unexpected legacy look", look.ID)
				}
				delete(required, look.ID)
				d.Looks = append(d.Looks, look)
			}
			if len(d.Looks) != 7 || len(required) != 0 {
				t.Fatal("missing legacy looks", required)
			}
			for _, l := range d.Looks {
				yardWriteTestSheet(t, dir, l.Asset, l.Sheet, true)
			}
			if bad == "required-truncated" {
				if err := os.Truncate(filepath.Join(dir, filepath.FromSlash(d.Looks[0].Asset)), 40); err != nil {
					t.Fatal(err)
				}
			}
			if bad == "required-missing" {
				if err := os.Remove(filepath.Join(dir, filepath.FromSlash(d.Looks[0].Asset))); err != nil {
					t.Fatal(err)
				}
			}
			l := c.YardLook{ID: "qa-water", Optional: true, Asset: "Animals/QA/Idle.png", Sheet: [2]int{64, 32}, Size: 32, Pivot: [2]int{16, 16},
				Clips: map[string]c.YardClip{"idle": {Count: 2, Ticks: 9}, "dive": {Count: 3, Ticks: 9, Asset: "Animals/QA/Dive.png", Sheet: &[2]int{96, 32}}}}
			// Insert optional look before legacy ones to catch shifted indices.
			d.Looks = append([]c.YardLook{l}, d.Looks...)
			if bad != "old-pack" {
				yardWriteTestSheet(t, dir, l.Asset, l.Sheet, true)
			}
			switch bad {
			case "wrong-size":
				yardWriteTestSheet(t, dir, l.Clips["dive"].Asset, [2]int{64, 32}, true)
			case "truncated-override":
				yardWriteTestSheet(t, dir, l.Clips["dive"].Asset, [2]int{96, 32}, true)
				if err := os.Truncate(filepath.Join(dir, filepath.FromSlash(l.Clips["dive"].Asset)), 40); err != nil {
					t.Fatal(err)
				}
			case "transparent":
				yardWriteTestSheet(t, dir, l.Clips["dive"].Asset, [2]int{96, 32}, false)
			case "valid":
				yardWriteTestSheet(t, dir, l.Clips["dive"].Asset, [2]int{96, 32}, true)
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			g := &riverGame{}
			err = g.loadYardAnimals(root, d)
			defer g.loadYardAnimals(root, nil)
			if bad == "required-missing" || bad == "required-truncated" {
				if err == nil || !strings.Contains(err.Error(), d.Looks[1].ID) {
					t.Fatalf("required failure lost: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(g.townYards) != 8 {
				t.Fatal("authored indices lost")
			}
			for i, prior := range d.Looks[1:] {
				for k, clip := range prior.Clips {
					if len(g.townYards[i+1][k]) != clip.Count {
						t.Fatalf("legacy slot %d %s absent", i, k)
					}
				}
			}
			unique := map[string]bool{}
			for _, prior := range d.Looks[1:] {
				unique[prior.Asset] = true
			}
			want := len(unique)
			if bad == "valid" {
				want += 2
			}
			if len(g.townFrames) != want {
				t.Fatalf("duplicate or partial atlas allocation: got %d want %d", len(g.townFrames), want)
			}
			if bad != "valid" {
				if g.townYards[0] != nil {
					t.Fatal("partial optional look must not render")
				}
			} else if len(g.townYards[0]["idle"]) != 2 || len(g.townYards[0]["dive"]) != 3 {
				t.Fatal("multi-atlas crops unavailable")
			}
			if err = g.loadYardAnimals(root, nil); err != nil || len(g.townYards) != 0 || len(g.townFrames) != 0 {
				t.Fatal("optional cache should clear", err)
			}
		})
	}
}

func TestTownAmbientWaterLayerAndQuietPose(t *testing.T) {
	var f r.YardFrame
	f.Count = 3
	f.Poses[0] = r.YardPose{X: 1880, Y: 472, Clip: "dive", Column: 2, WaterStatic: true}
	f.Poses[1] = r.YardPose{Y: 42, Clip: "walk", Column: 3, Flip: true, Moving: true}
	f.Poses[2] = r.YardPose{Y: 45}
	ls := townYardLayers([]townLayer{{y: 42, player: true}}, f)
	if len(ls) != 3 || ls[0].index != 1 || !ls[0].yard || !ls[1].player || ls[2].index != 2 {
		t.Fatal("water duplicated or land y-sort wrong", ls)
	}
	l := c.YardLook{Optional: true, Size: 32, Pivot: [2]int{16, 16}}
	if q := yardVisualPose(f.Poses[0], l, true); q.Clip != "idle" || q.Column != 0 || q.X != 1880 || q.Y != 472 || !q.WaterStatic {
		t.Fatal(q)
	}
	if q := yardVisualPose(f.Poses[0], l, false); q != f.Poses[0] {
		t.Fatal("normal animation changed", q)
	}
	if q := yardVisualPose(f.Poses[1], l, true); q.Column != 0 || q.Clip != "walk" || !q.Flip || !q.Moving || q.Y != 42 {
		t.Fatal("land movement altered", q)
	}
	l.Optional = false
	if q := yardVisualPose(f.Poses[1], l, true); q != f.Poses[1] {
		t.Fatal("legacy animal changed")
	}
	if b := yardDrawBounds(f.Poses[0], l, 1864, 456); b != image.Rect(0, 0, 32, 32) {
		t.Fatal(b)
	}
	l.Pivot = [2]int{5, 16}
	if b := yardDrawBounds(r.YardPose{X: 100, Y: 100, Flip: true}, l, 100, 100); b != image.Rect(-27, -16, 5, 16) {
		t.Fatal("mirrored culling", b)
	}
}

func TestTownAmbientQuietForModalFocusAndReducedMotion(t *testing.T) {
	g := &riverGame{}
	if g.townOptionalAmbientQuietAtFocus(true) {
		t.Fatal("focused town should animate")
	}
	if !g.townOptionalAmbientQuietAtFocus(false) {
		t.Fatal("unfocused should be quiet")
	}
	g.help = true
	if !g.townOptionalAmbientQuietAtFocus(true) {
		t.Fatal("Help should suppress ambient FX")
	}
	g.help = false
	g.mapOpen = true
	if !g.townOptionalAmbientQuietAtFocus(true) {
		t.Fatal("F4 should suppress ambient FX")
	}
	g.mapOpen = false
	g.saveExit.open = true
	if !g.townOptionalAmbientQuietAtFocus(true) {
		t.Fatal("exit should suppress ambient FX")
	}
	g.saveExit.open = false
	g.debugCollision = true
	if !g.townOptionalAmbientQuietAtFocus(true) {
		t.Fatal("collision overlay should be quiet")
	}
	g.debugCollision = false
	g.ui = &Game{reduced: true}
	if !g.townOptionalAmbientQuietAtFocus(true) {
		t.Fatal("Reduced Motion should be quiet")
	}
	g.ui.reduced = false
	if g.townOptionalAmbientQuietAtFocus(true) {
		t.Fatal("quiet mode must settle immediately")
	}
}

// V1 only quiets new optional fauna. Test every existing authored fixture loop
// using its real minute window, offset and index formula (no licensed pixels).
func TestTownLegacyLoopsAndLooksIgnoreNewAmbientQuiet(t *testing.T) {
	g := &riverGame{s: &r.State{}, ui: &Game{}, townLoops: map[string]townAnimatedArt{}}
	for _, art := range c.Active().Town.Art {
		if art.Loop == nil {
			continue
		}
		a := *art.Loop
		loop := townAnimatedArt{spec: a, frames: make([]townNativeFrame, a.Frames)}
		for i := range loop.frames {
			loop.frames[i] = townNativeFrame{img: e.NewImage(1, 1), offset: image.Pt(a.DrawOffset[0], a.DrawOffset[1])}
			defer loop.frames[i].img.Deallocate()
		}
		g.townLoops[art.ID] = loop
	}
	if _, ok := g.townLoops["town.garden-butterfly"]; !ok {
		t.Fatal("journal butterfly missing")
	}
	for _, mode := range []string{"normal", "reduced", "help", "map", "F8"} {
		t.Run(mode, func(t *testing.T) {
			g.ui.reduced = mode == "reduced"
			g.help = mode == "help"
			g.mapOpen = mode == "map"
			g.debugCollision = mode == "F8"
			for id, a := range g.townLoops {
				for _, minute := range []int{0, 419, 420, 720, 1079, 1080, 1439} {
					g.s.Minutes = minute
					for tick := 0; tick < a.spec.Frames*a.spec.HoldTicks*2; tick++ {
						g.frame = tick
						got, off := g.townFrame(id)
						if !a.spec.Visible(minute) {
							if got != nil {
								t.Fatalf("%s hidden window changed", id)
							}
							continue
						}
						want := a.frames[a.spec.Index(tick)]
						if got != want.img || off != want.offset {
							t.Fatalf("%s minute %d tick %d changed legacy frame", id, minute, tick)
						}
					}
				}
			}
			for _, l := range c.Active().TownAnimals.Looks {
				if l.Optional {
					continue
				}
				for clip, f := range l.Clips {
					for col := 0; col < f.Count; col++ {
						p := r.YardPose{Clip: clip, Column: col, X: 100, Y: 120, Moving: true, Flip: true}
						if got := yardVisualPose(p, l, true); got != p {
							t.Fatalf("legacy %s/%s/%d quiet changed pose", l.ID, clip, col)
						}
					}
				}
			}
		})
	}
}

func TestProductionCapybaraAtomicOptionalAtlas(t *testing.T) {
	d := c.Active().TownAnimals
	idx := -1
	for i, l := range d.Looks {
		if l.ID == "capybara" {
			idx = i
		}
	}
	if idx < 0 || !d.Looks[idx].Optional {
		t.Fatal("missing optional capybara")
	}
	l := d.Looks[idx]
	for _, missing := range []string{"all", "look", "bubbles", "submerged", "dive", "emerge", "none"} {
		t.Run(missing, func(t *testing.T) {
			dir := t.TempDir()
			for _, look := range d.Looks {
				if look.Optional && look.ID != "capybara" {
					continue
				}
				if look.ID == "capybara" && missing == "all" {
					continue
				}
				yardWriteTestSheet(t, dir, look.Asset, look.Sheet, true)
				for id, clip := range look.Clips {
					if look.ID == "capybara" && id == missing {
						continue
					}
					if clip.Asset != "" {
						yardWriteTestSheet(t, dir, clip.Asset, *clip.Sheet, true)
					}
				}
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			g := &riverGame{}
			if err = CheckTownYardArtwork(root, d, false); err != nil {
				t.Fatal("old required pack", err)
			}
			if err = g.loadYardAnimals(root, d); err != nil {
				t.Fatal(err)
			}
			defer g.loadYardAnimals(root, nil)
			for i, look := range d.Looks {
				if !look.Optional {
					for id, cl := range look.Clips {
						if len(g.townYards[i][id]) != cl.Count {
							t.Fatal("required slot lost", i, id)
						}
					}
				}
			}
			if missing != "none" {
				if g.townYards[idx] != nil {
					t.Fatal("partial optional look renders")
				}
				return
			}
			if len(g.townYards[idx]) != 6 {
				t.Fatal("six audited clips missing")
			}
			for id, cl := range l.Clips {
				if len(g.townYards[idx][id]) != cl.Count {
					t.Fatal(id)
				}
				p := r.YardPose{X: 1880, Y: 472, Clip: id, Column: cl.Count - 1, WaterStatic: true}
				q := yardVisualPose(p, l, true)
				if q.Clip != "idle" || q.Column != 0 || q.X != p.X || q.Y != p.Y {
					t.Fatal(q)
				}
			}
		})
	}
}
