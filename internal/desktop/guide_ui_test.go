package desktop

import (
	"bytes"
	"testing"

	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/guide"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"
)

func TestM10VietnameseGuideWorldAndPauseReturn(t *testing.T) {
	g := testDesktop()
	before := g.state
	key := func(i input) {
		t.Helper()
		i.slot = -1
		if err := g.step(i); err != nil {
			t.Fatal(err)
		}
	}
	key(input{readUI: referenceKeys{vietnamese: true}})
	if g.menu != help || g.reader.mode != viReference || g.reader.chapter != 0 {
		t.Fatal("V did not open original VI guide")
	}
	key(input{})
	key(input{bagRight: true, readUI: referenceKeys{vietnamese: false}, ok: true})
	if g.reader.chapter != 1 || g.state != before {
		t.Fatal("chapter change must not action")
	}
	key(input{readUI: referenceKeys{padNext: true}, roll: 1})
	if !g.reader.large || g.reader.chunk != 0 || g.reader.chapter != 1 {
		t.Fatal("RB should change text size but not chapter or page")
	}
	key(input{readUI: referenceKeys{vietnamese: true}})
	if g.menu != playing || g.state != before {
		t.Fatal("V must return without ticking world")
	}
	g.vi = true
	key(input{pause: true})
	key(input{down: true})
	key(input{ok: true})
	if g.menu != help || g.reader.mode != viReference || g.reader.origin != paused {
		t.Fatal("Vietnamese Pause Guide must open all three original chapters")
	}
	key(input{})
	key(input{bagRight: true})
	key(input{back: true})
	if g.menu != paused || g.pauseUI.row != 1 || g.state != before {
		t.Fatal("Escape should restore actual Pause row without mutating farm")
	}
}
func TestM10GuideMouseWorldAndResizePointer(t *testing.T) {
	g := testDesktop()
	before := g.state
	click := func(b box, down bool) {
		t.Helper()
		if err := g.step(input{slot: -1, mx: b.x + b.w/2, my: b.y + b.h/2, click: down, release: !down, mouseHold: down}); err != nil {
			t.Fatal(err)
		}
	}
	b := g.refWorldBox()
	click(b, true)
	if g.menu != playing {
		t.Fatal("press acted before matching release")
	}
	click(b, false)
	if g.menu != help || g.reader.mode != fieldReference {
		t.Fatal("visible guide opening chip did not route")
	}
	g.step(input{slot: -1})
	g.reader.painted = true
	k := g.refBox(refGuide)
	click(k, true)
	g.referenceClear()
	click(k, false)
	if g.reader.mode != fieldReference {
		t.Fatal("stale pointer after resize")
	}
	g.reader.painted = true
	click(k, true)
	click(k, false)
	g.step(input{slot: -1})
	if g.reader.mode != viReference || !g.reader.nested {
		t.Fatal("Guide subpage not opened")
	}
	g.reader.painted = true
	k = g.refBox(refScale)
	click(k, true)
	click(k, false)
	if !g.reader.large {
		t.Fatal("large toggle not visibly clickable")
	}
	g.reader.painted = true
	click(g.refBox(refClose), true)
	click(g.refBox(refClose), false)
	if g.menu != help || g.reader.mode != fieldReference {
		t.Fatal("parent sPane not restored")
	}
	if g.state != before {
		t.Fatal("mouse path should not advance farm")
	}
}
func TestM10ControlsContextConflictsAndFiveGuideWidths(t *testing.T) {
	g := testDesktop()
	font, e := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if e != nil {
		t.Fatal(e)
	}
	g.font = font
	before := g.state
	g.step(input{slot: -1, readUI: referenceKeys{controls: true}, back: true})
	if g.menu != help || g.reader.mode != controlsReference {
		t.Fatal("RB+B must open Controls, not ordinary B")
	}
	g.step(input{slot: -1})
	g.step(input{slot: -1, readUI: referenceKeys{padNext: true}})
	if g.reader.category != 1 {
		t.Fatal("RB next controls tab")
	}
	g.step(input{slot: -1, down: true})
	if g.reader.controlChunk != 1 {
		t.Fatal("controls second page unreachable")
	}
	g.step(input{slot: -1, readUI: referenceKeys{tabPrev: true}, ok: true})
	if g.reader.category != 0 || g.reader.controlChunk != 0 || g.state != before {
		t.Fatal("category change reset pages and preserved state")
	}
	for _, w := range []int{840, 900, 960, 1067, 1440} {
		g.w = w
		g.state.Day = farm.LastDay
		g.reader.mode = viReference
		for tab := 0; tab < int(guide.ChapterCount); tab++ {
			g.reader.chapter = tab
			for _, big := range []bool{false, true} {
				g.reader.large = big
				v := g.refLines()
				limit := float64(g.refFrame().w - 73)
				if big {
					limit -= 58
				}
				if v.Clipped || len(v.Rows) == 0 {
					t.Fatalf("missing rows %dx600, tab %d, large %t: %+v", w, tab, big, v)
				}
				for _, line := range v.Rows {
					if g.refMeasure(line, g.refFont()) > limit+.001 {
						t.Fatalf("row overflows: %q", line)
					}
				}
			}
		}
		b := g.refFrame()
		for _, id := range []int{refScale, refClose, refTab, refTab + 2, refMore} {
			r := g.refBox(id)
			if !b.contains(r.x, r.y) || !b.contains(r.x+r.w-1, r.y+r.h-1) {
				t.Fatalf("bad %v box at %d", id, w)
			}
		}
	}
	g.reader.mode = controlsReference
	g.enter(bagPanel)
	if g.referenceEntry(input{readUI: referenceKeys{controls: true}, find: true}) {
		t.Fatal("F could steal Bag Finder")
	}
	g.enter(chest)
	if g.referenceEntry(input{readUI: referenceKeys{vietnamese: true}, sourceToggle: true}) {
		t.Fatal("V could steal chest source filter")
	}
}
