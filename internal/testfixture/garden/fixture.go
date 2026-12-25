// Package garden provides a synthetic registry service marker for domain
// testing. No authored map, new art or P5-C geometry is shipped here.
package garden

import (
	"bytes"
	rc "cozyfarm.local/golang/content/river"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func Activate(t testing.TB) {
	t.Helper()
	old := rc.Active()
	_, f, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("source directory")
	}
	src := filepath.Join(filepath.Dir(f), "..", "..", "..", "content", "river")
	dst := t.TempDir()
	for _, name := range []string{"objects.v1.json", "trees.v1.json", "terrain.v1.json", "town.v1.json", "town-life.v1.json", "town-animals.v1.json", "interior.v1.json"} {
		b, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		if name == "town.v1.json" {
			before := []byte(`"id":"garden-booth"`)
			if bytes.Count(b, before) != 1 {
				t.Fatal("fixture marker missing")
			}
			b = bytes.Replace(b, before, []byte(`"id":"community_garden_board"`), 1)
		}
		if err = os.WriteFile(filepath.Join(dst, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	pack, err := rc.LoadDir(dst)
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
