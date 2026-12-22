package desktop

import (
	"image"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverGateUsesNativeExistingEndCapsOnBothAxes(t *testing.T) {
	tests := []struct {
		mask uint8
		want image.Point
	}{
		{0, image.Pt(16, 0)},
		{railEast | railWest, image.Pt(16, 0)},
		{railNorth | railSouth, image.Pt(0, 32)},
		{railNorth, image.Pt(0, 32)},
		{railSouth, image.Pt(0, 0)},
		{railWest, image.Pt(48, 0)},
		{railEast | railSouth, image.Pt(16, 0)},
		{railEast | railNorth | railSouth, image.Pt(0, 32)},
	}
	for _, tt := range tests {
		i := riverGateTile(tt.mask)
		if got := image.Pt(i%4*r.Tile, i/4*r.Tile); got != tt.want {
			t.Errorf("mask %04b used atlas origin %v, want %v", tt.mask, got, tt.want)
		}
	}
}
func TestRiverGateArtDemoRetainsBothPassagesAndFenceCollision(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverGateArt(); err != nil {
		t.Fatal(err)
	}
	if err := g.s.Validate(); err != nil {
		t.Fatal(err)
	}
}
