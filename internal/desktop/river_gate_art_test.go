package desktop

import (
	"testing"
)

func TestRiverGateArtDemoRetainsBothPassagesAndFenceCollision(t *testing.T) {
	g := farmCheckGame()
	if err := g.prepareRiverGateArt(); err != nil {
		t.Fatal(err)
	}
	if err := g.s.Validate(); err != nil {
		t.Fatal(err)
	}
}
