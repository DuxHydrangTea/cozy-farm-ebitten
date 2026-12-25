package desktop

import "testing"

// Exercise the common selector, not the leaf handlers: merging these three
// feature branches must leave every capture scene discoverable and usable.
func TestRiverP1SharedQADispatch(t *testing.T) {
	for _, scene := range []string{
		"surface-mining-ready", "surface-mining-hit", "surface-mining-depleted", "surface-mining-full", "surface-mining-respawn", "surface-mining-polish-rapid", "surface-mining-polish-reduced", "surface-mining-polish-pin-f8", "surface-mining-polish-pin-f8-reduced",
		"timed-workshop-idle", "timed-workshop-preview", "timed-workshop-running", "timed-workshop-ready", "timed-workshop-full", "timed-workshop-collected", "timed-workshop-juice-ready", "timed-workshop-queue-preview", "timed-workshop-queue-running", "timed-workshop-queue-second",
		"resident-orders-missing", "resident-orders-ready", "resident-orders-pinned", "resident-orders-confirm", "resident-orders-delivered", "resident-orders-polish-press", "resident-orders-polish-early", "resident-orders-polish-mid", "resident-orders-polish-wallet",
	} {
		t.Run(scene, func(t *testing.T) {
			g := farmCheckGame()
			if err := g.prepareRiverFarmQAScene(scene); err != nil {
				t.Fatal(err)
			}
			if g.path != "" {
				t.Fatal("QA selector touched save path")
			}
		})
	}
}
