package animalart

import (
	"cozyfarm.local/golang/internal/farm"
	"github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/color"
	"math"
	"testing"
)

func TestLivestockDistanceCadenceAndDirections(t *testing.T) {
	for _, species := range []int{farm.Chicken, farm.Cow} {
		perFrame := 2.5
		if species == farm.Cow {
			perFrame = 2
		}
		for _, dir := range []int{farm.West, farm.East, farm.North, farm.South} {
			m := LivestockMotion{Facing: dir, Side: farm.West, Action: LivestockWalk}
			count := specs[species].walkCount
			expectedRow := specs[species].walkRow
			if species == farm.Cow && dir == farm.North {
				expectedRow = 5
			}
			if species == farm.Cow && dir == farm.South {
				expectedRow = 4
			}
			for step := 0; step < count*3; step++ {
				m.Distance = float64(step)*perFrame + .01
				m.Elapsed = 9999 + float64(step)*.64
				f, flip := selectLivestockFrame(species, m, false)
				if f != (frame{expectedRow, step % count}) || flip != (dir == farm.East) {
					t.Fatal(species, dir, step, f, flip)
				}
				m.Elapsed = 0
				q, qflip := selectLivestockFrame(species, m, false)
				if q != f || qflip != flip {
					t.Fatal("global/state time drove foot")
				}
			}
			for _, act := range []LivestockAction{LivestockIdle, LivestockForage, LivestockShelter, LivestockWalk} {
				m.Action = act
				m.Elapsed = 0
				reduced := act == LivestockWalk
				f, flip := selectLivestockFrame(species, m, reduced)
				wantRow := 0
				if species == farm.Cow && dir == farm.North {
					wantRow = 2
				}
				if species == farm.Cow && dir == farm.South {
					wantRow = 1
				}
				if act == LivestockForage && (species == farm.Chicken || dir == farm.West || dir == farm.East) {
					wantRow = 2
					if species == farm.Cow {
						wantRow = 6
					}
				}
				if f != (frame{wantRow, 0}) || flip != (dir == farm.East) {
					t.Fatal("stationary or RM gait", species, dir, act, f, flip)
				}
			}
		}
	}
	for _, d := range []float64{-1, math.NaN(), math.Inf(1)} {
		if f, _ := selectLivestockFrame(farm.Chicken, LivestockMotion{Facing: farm.East, Action: LivestockWalk, Distance: d}, false); f != (frame{}) {
			t.Fatal("invalid distance animated", d, f)
		}
	}
}
func TestLivestockFallbackAndOptionalArtIndependent(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, farm.Chicken, 0)
	a, n := Load(root)
	defer a.Close()
	if n != 1 {
		t.Fatal(n)
	}
	dst := ebiten.NewImage(64, 64)
	defer dst.Deallocate()
	m := LivestockMotion{Facing: farm.West, Action: LivestockForage, Elapsed: 2}
	if !a.DrawLivestock(dst, farm.Chicken, 32, 32, 1, m, false) {
		t.Fatal("unknown forage hid chicken")
	}
	if a.DrawLivestock(dst, farm.Cow, 32, 32, 1, m, false) {
		t.Fatal("missing sheet did not use fallback")
	}
	if a.DrawLivestock(dst, farm.Duck, 32, 32, 1, m, false) {
		t.Fatal("unrelated duck entered new renderer")
	}
}

func TestLivestockStationaryAuditedRowsAndMissingGroupFallback(t *testing.T) {
	for _, species := range []int{farm.Chicken, farm.Cow} {
		m := LivestockMotion{Facing: farm.East, Side: farm.East, Action: LivestockIdle, Elapsed: .8}
		if f, flip := selectLivestockFrame(species, m, false); f != (frame{0, 1}) || !flip {
			t.Fatal("idle row", species, f, flip)
		}
		m.Action = LivestockForage
		for j := 0; j < 8; j++ {
			m.Elapsed = float64(j)/6 + .00001
			f, flip := selectLivestockFrame(species, m, false)
			row := 2
			if species == farm.Cow {
				row = 6
			}
			if f != (frame{row, j}) || !flip {
				t.Fatal("forage row", species, f, flip)
			}
		}
		m.Action = LivestockForage
		m.Facing = farm.North
		m.Elapsed = .8
		if f, _ := selectLivestockFrame(species, m, true); f.col != 0 || (species == farm.Cow && f.row != 2) {
			t.Fatal("RM not direction idle", f)
		}
		if species == farm.Cow {
			if f, flip := selectLivestockFrame(species, m, false); f != (frame{2, 1}) || flip {
				t.Fatal("cow north became grazing side", f, flip)
			}
		}
	}
}

func TestLivestockOptionalGroupsRequireEveryFrameAlpha(t *testing.T) {
	for _, species := range []int{farm.Chicken, farm.Cow} {
		spec := specs[species]
		im := image.NewRGBA(image.Rect(0, 0, spec.w, spec.h))
		groups := livestockExtraGroups(species)
		for _, group := range groups {
			for _, f := range group {
				p := f.rect(spec.size).Min.Add(image.Pt(16, 18))
				im.SetRGBA(p.X, p.Y, color.RGBA{10, 20, 30, 255})
			}
		}
		n := 0
		for _, g := range groups {
			n += len(g)
		}
		if got := verifiedLivestockExtraFrames(im, species); len(got) != n {
			t.Fatal("verified frame count", species, got)
		}
		p := groups[len(groups)-1][4].rect(spec.size).Min.Add(image.Pt(16, 18))
		im.SetRGBA(p.X, p.Y, color.RGBA{})
		if got := verifiedLivestockExtraFrames(im, species); len(got) != n-8 {
			t.Fatal("partially transparent forage group accepted", species, got)
		}
	}
}
