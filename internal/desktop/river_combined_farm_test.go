package desktop

import (
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverCombinedFarmNativeInputAndGuardedRecovery(t *testing.T) {
	g := &riverGame{s: r.New(), moving: -1, tool: r.Sow}
	if err := qaRunRiverCombinedFarm(g, filepath.Join(t.TempDir(), "recovery.json"), "farm-combined-crop"); err != nil {
		t.Fatal(err)
	}
	if err := g.s.Validate(); err != nil {
		t.Fatal(err)
	}
}
