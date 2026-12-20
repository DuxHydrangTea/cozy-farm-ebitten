package desktop

import (
	"reflect"
	"testing"
)

func TestReadPanelDirectionExactlyOneModifierEdge(t *testing.T) {
	for m := 0; m < 16; m++ {
		consume, page := readingPanelDirection(m&1 != 0, m&2 != 0, m&4 != 0, m&8 != 0)
		want := playing
		switch m {
		case 1:
			want = planning
		case 2:
			want = artisanPanel
		case 4:
			want = profilePanel
		}
		if consume != (m&7 != 0) || page != want {
			t.Fatalf("directions %04b: got %v %v", m, consume, page)
		}
		g := testDesktop()
		before := g.state
		if !consume {
			continue
		}
		i := input{readChord: true, openPantry: page == artisanPanel, openCalendar: page == planning, openProfile: page == profilePanel, slot: 7, dx: 1, interact: true}
		if e := g.step(i); e != nil || g.menu != page || !reflect.DeepEqual(before, g.state) {
			t.Fatalf("route %04b leaked input: %v %v", m, g.menu, e)
		}
	}
}
