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

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/domain/storagecodec"
	"cozyfarm.local/golang/internal/mmo/persistcatalog"
	p "cozyfarm.local/golang/internal/mmo/persistv2"
	r "cozyfarm.local/golang/internal/world/river"
)

type fixture struct {
	Projection     p.Projection
	Canonical      []byte
	RegistryDigest string
	At             time.Time
}

func canonicalS3(t *testing.T, s *r.State) []byte {
	t.Helper()
	b, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func runS3Helper(t *testing.T, mode, dir, path string) {
	t.Helper()
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(exe, "-test.run=^TestS3StorageRestartChild$", "-test.v")
	cmd.Env = append(os.Environ(), "COZYFARM_S3_RESTART="+mode, "COZYFARM_S3_REGISTRY="+dir, "COZYFARM_S3_FIXTURE="+path)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("%s: %v\n%s", mode, e, out)
	} else {
		t.Logf("%s: %s", mode, out)
	}
}
func TestS3StorageRestart(t *testing.T) {
	for _, size := range []int{16, 32} {
		t.Run(map[int]string{16: "16", 32: "32"}[size], func(t *testing.T) {
			t.Setenv("COZYFARM_S3_SIZE", map[int]string{16: "16", 32: "32"}[size])
			makePack := func(change string) string {
				dir := t.TempDir()
				for _, name := range []string{"objects.v1.json", "trees.v1.json", "terrain.v1.json", "town.v1.json", "town-life.v1.json", "town-animals.v1.json", "interior.v1.json"} {
					raw, e := os.ReadFile(filepath.Join("..", "..", "..", "..", "content", "river", name))
					if e != nil {
						t.Fatal(e)
					}
					if name == "objects.v1.json" && change == "art" {
						var v map[string]any
						if e = json.Unmarshal(raw, &v); e != nil {
							t.Fatal(e)
						}
						o := v["objects"].([]any)[0].(map[string]any)
						o["name"] = "Nhà QA art-only"
						o["draw_shift"] = []int{2, 0}
						raw, e = json.Marshal(v)
						if e != nil {
							t.Fatal(e)
						}
					}
					if name == "town.v1.json" && change == "town" {
						var v map[string]any
						if e = json.Unmarshal(raw, &v); e != nil {
							t.Fatal(e)
						}
						v["name"] = "Phố QA tên mới"
						raw, e = json.Marshal(v)
						if e != nil {
							t.Fatal(e)
						}
					}
					if name == "terrain.v1.json" && change == "geometry" {
						var v map[string]any
						if e = json.Unmarshal(raw, &v); e != nil {
							t.Fatal(e)
						}
						v["player_sole"].(map[string]any)["left"] = -4
						raw, e = json.Marshal(v)
						if e != nil {
							t.Fatal(e)
						}
					}
					if name == "trees.v1.json" && change == "base" {
						var v map[string]any
						if e = json.Unmarshal(raw, &v); e != nil {
							t.Fatal(e)
						}
						s := v["scattering"].(map[string]any)
						s["cycle_every"] = s["cycle_every"].(float64) + 1
						raw, e = json.Marshal(v)
						if e != nil {
							t.Fatal(e)
						}
					}
					if e = os.WriteFile(filepath.Join(dir, name), raw, 0600); e != nil {
						t.Fatal(e)
					}
				}
				return dir
			}
			path := filepath.Join(t.TempDir(), "fixture.json")
			runS3Helper(t, "write", makePack(""), path)
			runS3Helper(t, "same", makePack(""), path)
			runS3Helper(t, "art", makePack("art"), path)
			runS3Helper(t, "town", makePack("town"), path)
			runS3Helper(t, "base", makePack("base"), path)
			runS3Helper(t, "geometry", makePack("geometry"), path)
		})
	}
}
func TestS3StorageRestartChild(t *testing.T) {
	mode := os.Getenv("COZYFARM_S3_RESTART")
	if mode == "" {
		t.Skip("subprocess-only witness")
	}
	reg, e := c.LoadDir(os.Getenv("COZYFARM_S3_REGISTRY"))
	if e != nil {
		t.Fatal(e)
	}
	if e = r.UseContent(reg); e != nil {
		t.Fatal(e)
	}
	size := 16
	if os.Getenv("COZYFARM_S3_SIZE") == "32" {
		size = 32
	}
	codec, e := storagecodec.NewHybrid(size, p.EconomyCodec{}, p.ValidateUniqueJSON)
	if e != nil {
		t.Fatal(e)
	}
	identity, e := persistcatalog.Capture()
	if e != nil {
		t.Fatal(e)
	}
	path := os.Getenv("COZYFARM_S3_FIXTURE")
	if mode == "write" {
		at := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
		f, e := domain.NewFarm(context.Background(), at)
		if e != nil {
			t.Fatal(e)
		}
		// Native wheat sow produces override; remove another starter plot
		// and native remove swaps last object into its predecessor slot.
		f, _, e = domain.Execute(context.Background(), f, at, domain.Command{Type: "sow", Payload: json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)})
		if e != nil {
			t.Fatal(e)
		}
		s, e := domain.Decode(f)
		if e != nil {
			t.Fatal(e)
		}
		delete(s.Fields, r.At(60, 95).ID())
		last := len(s.Objects) - 1
		removed := false
		for i := 3; i < last; i++ {
			if s.Objects[i].Kind.Natural() && s.Remove(i) {
				removed = true
				break
			}
		}
		if !removed || len(s.Objects) != last {
			t.Fatal("fixture failed native swap-last")
		}
		f.Data = canonicalS3(t, s)
		if _, e = domain.Decode(f); e != nil {
			t.Fatal(e)
		}
		proj, e := codec.Split(f.Data)
		if e != nil {
			t.Fatal(e)
		}
		if proj.MapDigest != identity.PersistenceDigest {
			t.Fatal("wrong stored map identity", proj.MapDigest, identity.PersistenceDigest)
		}
		if len(proj.Chunks) < 1 || len(proj.Entities) < 3 {
			t.Fatal("missing overrides")
		}
		raw, e := json.Marshal(fixture{proj, f.Data, reg.Digest(), at})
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
	var f fixture
	if e = json.Unmarshal(raw, &f); e != nil {
		t.Fatal(e)
	}
	if (reg.Digest() == f.RegistryDigest) != (mode == "same") {
		t.Fatal("invalid registry edit control")
	}
	got, e := codec.Join(f.Projection)
	if mode == "base" || mode == "geometry" {
		if !errors.Is(e, storagecodec.ErrMapDigestMismatch) || f.Projection.MapDigest == identity.PersistenceDigest {
			t.Fatalf("wrong incompatible map result %v", e)
		}
		return
	}
	if f.Projection.MapDigest != identity.PersistenceDigest {
		t.Fatal("compatible pack changed stored identity")
	}
	if e != nil {
		t.Fatal("compatible restart failed:", e)
	}
	s, e := domain.Decode(domain.Farm{SchemaVersion: 12, LastSimulatedAt: f.At, Data: got})
	if e != nil {
		t.Fatal(e)
	}
	if !bytes.Equal(canonicalS3(t, s), f.Canonical) {
		t.Fatal("canonical V12 changed after restart")
	}
}
