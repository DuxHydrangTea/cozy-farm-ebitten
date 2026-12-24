package main

import (
	c "cozyfarm.local/golang/content/river"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestYardSheetRejectsOversizedStandInBeforeLaunch(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "yard.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, image.NewRGBA(image.Rect(0, 0, 48, 80))); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	reg := &c.Registry{Terrain: c.TerrainSpec{Shore: c.BankSpec{Atlas: c.BankAtlas{Asset: "yard.png", Width: 48, Height: 80}}}}
	if err = checkContentArt(reg, dir); err != nil {
		t.Fatal("legacy pack without animals", err)
	}
	reg.TownAnimals = &c.TownAnimals{Looks: []c.YardLook{{ID: "hen", Asset: "yard.png", Sheet: [2]int{48, 80}}}}
	if err = checkContentArt(reg, dir); err != nil {
		t.Fatal("native match", err)
	}
	reg.TownAnimals.Looks[0].Sheet = [2]int{32, 64} // fits inside the PNG, but this is not that sheet
	if err = checkContentArt(reg, dir); err == nil || !strings.Contains(err.Error(), "town.animal.hen") {
		t.Fatal("unexpected whole-sheet dimensions accepted or unidentified", err)
	}
}
