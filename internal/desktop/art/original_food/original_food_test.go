package originalfood

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"testing"
	"testing/fstest"
)

func TestApprovedFoodArt(t *testing.T) {
	want := map[string]string{
		"bread_loaf":       "b1acc8e3cc5e0ba67f87d9e3e748cd2456982ba3fda51d9a094bf18bf2c3b333",
		"salad_bowl":       "369cc10170ba05a2cd2bdd0b6c57bca6fe2b1c67cd93a2a67e24035efb1ef82e",
		"cooked_fish_dish": "fa7e1b8b96cd53f2a5d5640456a252a411c806b34149e5130ffa0829cdbb2d2d",
		"fruit_tart":       "4919b8914a778f2a08ac5ffc11ea9ecb2a36ad896f02ea30a67ee225bf955200",
		"flour_sack":       "e37d15233973ffdd0471c0a104662a57203b4c58880b346be89ab5b68d5ec5c1",
		"honey_jar":        "c996f29a92b0cd30c4a032e26d3c74980abbc5f71ce3cfc4911cff0167ac3ea0",
	}
	if len(want) != len(Names()) {
		t.Fatal("approved key count changed")
	}
	if err := Validate(); err != nil {
		t.Fatal(err)
	}
	for _, name := range Names() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, err := assets.ReadFile(name + ".png")
			if err != nil {
				t.Fatal(err)
			}
			h := sha256.Sum256(b)
			if hex.EncodeToString(h[:]) != want[name] {
				t.Fatalf("unapproved bytes for %s", name)
			}
			im, err := Load(name)
			if err != nil {
				t.Fatal(err)
			}
			again, err := Load(name)
			if err != nil || im != again {
				t.Fatalf("cache changed")
			}
			if im.Bounds() != image.Rect(0, 0, 16, 16) {
				t.Fatalf("wrong size")
			}
			if _, ok := im.(interface{ Set(int, int, color.Color) }); ok {
				t.Fatalf("mutable buffer exposed")
			}
		})
	}
	if im, err := Load("../bread_loaf"); err == nil || im != nil {
		t.Fatal("invalid key accepted")
	}
	namesCopy := Names()
	namesCopy[0] = "changed"
	if Names()[0] != "bread_loaf" {
		t.Fatal("global names mutated")
	}
}

func TestRejectInvalidArt(t *testing.T) {
	clean := func() fstest.MapFS {
		m := fstest.MapFS{}
		for _, name := range Names() {
			b, err := assets.ReadFile(name + ".png")
			if err != nil {
				t.Fatal(err)
			}
			m[name+".png"] = &fstest.MapFile{Data: b}
		}
		return m
	}
	encode := func(im image.Image) []byte {
		var b bytes.Buffer
		if err := png.Encode(&b, im); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	cases := []struct {
		name  string
		alter func(fstest.MapFS)
	}{
		{"missing", func(m fstest.MapFS) { delete(m, "fruit_tart.png") }},
		{"extra", func(m fstest.MapFS) { m["external.png"] = m["fruit_tart.png"] }},
		{"wrong format", func(m fstest.MapFS) { m["fruit_tart.png"] = &fstest.MapFile{Data: []byte("not PNG")} }},
		{"wrong dimensions", func(m fstest.MapFS) {
			im := image.NewNRGBA(image.Rect(0, 0, 2, 2))
			m["fruit_tart.png"] = &fstest.MapFile{Data: encode(im)}
		}},
		{"partial alpha", func(m fstest.MapFS) {
			im := image.NewNRGBA(image.Rect(0, 0, 16, 16))
			im.SetNRGBA(7, 7, color.NRGBA{255, 0, 0, 31})
			m["fruit_tart.png"] = &fstest.MapFile{Data: encode(im)}
		}},
		{"opaque edge", func(m fstest.MapFS) {
			im := image.NewNRGBA(image.Rect(0, 0, 16, 16))
			im.SetNRGBA(0, 0, color.NRGBA{255, 0, 0, 255})
			m["fruit_tart.png"] = &fstest.MapFile{Data: encode(im)}
		}},
		{"empty", func(m fstest.MapFS) {
			im := image.NewNRGBA(image.Rect(0, 0, 16, 16))
			m["fruit_tart.png"] = &fstest.MapFile{Data: encode(im)}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := clean()
			c.alter(m)
			if _, err := decodeAll(m); err == nil {
				t.Fatal("invalid art accepted")
			}
		})
	}
}
