package actors

import (
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"image/color"
	"testing"
)

func TestIdleFaceBoundsAndFrameClock(t *testing.T) {
	page := image.NewNRGBA(image.Rect(0, 0, 384, 192))
	if !idleFaceBounds(page, 6).Empty() {
		t.Fatal("empty clip")
	}
	for i := 0; i < 6; i++ {
		page.SetNRGBA(i*64+20+i, 11+i, color.NRGBA{R: 255, A: 255})
		page.SetNRGBA(i*64+40-i, 40, color.NRGBA{G: 255, A: 255})
	}
	want := image.Rect(20, 11, 41, 41)
	if got := idleFaceBounds(page, 6); got != want {
		t.Fatalf("alpha union %v want %v", got, want)
	}
	if !idleFaceBounds(page, 7).Empty() {
		t.Fatal("invalid count")
	}
	parent := e.NewImageFromImage(page)
	defer parent.Deallocate()
	clip := townClip{page: parent}
	for i := 0; i < 6; i++ {
		clip.idleUI = append(clip.idleUI, parent.SubImage(want.Add(image.Pt(i*64, 0))).(*e.Image))
	}
	cast := &TownCast{cur: map[string]map[string]townClip{"test": {"idle": clip}}}
	for i := 0; i < 6; i++ {
		if cast.IdleUIFrame("test", i*36) != clip.idleUI[i] || cast.IdleUIFrame("test", (i+1)*36-1) != clip.idleUI[i] {
			t.Fatal("frame duration", i)
		}
	}
	if cast.IdleUIFrame("test", 216) != clip.idleUI[0] || cast.IdleUIFrame("test", -1) != clip.idleUI[0] || cast.IdleUIFrame("missing", 0) != nil {
		t.Fatal("loop/fallback")
	}
}
