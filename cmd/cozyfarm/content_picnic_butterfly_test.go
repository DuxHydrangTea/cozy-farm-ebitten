package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	c "cozyfarm.local/golang/content/river"
)

func TestLaunchPicnicButterflyOptionalOnly(t *testing.T) {
	var yellow, pic c.TownArt
	for _, a := range c.Active().Town.Art {
		if a.ID == "town.garden-butterfly" {
			yellow = a
		}
		if a.ID == "town.picnic-butterfly" {
			pic = a
		}
	}
	if yellow.Loop == nil || yellow.Loop.OptionalCosmetic || pic.Loop == nil || !pic.Loop.OptionalCosmetic {
		t.Fatal("production modes")
	}
	for _, kind := range []string{"valid", "cyan-empty", "missing-required", "short-required", "truncated-optional"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			write := func(rel string, im image.Image) {
				t.Helper()
				p := filepath.Join(dir, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				f, err := os.Create(p)
				if err != nil {
					t.Fatal(err)
				}
				if err = png.Encode(f, im); err != nil {
					f.Close()
					t.Fatal(err)
				}
				if err = f.Close(); err != nil {
					t.Fatal(err)
				}
			}
			write("shore.png", image.NewNRGBA(image.Rect(0, 0, 16, 16)))
			p := pic
			h := 24
			if kind == "short-required" {
				h = 16
			}
			im := image.NewNRGBA(image.Rect(0, 0, 16, h))
			for y := 0; y < h; y++ {
				for x := 0; x < 16; x++ {
					if kind != "cyan-empty" || y >= 16 {
						im.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, A: 255})
					}
				}
			}
			if kind != "missing-required" {
				write(yellow.Asset, im)
			}
			if kind == "truncated-optional" {
				p.Asset = "qa/cyan.png"
				l := *p.Loop
				l.Asset = p.Asset
				p.Loop = &l
				write(p.Asset, im)
				if err := os.Truncate(filepath.Join(dir, filepath.FromSlash(p.Asset)), 40); err != nil {
					t.Fatal(err)
				}
			}
			reg := &c.Registry{Terrain: c.TerrainSpec{Shore: c.BankSpec{Atlas: c.BankAtlas{Asset: "shore.png", Width: 16, Height: 16}}}, Town: c.TownSpec{Art: []c.TownArt{yellow, p}}}
			launch := checkLaunchContentArt(reg, dir)
			author := checkContentArt(reg, dir)
			if kind == "missing-required" || kind == "short-required" {
				if launch == nil || !strings.Contains(launch.Error(), "town.garden-butterfly") {
					t.Fatal("legacy strictness", launch)
				}
				return
			}
			if launch != nil {
				t.Fatal("optional prevented launch", launch)
			}
			if kind == "valid" {
				if author != nil {
					t.Fatal(author)
				}
			} else if author == nil || !strings.Contains(author.Error(), "town.picnic-butterfly") {
				t.Fatal("strict author diagnosis", author)
			}
		})
	}
}
