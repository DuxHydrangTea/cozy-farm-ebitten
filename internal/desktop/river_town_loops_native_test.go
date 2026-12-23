package desktop

import (
	"bytes"
	c "cozyfarm.local/golang/content/river"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalTownMotionHasDifferentCompleteNativeFrames(t *testing.T) {
	reg, err := c.Bundled()
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(filepath.Join("..", "..", "assets"))
	if os.IsNotExist(err) {
		t.Skip("native art not installed")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	count := 0
	for _, p := range reg.Town.Art {
		a := p.Loop
		if a == nil {
			continue
		}
		count++
		phases := map[[32]byte]bool{}
		for i := 0; i < a.Frames; i++ {
			n := townSourceRegion(root, a.Asset, a.Frame(i))
			if n == nil {
				t.Fatalf("%s missing frame %d", p.ID, i)
			}
			if bytes.Equal(n.Pix, make([]byte, len(n.Pix))) {
				t.Fatal(p.ID, "empty frame", i)
			}
			phases[sha256.Sum256(n.Pix)] = true
		}
		if len(phases) < 2 {
			t.Fatal(p.ID, "all published frames visually identical")
		}
	}
	if count < 2 {
		t.Fatal("expected both animated fountain and street pennants in the shipped art pack")
	}
}
