package originalnpc

import (
	"image"
	"testing"
)

func TestApprovedPortraits(t *testing.T) {
	for _, id := range residents {
		for _, exp := range expressions {
			im := Load(id, exp)
			if im == nil || im.Bounds() != image.Rect(0, 0, 32, 32) {
				t.Fatal(id, exp)
			}
			opaque, transparent := 0, 0
			for y := 0; y < 32; y++ {
				for x := 0; x < 32; x++ {
					_, _, _, a := im.At(x, y).RGBA()
					switch a {
					case 0:
						transparent++
					case 65535:
						opaque++
					default:
						t.Fatal("unexpected partial alpha", id, exp)
					}
				}
			}
			if opaque == 0 || transparent == 0 {
				t.Fatal("blank or opaque background", id, exp)
			}
		}
	}
	if Load("../unknown", "neutral") != nil || Load("lien", "unknown") != nil {
		t.Fatal("invalid key accepted")
	}
}
