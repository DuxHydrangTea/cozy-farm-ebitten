// Package garden supplies actual authored C geometry to A's regression suite.
package garden

import (
	rc "cozyfarm.local/golang/content/river"
	"testing"
)

func Activate(t testing.TB)        { t.Helper(); activate(t, true) }
func ActivateWithout(t testing.TB) { t.Helper(); activate(t, false) }
func activate(t testing.TB, enabled bool) {
	t.Helper()
	old := rc.Active()
	var pack *rc.Registry
	var err error
	if enabled {
		pack, err = rc.CommunityGardenQARegistry(old)
	} else {
		pack, err = rc.CommunityGardenLegacyQARegistry(old)
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = rc.Activate(pack); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := rc.Activate(old); err != nil {
			t.Error(err)
		}
	})
}

// Verified arrival-to-board center path. Tests walk each leg through State.Move.
var RouteFromArrival = [][2]int{{32, 24}, {20, 24}, {20, 26}, {13, 26}, {13, 37}, {12, 37}, {12, 36}, {4, 36}, {4, 44}, {4, 43}}
