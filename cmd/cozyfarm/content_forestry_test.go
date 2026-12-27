package main

import (
	"errors"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	c "cozyfarm.local/golang/content/river"
)

func TestForestryStageContentAndArtPreflight(t *testing.T) {
	want := []c.SpriteSpec{
		{ID: "forestry.oak.small", Path: "Trees/Small_Oak_Tree.png", Source: [4]int{42, 32, 12, 20}},
		{ID: "forestry.oak.mid", Path: "Trees/Medium_Oak_Tree.png", Source: [4]int{37, 3, 23, 34}},
		{ID: "forestry.birch.small", Path: "Trees/Small_Birch_Tree.png", Source: [4]int{41, 31, 14, 22}},
		{ID: "forestry.birch.mid", Path: "Trees/Medium_Birch_Tree.png", Source: [4]int{40, 0, 15, 37}},
		{ID: "forestry.spruce.small", Path: "Trees/Small_Spruce_Tree.png", Source: [4]int{42, 33, 12, 19}},
		{ID: "forestry.spruce.mid", Path: "Trees/Medium_Spruce_Tree.png", Source: [4]int{40, 0, 17, 37}},
	}
	bundled, err := c.Bundled()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]c.SpriteSpec{}
	for _, sp := range bundled.Objects.Sprites {
		if strings.HasPrefix(sp.ID, "forestry.") {
			got[sp.ID] = sp
		}
	}
	if len(got) != len(want) {
		t.Fatalf("got %d forestry sprite entries, want %d", len(got), len(want))
	}

	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "Trees"), 0700); err != nil {
		t.Fatal(err)
	}
	writePNG := func(name string, w, h int) {
		t.Helper()
		f, err := os.Create(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		encodeErr := png.Encode(f, image.NewRGBA(image.Rect(0, 0, w, h)))
		if closeErr := f.Close(); encodeErr != nil || closeErr != nil {
			t.Fatal(errors.Join(encodeErr, closeErr))
		}
	}
	reg := &c.Registry{Terrain: c.TerrainSpec{Shore: c.BankSpec{
		Atlas: c.BankAtlas{Asset: "shore.png", Width: 16, Height: 16},
	}}}
	writePNG("shore.png", 16, 16)
	for _, sp := range want {
		if g := got[sp.ID]; g != sp {
			t.Fatalf("sprite %q got %+v, want %+v", sp.ID, g, sp)
		}
		src := sp.Source
		writePNG(sp.Path, src[0]+src[2], src[1]+src[3])
		reg.Objects.Sprites = append(reg.Objects.Sprites, got[sp.ID])
	}

	if err := checkLaunchContentArt(reg, dir); err != nil {
		t.Fatal(err)
	}
	if err := checkContentArt(reg, dir); err != nil {
		t.Fatal(err)
	}
	last := want[len(want)-1]
	if err := os.Remove(filepath.Join(dir, filepath.FromSlash(last.Path))); err != nil {
		t.Fatal(err)
	}
	if err := checkLaunchContentArt(reg, dir); !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), last.Path) {
		t.Fatalf("missing tree art should identify the exact PNG: %v", err)
	}
	src := last.Source
	writePNG(last.Path, src[0]+src[2]-1, src[1]+src[3])
	if err := checkContentArt(reg, dir); err == nil || !strings.Contains(err.Error(), last.ID) || !strings.Contains(err.Error(), last.Path) {
		t.Fatalf("out-of-bounds sprite should identify the ID and PNG: %v", err)
	}
}
