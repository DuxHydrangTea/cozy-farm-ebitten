package desktop

import (
	"encoding/json"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverTileGridLinesUseExactNativeCells(t *testing.T) {
	tests := []struct{ cam, want int }{{0, 0}, {1, 31}, {31, 1}, {32, 0}, {33, 31}, {1450, 22}, {4753, 15}, {-1, 1}}
	if r.Tile != 16 || riverGridStep != 32 {
		t.Fatal("native tile/grid scale changed")
	}
	for _, tt := range tests {
		got := riverGridFirstLine(tt.cam)
		if got != tt.want {
			t.Fatalf("camera %d: got %d want %d", tt.cam, got, tt.want)
		}
		for i := 0; i < 7; i++ {
			if (got+i*riverGridStep+tt.cam)%riverGridStep != 0 {
				t.Fatal("grid drifts off a true tile boundary")
			}
		}
	}
}

func TestRiverTileGridIsOptionalAndDoesNotChangeFarm(t *testing.T) {
	g := farmCheckGame()
	if g.riverTileGridVisible() {
		t.Fatal("grid on by default")
	}
	before, err := json.Marshal(g.s)
	if err != nil {
		t.Fatal(err)
	}
	g.toggleRiverTileGrid()
	if !g.riverTileGridVisible() {
		t.Fatal("explicit debug toggle didn't show grid")
	}
	g.mapOpen = true
	if g.riverTileGridVisible() {
		t.Fatal("grid spills into paused map")
	}
	g.mapOpen = false
	if !g.riverTileGridVisible() {
		t.Fatal("grid toggle lost after modal")
	}
	g.toggleRiverTileGrid()
	after, err := json.Marshal(g.s)
	if err != nil || string(before) != string(after) || g.riverTileGridVisible() {
		t.Fatal("display toggle touched persisted state")
	}
	if err := g.prepareRiverTileGrid(true); err != nil {
		t.Fatal(err)
	}
	if get := riverTileGridLabel(g.aim); !strings.Contains(get, "Hàng 56, cột 170") || !strings.Contains(get, "cầu") {
		t.Fatal("badge did not report the exact aimed terrain cell", get)
	}
}
