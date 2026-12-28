//go:build storagev2_integrated

package storagecodec_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/domain/storagecodec"
	"cozyfarm.local/golang/internal/mmo/persistcatalog"
	p "cozyfarm.local/golang/internal/mmo/persistv2"
	r "cozyfarm.local/golang/internal/world/river"
)

// This opt-in witness compiles a second test executable with a different
// embedded resource catalog. No runtime mutation of package globals; no
// persistent files or authored project map modifications.
func TestS3HiddenResourceRestart(t *testing.T) {
	if os.Getenv("COZYFARM_S3_RESOURCE_BUILD") != "1" {
		t.Skip("set COZYFARM_S3_RESOURCE_BUILD=1 to compile alternate embedded catalog")
	}
	path, e := filepath.Abs(filepath.Join("..", "..", "..", "world", "river", "resource-nodes.v1.json"))
	if e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	var doc struct {
		Version int                  `json:"version"`
		Nodes   []r.ResourceNodeSpec `json:"nodes"`
	}
	if e = json.Unmarshal(raw, &doc); e != nil {
		t.Fatal(e)
	}
	doc.Nodes = append(doc.Nodes, r.ResourceNodeSpec{ID: "qa.hidden.oak", Anchor: r.At(49, 81), MaterialKey: "material.stone", Hits: 2, Yield: 3, RespawnDays: 2})
	raw, e = json.Marshal(doc)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	replacement := filepath.Join(dir, "resource.json")
	if e = os.WriteFile(replacement, raw, 0600); e != nil {
		t.Fatal(e)
	}
	overlay, e := json.Marshal(map[string]any{"Replace": map[string]string{path: replacement}})
	if e != nil {
		t.Fatal(e)
	}
	overlayPath := filepath.Join(dir, "overlay.json")
	if e = os.WriteFile(overlayPath, overlay, 0600); e != nil {
		t.Fatal(e)
	}
	alternate := filepath.Join(dir, "alternate.test")
	cmd := exec.Command("go", "test", "-tags", "storagev2_integrated", "-overlay="+overlayPath, "-c", "-o", alternate, ".")
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("alternate build: %v\n%s", e, out)
	}
	current, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	for _, size := range []string{"16", "32"} {
		path := filepath.Join(dir, "fixture-"+size+".json")
		for _, c := range []struct{ exe, mode string }{{current, "write"}, {current, "same"}, {alternate, "changed"}, {alternate, "changed-write"}, {alternate, "changed-same"}} {
			cmd := exec.Command(c.exe, "-test.run=^TestS3HiddenResourceChild$", "-test.v")
			cmd.Env = append(os.Environ(), "COZYFARM_S3_RESOURCE_MODE="+c.mode, "COZYFARM_S3_RESOURCE_PATH="+path, "COZYFARM_S3_SIZE="+size)
			if out, e := cmd.CombinedOutput(); e != nil {
				t.Fatalf("%s/%s: %v\n%s", size, c.mode, e, out)
			} else {
				t.Logf("%s/%s: %s", size, c.mode, out)
			}
		}
	}
}
func TestS3HiddenResourceChild(t *testing.T) {
	mode := os.Getenv("COZYFARM_S3_RESOURCE_MODE")
	if mode == "" {
		t.Skip("child only")
	}
	present := false
	for _, n := range r.SurfaceResourceCatalog() {
		if n.ID == "qa.hidden.oak" {
			present = true
		}
	}
	if present != (mode == "changed" || mode == "changed-write" || mode == "changed-same") {
		t.Fatal("alternate embedded catalog did not load")
	}
	size := 16
	if os.Getenv("COZYFARM_S3_SIZE") == "32" {
		size = 32
	}
	codec, e := storagecodec.NewHybrid(size, p.EconomyCodec{}, p.ValidateUniqueJSON)
	if e != nil {
		t.Fatal(e)
	}
	id, e := persistcatalog.Capture()
	if e != nil {
		t.Fatal(e)
	}
	path := os.Getenv("COZYFARM_S3_RESOURCE_PATH")
	type resourceFixture struct {
		Projection p.Projection
		Canonical  []byte
		Identity   persistcatalog.Identity
		At         time.Time
	}
	if mode == "write" || mode == "changed-write" {
		at := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
		f, e := domain.NewFarm(context.Background(), at)
		if e != nil {
			t.Fatal(e)
		}
		s, e := domain.Decode(f)
		if e != nil {
			t.Fatal(e)
		}
		// The authored node is hidden by the starter Oak. Remove the
		// actual object, then let the ordinary dawn restore the deposit.
		if _, ok := s.SurfaceResourceAt(r.At(49, 81)); ok {
			t.Fatal("unexpected visible node while Oak covers it")
		}
		found := false
		for i, o := range s.Objects {
			if o.Kind == r.Oak && o.Foot == r.At(49, 81) {
				found = s.Remove(i)
				break
			}
		}
		if !found {
			t.Fatal("failed to remove Oak")
		}
		f.Data = canonicalS3(t, s)
		for i := 0; i < 4; i++ {
			synced, err := domain.Sync(context.Background(), f, at.Add(48*time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			f = synced.Farm
			if synced.RemainingMinutes == 0 {
				break
			}
		}
		s, e = domain.Decode(f)
		if e != nil {
			t.Fatal(e)
		}
		if n, ok := s.SurfaceResourceAt(r.At(49, 81)); ok != present || ok && n.ID != "qa.hidden.oak" {
			t.Fatalf("unexpected opened node: %+v %v", n, ok)
		}
		proj, e := codec.Split(f.Data)
		if e != nil {
			t.Fatal(e)
		}
		if proj.MapDigest != id.PersistenceDigest {
			t.Fatal("wrong map identity", proj.MapDigest, id.PersistenceDigest)
		}
		raw, e := json.Marshal(resourceFixture{proj, canonicalS3(t, s), id, f.LastSimulatedAt})
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(path, raw, 0600); e != nil {
			t.Fatal(e)
		}
		return
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	var f resourceFixture
	if e = json.Unmarshal(raw, &f); e != nil {
		t.Fatal(e)
	}
	if id.RegistryDigest != f.Identity.RegistryDigest {
		t.Fatal("resource edit unexpectedly changed full registry")
	}
	got, e := codec.Join(f.Projection)
	if mode == "changed" {
		if id.PersistenceDigest == f.Identity.PersistenceDigest || f.Projection.MapDigest != f.Identity.PersistenceDigest || !errors.Is(e, storagecodec.ErrMapDigestMismatch) {
			t.Fatal("hidden resource catalog drift accepted")
		}
		return
	}
	if f.Projection.MapDigest != id.PersistenceDigest {
		t.Fatal("same catalog wrong map identity")
	}
	if e != nil {
		t.Fatal(e)
	}
	s, e := domain.Decode(domain.Farm{SchemaVersion: 12, LastSimulatedAt: f.At, Data: got})
	if e != nil || !bytes.Equal(canonicalS3(t, s), f.Canonical) {
		t.Fatalf("same catalog round trip failed: %v", e)
	}
}
