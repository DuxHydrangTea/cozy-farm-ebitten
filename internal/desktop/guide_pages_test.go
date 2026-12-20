package desktop

import (
	"bytes"
	"cozyfarm.local/golang/internal/farm"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font/gofont/goregular"
	"testing"
)

func TestM10LargeGuideBoundedPageAndOpenAgain(t *testing.T) {
	g := testDesktop()
	g.w = 840
	f, e := text.NewGoTextFaceSource(bytes.NewReader(goregular.TTF))
	if e != nil {
		t.Fatal(e)
	}
	g.font = f
	g.state.Day = farm.LastDay
	g.state.Clock = 416
	g.state.Inv[farm.Fertilizer] = 1
	g.state.Inv[farm.Wheat] = 1
	g.state.Animals[0] = farm.Animal{Kind: farm.Chicken}
	g.state.Plots[0] = farm.Plot{Crop: farm.CropWheat, Growth: 1}
	before := g.state
	key := func(i input) {
		t.Helper()
		i.slot = -1
		if e := g.step(i); e != nil {
			t.Fatal(e)
		}
	}
	key(input{readUI: referenceKeys{vietnamese: true}})
	key(input{})
	key(input{readUI: referenceKeys{tabNext: true}})
	part, pages := g.refChunk()
	if !g.reader.large || pages < 2 {
		t.Fatal("fixture must exercise large reading across a physical page", pages, g.refLines())
	}
	key(input{roll: 1, mx: 1, my: 1})
	if *part != 0 {
		t.Fatal("wheel outside reader moved page")
	}
	r := g.refFrame()
	key(input{roll: 1, mx: r.x + 13, my: r.y + 166})
	if *part != 1 {
		t.Fatal("wheel inside did not move page")
	}
	key(input{bagEnd: true})
	key(input{down: true})
	if *part != pages-1 {
		t.Fatal("page escaped range")
	}
	key(input{bagHome: true})
	if *part != 0 {
		t.Fatal("Home")
	}
	key(input{bagPageNext: true})
	if *part != 1 {
		t.Fatal("PageDown")
	}
	key(input{bagRight: true})
	if *part != 0 || !g.reader.large {
		t.Fatal("Chapter must reset chunk but preserve chosen size")
	}
	key(input{back: true})
	key(input{readUI: referenceKeys{vietnamese: true}})
	if !g.reader.large || g.reader.chapter != 1 || g.state != before {
		t.Fatal("reopen lost reading settings or touched farm")
	}
}
