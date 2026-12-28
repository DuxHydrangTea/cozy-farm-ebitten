package persistcatalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestV12Catalog(t *testing.T) {
	if err := CheckV12Catalog(); err != nil {
		t.Fatal(err)
	}
	n := 0
	for id := -100; id <= 300; id++ {
		if ValidV12ItemID(id) != r.FarmItem(id).Valid() {
			t.Fatalf("set mismatch %d", id)
		}
		if ValidV12ItemID(id) {
			n++
		}
	}
	if n != 75 || !ValidV12ItemID(0) {
		t.Fatal(n)
	}
	for _, id := range []int{-1, 28, 29, 30, 31, 60, 61, 62, 63, 83, 256} {
		if ValidV12ItemID(id) {
			t.Fatal("accepted hole", id)
		}
	}
}

// makeRegistry loads genuine source definitions, with a parsed (not
// whitespace-only) presentation or gameplay edit. No assets are needed.
func makeRegistry(t *testing.T, edit string) *c.Registry {
	t.Helper()
	dir := t.TempDir()
	for _, n := range []string{"objects.v1.json", "trees.v1.json", "terrain.v1.json", "town.v1.json", "town-life.v1.json", "town-animals.v1.json", "interior.v1.json"} {
		raw, e := os.ReadFile(filepath.Join("..", "..", "..", "content", "river", n))
		if e != nil {
			t.Fatal(e)
		}
		if n == "objects.v1.json" && edit == "art" {
			var doc map[string]any
			if e = json.Unmarshal(raw, &doc); e != nil {
				t.Fatal(e)
			}
			// A genuine parsed display-label/registration-only change, not
			// a gameplay type/slot/position change.
			o := doc["objects"].([]any)[0].(map[string]any)
			o["name"] = "Nhà thử nghiệm hình ảnh"
			o["draw_shift"] = []int{2, 0}
			raw, e = json.Marshal(doc)
			if e != nil {
				t.Fatal(e)
			}
		}
		if n == "town.v1.json" && edit == "town" {
			var doc map[string]any
			if e = json.Unmarshal(raw, &doc); e != nil {
				t.Fatal(e)
			}
			doc["name"] = "Phố thử nghiệm tên hiển thị"
			raw, e = json.Marshal(doc)
			if e != nil {
				t.Fatal(e)
			}
		}
		if n == "terrain.v1.json" && edit == "geometry" {
			var doc map[string]any
			if e = json.Unmarshal(raw, &doc); e != nil {
				t.Fatal(e)
			}
			doc["player_sole"].(map[string]any)["left"] = -4
			raw, e = json.Marshal(doc)
			if e != nil {
				t.Fatal(e)
			}
		}
		if n == "trees.v1.json" && edit == "base" {
			var doc map[string]any
			if e = json.Unmarshal(raw, &doc); e != nil {
				t.Fatal(e)
			}
			s := doc["scattering"].(map[string]any)
			s["cycle_every"] = s["cycle_every"].(float64) + 1
			raw, e = json.Marshal(doc)
			if e != nil {
				t.Fatal(e)
			}
		}
		if e = os.WriteFile(filepath.Join(dir, n), raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
	reg, e := c.LoadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	return reg
}
func baselineStateDigest(t *testing.T) string {
	t.Helper()
	s := r.New()
	b, e := json.Marshal(struct {
		Fields  map[int]r.Plot
		Objects []r.Object
	}{s.Fields, s.Objects})
	if e != nil {
		t.Fatal(e)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestPersistenceIdentityCompatibility(t *testing.T) {
	original := c.Active()
	t.Cleanup(func() {
		if e := r.UseContent(original); e != nil {
			t.Fatal(e)
		}
	})
	a, e := Capture()
	if e != nil {
		t.Fatal(e)
	}
	if a.PersistenceDigest != "8e9e6af9e789988a28cbe6ed2b30534ed9eaafebefe69d81c1a22155d462a7bf" {
		t.Fatalf("V12 bundled baseline changed: pin old map and migrate before changing the golden: %s", a.PersistenceDigest)
	}
	a2, e := Capture()
	if e != nil || a2 != a {
		t.Fatal("nondeterministic baseline", e)
	}
	base := baselineStateDigest(t)
	if e = r.UseContent(makeRegistry(t, "art")); e != nil {
		t.Fatal(e)
	}
	b, e := Capture()
	if e != nil {
		t.Fatal(e)
	}
	if a.RegistryDigest == b.RegistryDigest || base != baselineStateDigest(t) || !b.Compatible(a.MapID, a.BaselineVersion, a.PersistenceDigest) {
		t.Fatalf("art-only update invalidates compatible base: A=%+v B=%+v", a, b)
	}
	if e = r.UseContent(makeRegistry(t, "town")); e != nil {
		t.Fatal(e)
	}
	town, e := Capture()
	if e != nil {
		t.Fatal(e)
	}
	if a.RegistryDigest == town.RegistryDigest || base != baselineStateDigest(t) || !town.Compatible(a.MapID, a.BaselineVersion, a.PersistenceDigest) {
		t.Fatal("town presentation invalidates private base")
	}
	for _, change := range []string{"geometry", "base"} {
		t.Run(change, func(t *testing.T) {
			if e := r.UseContent(makeRegistry(t, change)); e != nil {
				t.Fatal(e)
			}
			b, e := Capture()
			if e != nil {
				t.Fatal(e)
			}
			if a.RegistryDigest == b.RegistryDigest || b.Compatible(a.MapID, a.BaselineVersion, a.PersistenceDigest) {
				t.Fatalf("accepted changed map %+v", b)
			}
			if change == "base" && base == baselineStateDigest(t) {
				t.Fatal("negative control did not change base fields/objects")
			}
		})
	}
	if a.Compatible("wrong", a.BaselineVersion, a.PersistenceDigest) || a.Compatible(a.MapID, a.BaselineVersion+1, a.PersistenceDigest) || a.Compatible(a.MapID, a.BaselineVersion, "") {
		t.Fatal("invalid metadata accepted")
	}
	t.Logf("map=%s baseline=%d persistence=%s registry=%s", a.MapID, a.BaselineVersion, a.PersistenceDigest, a.RegistryDigest)
}

func TestFrozenShortcutsRejectBuildabilityDrift(t *testing.T) {
	original := append([]r.Kind(nil), r.Buildable...)
	t.Cleanup(func() { r.Buildable = original })
	for _, kind := range []r.Kind{r.Shed, r.Barn, r.Hive} {
		r.Buildable = nil
		for _, v := range original {
			if v != kind {
				r.Buildable = append(r.Buildable, v)
			}
		}
		if err := CheckV12Catalog(); err == nil {
			t.Fatalf("accepted removed shortcut %v", kind)
		}
	}
	r.Buildable = append(append([]r.Kind(nil), original...), r.Path)
	if err := CheckV12Catalog(); err == nil {
		t.Fatal("accepted previously nonbuildable shortcut")
	}
}

func TestSurfaceCatalogDetached(t *testing.T) {
	a := r.SurfaceResourceCatalog()
	if len(a) == 0 {
		t.Fatal("empty resource catalog")
	}
	for i, node := range a {
		if node.ID == "" || node.Hits < 1 || node.Quantity < 1 || node.RespawnDays < 1 || node.Ground.Empty() || i > 0 && a[i-1].ID >= node.ID {
			t.Fatalf("invalid resource identity %+v", node)
		}
	}
	original := a[0]
	a[0].ID = "changed"
	if r.SurfaceResourceCatalog()[0] != original {
		t.Fatal("caller changed catalog")
	}
}
