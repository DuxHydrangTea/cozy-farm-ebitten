//go:build !js

package desktop

import (
	"testing"
	"time"
)

func TestMMOReplayIndependentClocks(t *testing.T) {
	run := func() [4][4]bool {
		var g mmoShell
		start := time.Unix(1000, 0)
		input, visual, retry := start, start, start
		g.clock = mmoClocks{func() time.Time { return input }, func() time.Time { return visual }, func() time.Time { return retry }}
		g.cadence.visual = mmoCadenceVisual{id: "ack", start: start}
		g.fishing.statusRetry = mmoFishingStatusRetry{failures: 1, deadline: start.Add(mmoFishStatusRetryWindow)}
		g.recovery.next = start.Add(time.Second)
		var frames [4][4]bool
		for i := range frames {
			switch i {
			case 1:
				visual = visual.Add(mmoSwingDuration)
			case 2:
				retry = retry.Add(mmoFishStatusRetryWindow)
			case 3:
				input = input.Add(time.Second)
				g.town.mode = "town"
			}
			frames[i] = [4]bool{g.cadenceVisualActive(), g.fishingRetryExpired(), g.recovery.ready(g.clock.input.now(), false), g.location() == locationTown}
		}
		return frames
	}
	want := [4][4]bool{{true, false, false, false}, {}, {false, true, false, false}, {false, true, true, true}}
	if a, b := run(), run(); a != want || a != b {
		t.Fatal(a, b)
	}
}
