package desktop

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"testing"

	"cozyfarm.local/golang/internal/landground"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// This exercises the production draw traversal's budget and invalidation,
// without GPU readback. Pixel parity remains the separate native oracle.
func TestDuxSoilChunkBudgetAndSnapshotReplacement(t *testing.T) {
	g := &riverGame{s: r.New(), view: e.NewImage(512, 320), art: map[string]*e.Image{}}
	defer g.view.Deallocate()
	defer g.soilChunks.resetArt()
	defer g.soilAtlas.clear()
	for key, pixels := range soilSyntheticAtlases() {
		src := e.NewImageFromImage(pixels)
		g.art[key] = src
		defer src.Deallocate()
		g.soilChunks.rememberArt(key, src, pixels, pixels.Bounds())
		if !g.soilAtlas.install(key, src, pixels) {
			t.Fatalf("atlas %s rejected", key)
		}
	}
	const ox, oy, w, h = 256, 256, 512, 320
	g.s.Fields = mixedSoilChunkFields()
	pivot := r.At(32, 32)
	g.s.Fields[pivot.ID()] = r.Plot{Moist: 100, Planted: true, Crop: r.CropWheat}
	draw := func() {
		g.view.Clear()
		if !g.drawSoilChunks(ox, oy, w, h) {
			t.Fatal("eligible traversal unexpectedly used full legacy path")
		}
		if len(g.soilChunks.entries) > soilChunkCapacity {
			t.Fatal("cache exceeded capacity")
		}
	}
	draw()
	if len(g.soilChunks.entries) != soilChunkBuildBudget {
		t.Fatal("cold frame did not respect bake budget")
	}
	draw()
	if len(g.soilChunks.entries) != 4 {
		t.Fatal("expected four warm visible chunks")
	}
	old := maps.Clone(g.soilChunks.entries)
	canonical := g.s
	candidate := *canonical
	candidate.Fields = maps.Clone(canonical.Fields)
	g.adoptRealtimeCandidate(&candidate)
	if g.s != &candidate {
		t.Fatal("replacement snapshot was not adopted")
	}
	draw()
	for c, entry := range old {
		if g.soilChunks.entries[c].img != entry.img {
			t.Fatalf("equivalent snapshot rebaked %v", c)
		}
	}
	candidate.Fields[pivot.ID()] = r.Plot{Bare: true}
	for c, entry := range old {
		if got := soilSignature(candidate.Fields, c); got == entry.key {
			t.Fatalf("corner mutation did not invalidate %v", c)
		}
	}
	draw()
	if len(g.soilChunks.entries) != soilChunkBuildBudget {
		t.Fatal("dirty first frame retained stale image or exceeded bake budget")
	}
	for c, entry := range g.soilChunks.entries {
		if entry.img == old[c].img || entry.key != soilSignature(candidate.Fields, c) {
			t.Fatalf("stale cached image at %v", c)
		}
	}
	draw()
	if len(g.soilChunks.entries) != 4 {
		t.Fatal("deferred chunks did not rebuild on next frame")
	}
	for c, entry := range g.soilChunks.entries {
		if entry.img == old[c].img || entry.key != soilSignature(candidate.Fields, c) {
			t.Fatalf("stale cache after full rebuild at %v", c)
		}
	}
	if f := canonical.Fields[pivot.ID()]; f.Bare || f.Moist != 100 {
		t.Fatal("old snapshot changed")
	}
}

// Opt-in real art reload lifecycle witness; reads the authorized pack only,
// does not serialize/cache artwork or touch any player save.
func TestDuxSoilAtlasAndChunkArtReload(t *testing.T) {
	root := os.Getenv("COZY_QA_ASSETS")
	if root == "" {
		t.Skip("requires authorized local art pack")
	}
	g := &riverGame{s: r.New()}
	defer g.soilChunks.resetArt()
	defer g.soilAtlas.clear()
	before, err := json.Marshal(g.s)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.loadRiver(root); err != nil {
		t.Fatal(err)
	}
	if !g.soilChunks.ready(g.art) {
		t.Fatal("first art binding not ready")
	}
	parts := landground.Farmland(func(_, _ int) bool { return true })
	oldDry := g.art["dry"]
	oldAtlas := g.soilAtlas.lookup("dry", oldDry, parts)
	if oldAtlas == nil {
		t.Fatal("initial atlas missing")
	}
	c := soilChunkCoord{1, 1}
	g.soilChunks.store(c, soilChunkSignature{soilPresent}, e.NewImage(soilChunkPixels, soilChunkPixels))
	if err := g.loadRiver(root); err != nil {
		t.Fatal(err)
	}
	if len(g.soilChunks.entries) != 0 || g.soilChunks.clock != 0 || !g.soilChunks.ready(g.art) {
		t.Fatal("reload retained cache or failed to bind new art")
	}
	newDry := g.art["dry"]
	if newDry == oldDry || g.soilAtlas.lookup("dry", oldDry, parts) != nil {
		t.Fatal("reload accepted old art")
	}
	if got := g.soilAtlas.lookup("dry", newDry, parts); got == nil || got == oldAtlas {
		t.Fatal("reload did not replace atlas cell")
	}
	if g.grassBatch.source != g.art["grass"] {
		t.Fatal("grass batch bound stale art")
	}
	after, err := json.Marshal(g.s)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("art reload changed persisted state", err)
	}
}
