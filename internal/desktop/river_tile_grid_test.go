package desktop

import (
	"encoding/json"
	"image"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverTileGridLinesUseExactNativeCells(t *testing.T) {
	tests := []struct{ cam, want int }{{0, 0}, {1, 31}, {31, 1}, {32, 0}, {33, 31}, {1450, 22}, {4753, 15}, {-1, 1}}
	if r.Tile != 16 || riverGridStep != 32 {
		t.Fatal("native tile/grid scale changed")
	}
	for _, tt := range tests {
		got := riverGridFirstLine(tt.cam)
		if got != tt.want {
			t.Fatalf("camera %d: got %d want %d", tt.cam, got, tt.want)
		}
		for i := 0; i < 7; i++ {
			if (got+i*riverGridStep+tt.cam)%riverGridStep != 0 {
				t.Fatal("grid drifts off a true tile boundary")
			}
		}
	}
}

func TestRiverRockAtlasKeepsExactKindFrameAndSource(t *testing.T) {
	p := r.At(59, 170)
	src := map[string]string{
		"rock":  "Outdoor decoration/Outdoor_Decor.png",
		"shoal": "Outdoor decoration/Outdoor_Decor_Animations/Water_Decor_Animations/Water_Rocks/Rock_3_Water_Anim.png",
	}
	trace := riverTileSourceTrace{baseN: 1}
	rock, folder := trace.rockLabels(p, src)
	if rock != "" || folder != "" {
		t.Fatal("ground-only trace suddenly contains a rock")
	}
	trace.rock = riverTileRockTrace{part: riverTilePart{"rock", image.Rect(48, 96, 64, 112)}}
	rock, folder = trace.rockLabels(p, src)
	if rock != "Đá đất · Outdoor decoration/Outdoor_Decor.png (48,96) 16×16" || folder != "" {
		t.Fatal("dry source mixed with water", rock, folder)
	}
	trace.rock = riverTileRockTrace{part: riverTilePart{"shoal", image.Rect(80, 0, 96, 16)}, water: true, frame: 5}
	rock, folder = trace.rockLabels(p, src)
	if rock != "Đá nước · Khung 5 · Rock_3_Water_Anim.png (80,0) 16×16" ||
		folder != "Thư mục · Outdoor decoration/Outdoor_Decor_Animations/Water_Decor_Animations/Water_Rocks" {
		t.Fatal("water frame or original source lost", rock, folder)
	}
	trace.rock = riverTileRockTrace{part: riverTilePart{"shoal", image.Rect(96, 0, 112, 16)}, water: true, frame: 6}
	rock, _ = trace.rockLabels(p, src)
	if rock != "Đá nước · Khung 6 · Rock_3_Water_Anim.png (96,0) 16×16" {
		t.Fatal("different actual water frame kept the earlier rect", rock)
	}
	if rock, folder := trace.rockLabels(r.At(-1, -1), src); rock != "" || folder != "" {
		t.Fatal("stale water source survived invalid aim")
	}
	for _, c := range []r.Cell{r.At(-1, -1), p} {
		rock, folder := trace.rockLabels(c, nil)
		if rock != "" || folder != "" {
			t.Fatal("must not guess an atlas for an undrawn/unknown source", rock, folder)
		}
	}
}

func TestRiverRockAtlasWrapsAtDirectorySeparatorWithoutLosingPath(t *testing.T) {
	full := "Thư mục · Outdoor decoration/Outdoor_Decor_Animations/Water_Decor_Animations/Water_Rocks"
	first, rest := riverTileRockFolderLines(full)
	if first != "Thư mục · Outdoor decoration/Outdoor_Decor_Animations/" ||
		rest != "Water_Decor_Animations/Water_Rocks" || first+rest != full {
		t.Fatal("water rock folder layout lost an exact directory component", first, rest)
	}
	if one, extra := riverTileRockFolderLines(""); one != "" || extra != "" {
		t.Fatal("absent source cannot produce a phantom folder", one, extra)
	}
}

func TestRiverAtlasShowsOriginalSourceSizeOrderAndScope(t *testing.T) {
	river := r.At(56, 170)
	bridge := riverTileSourceTrace{}
	bridge.note(riverTilePart{"water", image.Rect(0, 0, 16, 16)}, false)
	bridge.note(riverTilePart{"bridge", image.Rect(16, 28, 32, 44)}, true)
	p := map[string]string{"water": "Tiles/Water/Water_Middle.png", "bridge": "Tiles/Bridge/Bridge_Wood_1.png", "edge": "Tiles/Grass/Grass_Tiles_3.png", "paving": "Tiles/Pavement_Tiles.png"}
	base, overlay := bridge.sourceLabels(river, p)
	if base != "Nền · Tiles/Water/Water_Middle.png (0,0) 16×16" || overlay != "Phủ · Tiles/Bridge/Bridge_Wood_1.png (16,28) 16×16" {
		t.Fatalf("bridge preview lost original image offsets: %q, %q", base, overlay)
	}
	road := riverTileSourceTrace{}
	for _, xy := range []image.Point{{16, 80}, {24, 80}, {16, 88}, {24, 88}} {
		road.note(riverTilePart{"edge", image.Rectangle{Min: xy, Max: xy.Add(image.Pt(8, 8))}}, false)
	}
	road.note(riverTilePart{"paving", image.Rect(0, 0, 16, 16)}, true)
	base, overlay = road.sourceLabels(r.At(55, 150), p)
	if base != "Nền · Tiles/Grass/Grass_Tiles_3.png · 8×8 · TL 16,80  TR 24,80  BL 16,88  BR 24,88" ||
		overlay != "Phủ · Tiles/Pavement_Tiles.png (0,0) 16×16" {
		t.Fatalf("quarter order or overlay lost: %q, %q", base, overlay)
	}
	for _, tt := range []struct {
		trace *riverTileSourceTrace
		aim   r.Cell
	}{{&road, r.At(-1, -1)}, {&riverTileSourceTrace{}, river}, {nil, river}} {
		base, overlay := tt.trace.sourceLabels(tt.aim, p)
		if base != "" || overlay != "" {
			t.Fatal("an invalid or undrawn cell may not keep a stale atlas reference", base, overlay)
		}
	}
}

func TestRiverTileGridIsOptionalAndDoesNotChangeFarm(t *testing.T) {
	g := farmCheckGame()
	if g.riverTileGridVisible() {
		t.Fatal("grid on by default")
	}
	before, err := json.Marshal(g.s)
	if err != nil {
		t.Fatal(err)
	}
	g.toggleRiverTileGrid()
	if !g.riverTileGridVisible() {
		t.Fatal("explicit debug toggle didn't show grid")
	}
	g.mapOpen = true
	if g.riverTileGridVisible() {
		t.Fatal("grid spills into paused map")
	}
	g.mapOpen = false
	if !g.riverTileGridVisible() {
		t.Fatal("grid toggle lost after modal")
	}
	g.toggleRiverTileGrid()
	after, err := json.Marshal(g.s)
	if err != nil || string(before) != string(after) || g.riverTileGridVisible() {
		t.Fatal("display toggle touched persisted state")
	}
	if err := g.prepareRiverTileGrid(true); err != nil {
		t.Fatal(err)
	}
	if get := riverTileGridLabel(g.aim); !strings.Contains(get, "Hàng 56, cột 170") || !strings.Contains(get, "cầu") {
		t.Fatal("badge did not report the exact aimed terrain cell", get)
	}
}
