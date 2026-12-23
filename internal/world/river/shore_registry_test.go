package river

import (
	"encoding/binary"
	"encoding/json"
	"hash/fnv"
	"os"
	"path/filepath"
	"testing"

	rivercontent "cozyfarm.local/golang/content/river"
)

// Golden obtained independently from git 7846710: all 65,536 source points
// plus their corresponding 4,096 native contact rows in mask/row order.
func TestRegisteredShoreMatchesPinnedNativeGeometry(t *testing.T) {
	for _, d := range []*shoreData{currentShoreData(), historicalShoreData()} {
		h := fnv.New64a()
		for _, s := range d.styles {
			for y := range Tile {
				var b [2]byte
				binary.LittleEndian.PutUint16(b[:], s.blocked[y])
				h.Write(b[:])
				for x := range Tile {
					q := s.Pixel(x, y)
					binary.LittleEndian.PutUint16(b[:], uint16(q.X))
					h.Write(b[:])
					binary.LittleEndian.PutUint16(b[:], uint16(q.Y))
					h.Write(b[:])
				}
			}
		}
		if got := h.Sum64(); got != 0x788776ce576fc14d {
			t.Fatalf("native shore changed: %016x", got)
		}
	}
}

func TestNewTerrainRegistryCannotReuseOldSolesOrShoreStamps(t *testing.T) {
	baseline := rivercontent.Active()
	defer func() {
		if err := rivercontent.Activate(baseline); err != nil {
			t.Fatal(err)
		}
	}()
	p := At(81, 158)
	v := p.Center()
	old := ShoreArt(p)
	oldRows := ShoreRows(p)
	oldCorners := PlayerContactPoints(v)
	tmp := t.TempDir()
	content := filepath.Join("..", "..", "..", "content", "river")
	for _, name := range []string{"objects.v1.json", "trees.v1.json", "terrain.v1.json"} {
		data, err := os.ReadFile(filepath.Join(content, name))
		if err != nil {
			t.Fatal(err)
		}
		if name == "terrain.v1.json" {
			var tdoc rivercontent.TerrainSpec
			if err := json.Unmarshal(data, &tdoc); err != nil {
				t.Fatal(err)
			}
			tdoc.Shore.LipPixels = 0
			tdoc.Shore.Collision = nil // legacy external v1 registration also drives the new contour
			tdoc.PlayerSole = rivercontent.SoleSpec{Left: -2, Right: 2, Top: -1, Bottom: 0}
			data, err = json.Marshal(tdoc)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(tmp, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	alt, err := rivercontent.LoadDir(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if err = rivercontent.Activate(alt); err != nil {
		t.Fatal(err)
	}
	if old.Generation() == ShoreArt(p).Generation() || oldRows == ShoreRows(p) || oldCorners == PlayerContactPoints(v) {
		t.Fatal("custom JSON did not update live terrain or feet")
	}
	feet := PlayerContactPoints(v)
	if w, h := PlayerSoleSize(); w != 4 || h != 1 || feet[0].X != v.X-2 || feet[0].Y != v.Y-1 {
		t.Fatalf("wrong customized soles %v", feet)
	}
	// Run an actual movement ray: the zero-lip profile now stops earlier than
	// the old north bank, but the old-load witness keeps the pinned contact.
	s := New()
	s.Player = p.Center()
	s.Player.Y = float64(p.Row*Tile - 8)
	for range 24 {
		s.Move(0, 1)
	}
	if s.Player.Y >= float64(p.Row*Tile+2) || oldRows != historicalShoreRows(p) || historicalSole().Left != -3 {
		t.Fatalf("loaded or historical motion calibration crossed: %v", s.Player)
	}
}
