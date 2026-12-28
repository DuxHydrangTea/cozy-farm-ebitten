package desktop

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

// Test the embedded original sprite atlas independently of renderer startup.
// Disjoint, binary-alpha subimages and pixel-sized corners are required.
func TestMocLaAtlasAndSliceGeometry(t *testing.T) {
	im, err := png.Decode(bytes.NewReader(mocLaPNG))
	if err != nil {
		t.Fatal(err)
	}
	if im.Bounds().Size() != (image.Point{X: 360, Y: 252}) {
		t.Fatal(im.Bounds())
	}
	var used []image.Rectangle
	for name, s := range mocLaSpecs {
		t.Run(name, func(t *testing.T) {
			base := image.Rect(s.X, s.Y, s.X+s.W, s.Y+s.H)
			if !base.In(im.Bounds()) || s.Slice <= 0 || s.Slice*2 >= s.W || s.Slice*2 >= s.H {
				t.Fatal(base, s)
			}
			for _, r := range used {
				if base.Overlaps(r) {
					t.Fatal("atlas overlap", base, r)
				}
			}
			used = append(used, base)
			transparent, opaque := 0, 0
			for y := base.Min.Y; y < base.Max.Y; y++ {
				for x := base.Min.X; x < base.Max.X; x++ {
					_, _, _, a := im.At(x, y).RGBA()
					switch a {
					case 0:
						transparent++
					case 65535:
						opaque++
					default:
						t.Fatal("nonbinary alpha", x, y, a)
					}
				}
			}
			if opaque == 0 {
				t.Fatal("empty sprite", transparent)
			}
			sr := mocLaSourceRects(s)
			for _, b := range []box{{13, 7, 840, 548}, {21, 19, 310, 60}, {4, 5, 58, 42}, {9, 11, s.Slice*2 + 1, s.Slice*2 + 1}} {
				dr := mocLaDestinationRects(s, b)
				area := 0
				scale := 2
				if b.w <= s.Slice*4 || b.h <= s.Slice*4 {
					scale = 1
				}
				for i, r := range dr {
					area += r.Dx() * r.Dy()
					if !r.In(image.Rect(b.x, b.y, b.x+b.w, b.y+b.h)) {
						t.Fatal("slice outside hitbox", r, b)
					}
					for _, prior := range dr[:i] {
						if r.Overlaps(prior) {
							t.Fatal("overlap", r, prior)
						}
					}
					if i == 0 || i == 2 || i == 6 || i == 8 {
						if r.Dx() != sr[i].Dx()*scale || r.Dy() != sr[i].Dy()*scale {
							t.Fatal("corner changed shape", r, sr[i], scale)
						}
					}
				}
				if area != b.w*b.h {
					t.Fatal("hole", area, b)
				}
			}
		})
	}
}
