package storagecodec

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	content "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/persistcatalog"
	r "cozyfarm.local/golang/internal/world/river"
)

// Candidate identity change is deliberately fail-closed for the pilot digest.
// The legacy V1 storage layout remains separate; never rewrite existing marker
// rows or interpret old sparse overrides merely because new art is compatible.
func TestPersistenceDigestPilotAndRuntimeGuard(t *testing.T) {
	orig := content.Active()
	t.Cleanup(func() {
		if e := r.UseContent(orig); e != nil {
			t.Fatal(e)
		}
	})
	for _, size := range []int{16, 32} {
		c := codec(t, size)
		f := starter(t)
		aux, p := split(t, c, f)
		id, e := persistcatalog.Capture()
		if e != nil || p.Meta.BaseDigest != id.PersistenceDigest {
			t.Fatal("wrong persistence digest", e)
		}
		terrain := make([]byte, r.Size)
		for i := range terrain {
			terrain[i] = byte(r.Land(r.From(i)))
		}
		raw, e := json.Marshal(struct {
			Map, Content string
			Fields       map[int]r.Plot
			Objects      map[int]r.Object
			Terrain      []byte
		}{MapID, orig.Digest(), c.fields, c.objects, terrain})
		if e != nil {
			t.Fatal(e)
		}
		sum := sha256.Sum256(raw)
		pilot := hex.EncodeToString(sum[:])
		if pilot == p.Meta.BaseDigest {
			t.Fatal("pilot and persisted identity unexpectedly equal")
		}
		bad := p
		bad.Meta.BaseDigest = pilot
		if _, e = c.Compose(aux, bad); !errors.Is(e, ErrMapDigestMismatch) || !errors.Is(e, ErrProjection) {
			t.Fatalf("wrong pilot digest error %v", e)
		}
		// Test an actual parsed art-only update during a running codec: the
		// persistence fingerprint stays compatible, but the old codec must fail.
		dir := t.TempDir()
		for _, name := range []string{"objects.v1.json", "trees.v1.json", "terrain.v1.json", "town.v1.json", "town-life.v1.json", "town-animals.v1.json", "interior.v1.json"} {
			raw, e := os.ReadFile(filepath.Join("..", "..", "..", "..", "content", "river", name))
			if e != nil {
				t.Fatal(e)
			}
			if name == "objects.v1.json" {
				var doc map[string]any
				if e = json.Unmarshal(raw, &doc); e != nil {
					t.Fatal(e)
				}
				o := doc["objects"].([]any)[0].(map[string]any)
				o["name"] = "QA art-only runtime"
				o["draw_shift"] = []int{2, 0}
				raw, e = json.Marshal(doc)
				if e != nil {
					t.Fatal(e)
				}
			}
			if e = os.WriteFile(filepath.Join(dir, name), raw, 0600); e != nil {
				t.Fatal(e)
			}
		}
		reg, e := content.LoadDir(dir)
		if e != nil {
			t.Fatal(e)
		}
		if e = r.UseContent(reg); e != nil {
			t.Fatal(e)
		}
		if reg.Digest() == orig.Digest() {
			t.Fatal("registry drift negative failed")
		}
		nextID, e := persistcatalog.Capture()
		if e != nil || nextID.PersistenceDigest != id.PersistenceDigest {
			t.Fatal("art-only persistence drift", e)
		}
		if _, e = c.Compose(aux, p); !errors.Is(e, ErrProjection) || errors.Is(e, ErrMapDigestMismatch) {
			t.Fatalf("old codec in-process registry guard %v", e)
		}
		if _, e = c.Project(load(t, f)); !errors.Is(e, ErrProjection) {
			t.Fatal("old codec projected after registry activation", e)
		}
		next := codec(t, size)
		if next.BaseDigest() != c.BaseDigest() {
			t.Fatal("new compatible codec identity changed")
		}
		if _, e = next.Compose(aux, p); e != nil {
			t.Fatal("fresh compatible codec failed", e)
		}
		if e = r.UseContent(orig); e != nil {
			t.Fatal(e)
		}
	}
}
