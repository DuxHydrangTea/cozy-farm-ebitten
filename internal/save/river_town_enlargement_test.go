package save

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
)

// testdata is a synthetic v2 file written, validated and reopened by
// b0ec1b3's actual compiled SaveRiverObserved/OpenRiverObserved. No user save.
func TestB0ec1b3TownReopenAfterExpansion(t *testing.T) {
	compressed, e := os.Open(filepath.Join("testdata", "town-b0ec1b3.json.gz"))
	if e != nil {
		t.Fatal(e)
	}
	defer compressed.Close()
	g, e := gzip.NewReader(compressed)
	if e != nil {
		t.Fatal(e)
	}
	defer g.Close()
	prior, e := io.ReadAll(g)
	if e != nil {
		t.Fatal(e)
	}
	var old r.State
	if e = json.Unmarshal(prior, &old); e != nil {
		t.Fatal(e)
	}
	if !old.InTown() || old.TownVisit.Content != "dd72137245f49b30698b0594f8298ea680733c8e05eaf6d633ae912335e76141" || old.Player.X != 392.25 || old.Player.Y != 170.5 {
		t.Fatal("wrong historical snapshot")
	}
	path := filepath.Join(t.TempDir(), "river.json")
	if e = os.WriteFile(path, prior, 0600); e != nil {
		t.Fatal(e)
	}
	live, rev, e := OpenRiverObserved(path)
	if e != nil {
		t.Fatal(e)
	}
	after, e := os.ReadFile(path)
	if e != nil || !bytes.Equal(after, prior) {
		t.Fatal("opening a save must not rewrite it")
	}
	arr := rc.Active().Town.Portal.TownArrival
	if live.Fits(old.Player) {
		if live.Player != old.Player {
			t.Fatal("still legal old feet moved")
		}
	} else if live.Player != r.At(arr[0], arr[1]).Center() {
		t.Fatalf("old feet %v now in new walls; did not recover at arrival: %v", old.Player, live.Player)
	}
	if !live.InTown() || live.Version != 2 || !live.Fits(live.Player) || live.TownVisit.FarmReturn != old.TownVisit.FarmReturn || live.TownVisit.Content != rc.Active().Digest() {
		t.Fatal("lost active zone, data registration or home entrance")
	}
	want := old
	want.Player = live.Player
	v := *old.TownVisit
	v.Content = live.TownVisit.Content
	want.TownVisit = &v
	a, _ := json.Marshal(live)
	b, _ := json.Marshal(&want)
	if !bytes.Equal(a, b) {
		t.Fatal("changed something besides rebound town registration/feet")
	}
	if e = SaveRiverObserved(path, live, &rev); e != nil {
		t.Fatal(e)
	}
	reloaded, _, e := OpenRiverObserved(path)
	if e != nil || reloaded.Player != live.Player || reloaded.TownVisit.Content != live.TownVisit.Content {
		t.Fatal("guarded save/reopen drift", e)
	}
	t.Logf("old %v -> %v; oldFeetStillPassable=%v", old.Player, live.Player, live.Fits(old.Player))
}
