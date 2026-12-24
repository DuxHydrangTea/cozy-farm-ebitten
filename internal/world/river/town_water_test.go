package river

import (
	c "cozyfarm.local/golang/content/river"
	"image"
	"testing"
)

// Compare the actual town pond against the licensed farm's existing mask,
// probes and straight collision faces. The representation is not an F8-only
// outline, a visual-only blue rectangle, or cell-center-only physics.
func TestTownPondSharesNativeShoreAndPhysicalFootprints(t *testing.T) {
	town := &c.Active().Town
	if len(town.WaterPatches) == 0 {
		t.Fatal("shipped district has no authored pond")
	}
	var wet, core, shore, diag int
	var shoreTypes [4]bool
	probe := New()
	enterVillage(t, probe)
	town.WaterBounds(func(box image.Rectangle) bool {
		for row := box.Min.Y / Tile; row < box.Max.Y/Tile; row++ {
			for col := box.Min.X / Tile; col < box.Max.X/Tile; col++ {
				p := At(row, col)
				wet++
				stamp, rows := TownShoreArt(p)
				m, _ := town.WaterMask(row, col)
				if stamp != &currentShoreData().styles[m] || rows != currentShoreData().styles[m].blocked {
					t.Fatal("wrong native source/mask generation", p)
				}
				if probe.Fits(p.Center()) {
					t.Fatal("player can stand in the pond", p)
				}
				if m == 255 {
					core++
				} else {
					shore++
				}
				for i, d := range []Cell{{-1, 0}, {0, 1}, {1, 0}, {0, -1}} {
					if _, n := town.WaterMask(row+d.Row, col+d.Col); !n {
						shoreTypes[i] = true
					}
				}
				n := 0
				TownShoreFaces(p, func(f ShoreFace) bool {
					n++
					for k := 0; k < f.N; k++ {
						a, b := f.Points[k], f.Points[(k+1)%f.N]
						if a.X != b.X && a.Y != b.Y {
							diag++
						}
					}
					return true
				})
				if n == 0 {
					t.Fatal("water tile has no measured face", p)
				}
			}
		}
		return true
	})
	if wet < 2 || core == 0 || shore < 4 || diag == 0 || shoreTypes != ([4]bool{true, true, true, true}) {
		t.Fatalf("unconvincing pond: wet %d full %d banks %d diag %d", wet, core, shore, diag)
	}
	// A person can approach from the south but not step into water. Locate
	// a genuinely south-facing straight donor independent of a particular home.
	clearBanks := 0
	town.WaterBounds(func(box image.Rectangle) bool {
		for row := box.Min.Y / Tile; row < box.Max.Y/Tile; row++ {
			for col := box.Min.X / Tile; col < box.Max.X/Tile; col++ {
				if _, dry := town.WaterMask(row+1, col); dry {
					continue
				}
				p := At(row, col)
				dry := At(row+1, col).Center()
				if !probe.Fits(dry) {
					continue
				}
				if townEdge(dry, p.Center()) {
					t.Fatal("crossed visual bank", p)
				}
				clearBanks++
			}
		}
		return true
	})
	if clearBanks == 0 {
		t.Fatal("pond has no reachable clear dry shore")
	}
	n := 0
	TownShoreSegments(image.Rect(0, 0, town.Cols*Tile, town.Rows*Tile), func(a, b image.Point) bool {
		if a == b {
			t.Fatal("zero water edge")
		}
		n++
		return true
	})
	if n < 4 {
		t.Fatal("incomplete F8 outline")
	}
	t.Logf("actual pond: %d wet tiles, %d full, %d banks; %d exterior straight chords; %d dry south approaches", wet, core, shore, n, clearBanks)
}
func TestTownLegacyVisitNowOnPondLandsSafely(t *testing.T) {
	reg := c.Active()
	if len(reg.Town.WaterPatches) == 0 {
		t.Fatal("missing pond")
	}
	s := New()
	enterVillage(t, s)
	oldReturn, wallet, clock := s.TownVisit.FarmReturn, s.Coins, s.Minutes
	cell := reg.Town.WaterPatches[0]
	s.Player = At(cell[0], cell[1]).Center()
	// Valid shape of an old content hash, never accept current/untrusted wet saves silently.
	s.TownVisit.Content = "0000000000000000000000000000000000000000000000000000000000000001"
	got := townRead(t, townBytes(t, s))
	landing := townCell(reg.Town.Portal.TownArrival).Center()
	if got.Player != landing || got.TownVisit.FarmReturn != oldReturn || got.Coins != wallet || got.Minutes != clock || got.TownVisit.Content != reg.Digest() || !townCanReturn(got.Player) {
		t.Fatal("stale visit failed safe rebind")
	}
	s.TownVisit.Content = reg.Digest()
	if s.ValidateLoaded() == nil {
		t.Fatal("fabricated already-current wet position was blessed")
	}
}
