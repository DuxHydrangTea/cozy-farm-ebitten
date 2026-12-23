package desktop

import (
	"image"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func TestRiverSoilAtlasTracesExactlyTheDryAndWetDraws(t *testing.T) {
	s := r.New()
	for id, f := range s.Fields {
		f.Moist = 0
		s.Fields[id] = f
	}
	focus := r.At(60, 95)
	g := &riverGame{s: s, aim: focus, view: e.NewImage(641, 361), art: map[string]*e.Image{
		"dirt": e.NewImage(48, 160), "dry": e.NewImage(112, 128), "wet": e.NewImage(112, 128),
	}}
	t.Cleanup(g.view.Deallocate)
	for _, im := range g.art {
		t.Cleanup(im.Deallocate)
	}
	paths := map[string]string{
		"dry": "Tiles/FarmLand/FarmLand_Tile.png",
		"wet": "Tiles/FarmLand/FarmLand_Wet_Tile.png",
	}
	probe := func(p r.Cell) riverTileSourceTrace {
		g.aim = p
		trace := riverTileSourceTrace{baseN: 1}
		g.fields(90*16, 54*16, &trace.soil)
		return trace
	}
	dry := probe(focus)
	wantDry := [4]image.Rectangle{
		image.Rect(32, 16, 40, 24), image.Rect(40, 16, 48, 24),
		image.Rect(32, 24, 40, 32), image.Rect(40, 24, 48, 32),
	}
	if dry.soil.dry.parts != wantDry || dry.soil.wet.key != "" {
		t.Fatalf("dry only actual atlas pieces: %+v", dry.soil)
	}
	if s.Use(r.Pour, focus, r.At(0, 1), 0) != 1 {
		t.Fatal("could not water selected plot")
	}
	wet := probe(focus)
	// The wetted tile is isolated among dry neighbors, unlike the dry layer.
	wantWet := [4]image.Rectangle{
		image.Rect(16, 0, 24, 8), image.Rect(56, 0, 64, 8),
		image.Rect(16, 40, 24, 48), image.Rect(56, 40, 64, 48),
	}
	if wet.soil.dry.parts != wantDry || wet.soil.wet.parts != wantWet {
		t.Fatalf("actual dry/wet atlas pieces: %+v", wet.soil)
	}
	folder, lines := wet.soilLabels(focus, paths)
	if folder != "Tiles/FarmLand/" || lines[0] != "Luống nền · FarmLand_Tile.png · 8×8 · TL 32,16  TR 40,16  BL 32,24  BR 40,24" ||
		lines[1] != "Phủ ướt · FarmLand_Wet_Tile.png · 8×8 · TL 16,0  TR 56,0  BL 16,40  BR 56,40" || lines[2] != "" || lines[3] != "" {
		t.Fatalf("wrong labels for actual drawn sources: %q %q", folder, lines)
	}
	t.Logf("actual source directory %q, filenames and original 8×8 rectangles: %q", folder, lines)
	splitDir, splitLabels := wet.soilLabels(focus, map[string]string{"dry": paths["dry"], "wet": "Other/" + "FarmLand_Wet_Tile.png"})
	if splitDir != "" || splitLabels[0] != "Luống nền · Tiles/FarmLand/FarmLand_Tile.png" || splitLabels[2] != "Phủ ướt · Other/FarmLand_Wet_Tile.png" {
		t.Fatalf("mixed source directories lost their exact path: %q %q", splitDir, splitLabels)
	}
	for _, p := range []r.Cell{focus.Add(0, -3), r.At(7, 7), r.At(-1, -1)} {
		trace := probe(p)
		if nonempty, got := trace.soilLabels(p, paths); nonempty != "" || got != ([4]string{}) {
			t.Fatalf("previewed undrawn or unrelated soil at %v: %q", p, got)
		}
	}
	s.Fields[focus.ID()] = r.Plot{Bare: true}
	bare := probe(focus)
	folder, missing := wet.soilLabels(focus, nil)
	if bare.soil != (riverTileSoilTrace{}) || folder != "" || missing != ([4]string{}) {
		t.Fatal("bare soil skirt or missing art path must not invent a tilled source")
	}
}
