package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	c "cozyfarm.local/golang/content/river"
)

func TestNoArtContentCheckUsesTheSameRegistryAsRealLaunch(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "cozy_farm.exe")
	fallback, source, err := riverContentSource(exe, "")
	if err != nil || source != "embedded" || len(fallback.Digest()) != 64 {
		t.Fatal(source, err)
	}
	dir := filepath.Join(root, "content", "river")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if _, _, err := riverContentSource(exe, ""); err == nil {
		t.Fatal("broken installation silently ignored")
	}
	for _, name := range []string{"objects.v1.json", "trees.v1.json", "terrain.v1.json"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "content", "river", name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	selected, source, err := riverContentSource(exe, "")
	if err != nil || source != dir || selected.Digest() != fallback.Digest() {
		t.Fatal(source, err)
	}
	var out bytes.Buffer
	if err := run([]string{"--river-content-check", "--content", dir}, &out, &out); err != nil || !strings.Contains(out.String(), selected.Digest()) {
		t.Fatal(out.String(), err)
	}
	if _, _, err := riverContentSource(exe, filepath.Join(root, "missing")); err == nil {
		t.Fatal("explicit invalid content must fail, not fall back")
	}
	if err = os.WriteFile(filepath.Join(dir, "trees.v1.json"), []byte(`{"version":77}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = riverContentSource(exe, ""); err == nil || !strings.Contains(err.Error(), "trees.v1.json") {
		t.Fatal("missing actionable document error", err)
	}
}

func TestOptionalHeaderCheckAgainstSuppliedArtRoot(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "atlas.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 48, 80))); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	reg := &c.Registry{
		Objects: c.ObjectDocument{Sprites: []c.SpriteSpec{{ID: "sample", Path: "atlas.png", Source: [4]int{1, 2, 16, 16}}}},
		Terrain: c.TerrainSpec{Shore: c.BankSpec{Atlas: c.BankAtlas{Asset: "atlas.png", Width: 48, Height: 80}}},
	}
	if err := checkContentArt(reg, dir); err != nil {
		t.Fatal(err)
	}
	reg.Objects.Sprites[0].Source = [4]int{40, 0, 16, 16}
	if err := checkContentArt(reg, dir); err == nil || !strings.Contains(err.Error(), "sample") {
		t.Fatal("invalid PNG crop lacks its sprite ID", err)
	}
}

func TestOfflineAuthorCommandRejectsEngineArtKey(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"objects.v1.json", "trees.v1.json", "terrain.v1.json"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "content", "river", name))
		if err != nil {
			t.Fatal(err)
		}
		if name == "objects.v1.json" {
			var doc c.ObjectDocument
			if err := json.Unmarshal(b, &doc); err != nil {
				t.Fatal(err)
			}
			sample := doc.Sprites[0]
			sample.ID = "water"
			doc.Sprites = append(doc.Sprites, sample)
			b, err = json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := run([]string{"--river-content-check", "--content", dir}, &out, &out); err == nil || !strings.Contains(err.Error(), "water") || strings.Contains(out.String(), "River content v1 OK") {
		t.Fatal("renderer and CLI disagree on engine-owned key", out.String(), err)
	}
}

func TestDockAuthorFramesCheckedAgainstActualPNG(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "dock.png"))
	if err != nil {
		t.Fatal(err)
	}
	art := image.NewRGBA(image.Rect(0, 0, 48, 80))
	for y := 0; y < 32; y++ {
		for x := 0; x < 16; x++ {
			art.SetRGBA(x, y, color.RGBA{100, 65, 45, 255})
		}
	}
	if err = png.Encode(f, art); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	reg := &c.Registry{Terrain: c.TerrainSpec{
		Shore: c.BankSpec{Atlas: c.BankAtlas{Asset: "dock.png", Width: 48, Height: 80}},
		Dock: &c.DockSpec{DeckAsset: "dock.png", DeckRows: [2][4]int{{0, 0, 16, 16}, {0, 16, 16, 16}},
			BoatAsset: "dock.png", BoatSource: [4]int{0, 0, 48, 48},
			Trim: []c.DockDetail{{Source: [4]int{16, 32, 16, 16}}}},
	}}
	if err := checkContentArt(reg, dir); err != nil {
		t.Fatal(err)
	}
	reg.Terrain.Dock.Trim[0].Source = [4]int{40, 0, 16, 16}
	if err := checkContentArt(reg, dir); err == nil || !strings.Contains(err.Error(), "dock.trim[0]") {
		t.Fatal("unknown out-of-bounds pier detail", err)
	}
	reg.Terrain.Dock.Trim[0].Source = [4]int{16, 32, 16, 16}
	reg.Terrain.Dock.BoatSource = [4]int{16, 0, 48, 48}
	if err := checkContentArt(reg, dir); err == nil || !strings.Contains(err.Error(), "dock.boat_source") {
		t.Fatal("unknown out-of-bounds boat frame", err)
	}
	reg.Terrain.Dock.BoatSource = [4]int{0, 0, 48, 48}
	// An external author can take the full lengthwise caps from another
	// atlas. Validate the real dimensions of that file, not the planks'.
	other, err := os.Create(filepath.Join(dir, "edge.png"))
	if err != nil {
		t.Fatal(err)
	}
	edge := image.NewRGBA(image.Rect(0, 0, 16, 12))
	// Body y=0 lines up with capped y=2; the rest may be transparent.
	for x := 0; x < 16; x++ {
		y := 2
		if x >= 4 && x < 12 {
			y = 0
		}
		edge.SetRGBA(x, y, color.RGBA{100, 65, 45, 255})
	}
	if err = png.Encode(other, edge); err != nil {
		t.Fatal(err)
	}
	if err = other.Close(); err != nil {
		t.Fatal(err)
	}
	band := c.DockBand{West: [4]int{0, 0, 4, 6}, Body: [4]int{4, 0, 8, 4}, East: [4]int{12, 0, 4, 6}, CapLift: 2}
	reg.Terrain.Dock.Rim = &c.DockRim{Asset: "edge.png", North: band, South: band}
	if err := checkContentArt(reg, dir); err != nil {
		t.Fatal("separate rim atlas ignored", err)
	}
	reg.Terrain.Dock.Rim.South.East = [4]int{15, 0, 4, 6}
	if err := checkContentArt(reg, dir); err == nil || !strings.Contains(err.Error(), "dock.rim.south.east") {
		t.Fatal("bad lower corner not identified", err)
	}
	reg.Terrain.Dock.Rim.South.East = [4]int{12, 5, 4, 6}
	if err := checkContentArt(reg, dir); err == nil || !strings.Contains(err.Error(), "dock.rim.south") {
		t.Fatal("transparent split beam accepted", err)
	}
	reg.Terrain.Dock.Rim = nil
	reg.Town.PlazaInlay = &c.TownInlay{Asset: "missing-optional.png", Source: [4]int{16, 16, 16, 16}}
	if err := checkContentArt(reg, dir); err != nil {
		t.Fatal("optional town tile missing from legacy pack:", err)
	}
	reg.Town.PlazaInlay.Asset = "dock.png"
	if err := checkContentArt(reg, dir); err != nil {
		t.Fatal("valid town inlay crop:", err)
	}
	reg.Town.PlazaInlay.Source = [4]int{40, 16, 16, 16}
	if err := checkContentArt(reg, dir); err == nil || !strings.Contains(err.Error(), "town.plaza_inlay") {
		t.Fatal("out-of-bounds town tile accepted:", err)
	}
	reg.Town.PlazaInlay = nil
	reg.Objects.Sprites = []c.SpriteSpec{{ID: "sign", Path: "dock.png", Source: [4]int{0, 0, 16, 16}}}
	reg.Town.Frames = []c.TownFrame{{Sprite: "sign", IfAsset: "other.png", Source: [4]int{47, 79, 16, 32}}}
	if err := checkContentArt(reg, dir); err != nil {
		t.Fatal("a different sheet must ignore vanilla town crops", err)
	}
	reg.Town.Frames[0].IfAsset = "dock.png"
	if err := checkContentArt(reg, dir); err == nil || !strings.Contains(err.Error(), "town.frames.sign") {
		t.Fatal("an out-of-bounds town sprite crop was accepted", err)
	}
	reg.Town.Frames[0].Source = [4]int{0, 16, 16, 32}
	if err := checkContentArt(reg, dir); err != nil {
		t.Fatal("valid scoped town sprite crop", err)
	}
	reg.Terrain.Dock.DeckRows[1] = [4]int{16, 0, 16, 16}
	if err := checkContentArt(reg, dir); err == nil || !strings.Contains(err.Error(), "opaque") {
		t.Fatal("invisible walkable deck accepted", err)
	}
}
