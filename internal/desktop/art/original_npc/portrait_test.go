package originalnpc

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"
)

func TestApprovedPortraits(t *testing.T) {
	if err := Validate(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Dimensions [2]int
		SHA256     map[string]string
	}
	if err = json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m.Dimensions != [2]int{64, 64} || len(m.SHA256) != 24 {
		t.Fatal("wrong source manifest dimensions/count")
	}
	seen := map[string]bool{}
	for _, id := range residents {
		for _, expr := range expressions {
			name := id + "_" + expr + ".png"
			b, err := art.ReadFile("portraits/" + name)
			if err != nil {
				t.Fatal(err)
			}
			h := fmt.Sprintf("%x", sha256.Sum256(b))
			if h != m.SHA256[name] || h != expectedPortraitSHA[name] || seen[h] {
				t.Fatal("portrait hash mismatch or duplicate", name)
			}
			seen[h] = true
			im := Load(id, expr)
			if im == nil || im.Bounds() != image.Rect(0, 0, 64, 64) || im != Load(id, expr) {
				t.Fatal("missing cached valid portrait", id, expr)
			}
			if _, ok := im.(interface{ Set(int, int, color.Color) }); ok {
				t.Fatal("mutable pixels exposed")
			}
		}
	}
	if Load("../unknown", "neutral") != nil || Load("lien", "unknown") != nil {
		t.Fatal("invalid key accepted")
	}
}
func encodePortrait(t *testing.T, im image.Image) ([]byte, string) {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	return b.Bytes(), fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))
}
func TestDecodePortraitFailsClosed(t *testing.T) {
	valid := func(n int) *image.NRGBA {
		im := image.NewNRGBA(image.Rect(0, 0, n, n))
		im.SetNRGBA(10, 10, color.NRGBA{R: 255, A: 255})
		return im
	}
	test := func(im image.Image, success bool) {
		t.Helper()
		b, h := encodePortrait(t, im)
		_, err := decodePortraitPNG(b, h)
		if (err == nil) != success {
			t.Fatal("unexpected portrait validation", err)
		}
	}
	test(valid(64), true)
	test(valid(32), false) // old V2 size intentionally rejected
	im := valid(64)
	im.SetNRGBA(20, 20, color.NRGBA{R: 25, A: 128})
	test(im, false)
	im = valid(64)
	im.SetNRGBA(0, 12, color.NRGBA{R: 25, A: 255})
	test(im, false)
	test(image.NewNRGBA(image.Rect(0, 0, 64, 64)), false)
	b, h := encodePortrait(t, valid(64))
	if _, err := decodePortraitPNG(b, h+"bad"); err == nil {
		t.Fatal("invalid checksum accepted")
	}
}
