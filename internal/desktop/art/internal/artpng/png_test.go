package artpng

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func encoded(t *testing.T, im image.Image) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
}
func TestDecodeRejectsInvalidAssets(t *testing.T) {
	valid := func() *image.NRGBA {
		im := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		im.SetNRGBA(3, 4, color.NRGBA{R: 255, A: 255})
		return im
	}
	check := func(im image.Image, count int, ok bool) {
		t.Helper()
		b, h := encoded(t, im)
		got, err := Decode(b, count, h)
		if (err == nil) != ok {
			t.Fatalf("decode %#v: %v", im.Bounds(), err)
		}
		if ok && got == nil {
			t.Fatal("missing image")
		}
	}
	check(valid(), 1, true)
	im := valid()
	im.SetNRGBA(2, 3, color.NRGBA{R: 40, A: 100})
	check(im, 1, false)
	im = valid()
	im.SetNRGBA(0, 3, color.NRGBA{R: 40, A: 255})
	check(im, 1, false)
	check(image.NewNRGBA(image.Rect(0, 0, 16, 16)), 1, false)
	check(valid(), 2, false)
	b, h := encoded(t, valid())
	if _, err := Decode(b, 1, h+"x"); err == nil {
		t.Fatal("bad hash accepted")
	}
	for _, n := range []int{0, 6} {
		if _, err := Decode(b, n, h); err == nil {
			t.Fatal("bad count accepted")
		}
	}
	// CellView translates atlas coordinates without copying mutable pixel buffers.
	atlas := image.NewNRGBA(image.Rect(0, 0, 80, 16))
	atlas.SetNRGBA(33, 3, color.NRGBA{R: 111, A: 255})
	v := CellView(atlas, 2)
	r, _, _, a := v.At(1, 3).RGBA()
	if r != 111*257 || a != 65535 {
		t.Fatal("bad atlas offset")
	}
	if _, _, _, a = v.At(16, 3).RGBA(); a != 0 {
		t.Fatal("out of bounds")
	}
}
