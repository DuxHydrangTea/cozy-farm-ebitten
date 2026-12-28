package server

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

const projectionSecret uint64 = 18446744073709550001

func projectionFixture(t testing.TB, fishing bool) domain.Farm {
	t.Helper()
	f, err := domain.NewFarm(context.Background(), time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if !fishing {
		return f
	}
	s, err := domain.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	s.Fishing = &r.FishingSave{Version: 1, Seed: projectionSecret, Progress: r.FishingProgress{Rod: true, CastSerial: 17}}
	if err = s.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	f.Data, err = json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = domain.Decode(f); err != nil {
		t.Fatal(err)
	}
	return f
}

type projectionBackend struct {
	*fakeFarm
	snapshot domain.Farm
}

func (f *projectionBackend) Read(_ context.Context, p Principal) (protocol.FarmResponse, error) {
	return protocol.FarmResponse{FarmID: p.FarmID, Revision: 4, SchemaVersion: f.snapshot.SchemaVersion, ServerTime: f.snapshot.LastSimulatedAt, LastSimulatedAt: f.snapshot.LastSimulatedAt, Snapshot: json.RawMessage(f.snapshot.Data)}, nil
}
func TestFishingProjectionActualV12HTTP(t *testing.T) {
	_, auth, farm := fixture()
	f := projectionFixture(t, true)
	raw := bytes.Clone(f.Data)
	b := &projectionBackend{fakeFarm: farm, snapshot: f}
	h := NewHandler(auth, b)
	w := call(h, "GET", protocol.RouteFarm, "", testToken)
	if w.Code != 200 {
		t.Fatal("valid projection rejected", w.Code)
	}
	if strings.Contains(w.Body.String(), "18446744073709550001") {
		t.Fatal("private seed leaked")
	}
	var res protocol.FarmResponse
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	expected := bytes.Replace(raw, []byte(`"seed":18446744073709550001`), []byte(`"seed":1`), 1)
	if !bytes.Equal(res.Snapshot, expected) {
		t.Fatal("changed non-fishing fields")
	}
	// The native client uses this exact State decode + ValidateLoaded path.
	var s r.State
	if err := json.Unmarshal(res.Snapshot, &s); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateLoaded(); err != nil {
		t.Fatal("read-only projection invalid", err)
	}
	if s.Fishing == nil || s.Fishing.Seed != 1 || s.Fishing.Progress.CastSerial != 17 || !s.UnitEconomyActive() {
		t.Fatal("rod/serial/marker")
	}
	if !res.LastSimulatedAt.Equal(time.Unix(s.Realtime.AppliedUnix, 0).UTC()) {
		t.Fatal("cursor changed")
	}
	if !bytes.Equal(raw, f.Data) || !bytes.Equal(raw, b.snapshot.Data) {
		t.Fatal("durable bytes modified")
	}
	w2 := call(h, "GET", protocol.RouteFarm, "", testToken)
	if !bytes.Equal(w.Body.Bytes(), w2.Body.Bytes()) {
		t.Fatal("projection nondeterministic")
	}
	original, err := domain.Decode(f)
	if err != nil || original.Fishing.Seed != projectionSecret {
		t.Fatal("server seed lost", err)
	}
}
func TestFishingProjectionAbsentAndUnrelatedFields(t *testing.T) {
	f := projectionFixture(t, false)
	out, ok := projectFarmSnapshot(f.Data)
	if !ok || !bytes.Equal(out, f.Data) {
		t.Fatal("absent fishing changed")
	}
	out[0] = 'x'
	if f.Data[0] != '{' {
		t.Fatal("projection aliases storage")
	}
	// Replace the sensitive slot only; unrelated top-level and nested names
	// and quoted structural characters must arrive unchanged.
	raw := []byte(` { "Seed": 99, "other": {"fishing":{"seed":1234},"x":"brace } ] \" quote"}, "fishing": {"progress":{"rod":true},"seed":1234,"version":1} } `)
	want := bytes.Replace(raw, []byte(`"seed":1234,"version"`), []byte(`"seed":1,"version"`), 1)
	got, ok := projectFarmSnapshot(raw)
	if !ok || !bytes.Equal(got, want) {
		t.Fatal("unrelated fields changed")
	}
}
func TestFishingProjectionRejectsAmbiguousOrMalformed(t *testing.T) {
	_, auth, farm := fixture()
	valid := `{"version":1,"seed":18446744073709550001,"progress":{"rod":true}}`
	for _, raw := range []string{
		`{"fishing":null}`, `{"fishing":[]}`, `{"fishing":"18446744073709550001"}`, `{"fishing":{}}`,
		`{"fishing":{"version":1,"progress":{}}}`,
		`{"fishing":{"version":1,"seed":0,"progress":{}}}`,
		`{"fishing":{"version":1,"seed":null,"progress":{}}}`,
		`{"fishing":{"version":1,"seed":"18446744073709550001","progress":{}}}`,
		`{"fishing":{"version":1,"seed":18446744073709551616,"progress":{}}}`,
		`{"fishing":{"version":1,"seed":-1,"progress":{}}}`,
		`{"fishing":{"version":1,"seed":1e2,"progress":{}}}`,
		`{"fishing":{"version":1,"seed":1.0,"progress":{}}}`,
		`{"fishing":{"version":1,"seed":1,"Seed":18446744073709550001,"progress":{}}}`,
		`{"fishing":{"version":1,"seed":1,"\u0073eed":18446744073709550001,"progress":{}}}`,
		`{"fishing":{"version":1,"seed":1,"seed":18446744073709550001,"progress":{}}}`,
		`{"fishing":{"version":1,"seed":18446744073709550001,"progress":null}}`,
		`{"fishing":{"version":1,"seed":18446744073709550001,"progress":{},"extra":1}}`,
		`{"Fishing":` + valid + `}`, `{"fishing":` + valid + `,"Fishing":` + valid + `}`,
		`{"fishing":` + valid + `,"fish\u0069ng":` + valid + `}`, `{"fishing":` + valid + `}{}`,
		`{"fishing":` + valid + `, "x":1, "x":2}`, `[` + valid + `]`, `{"fishing":`,
	} {
		if got, ok := projectFarmSnapshot([]byte(raw)); ok || got != nil {
			t.Fatal("ambiguous projection accepted")
		}
		h := NewHandler(auth, &projectionBackend{fakeFarm: farm, snapshot: domain.Farm{SchemaVersion: 12, Data: []byte(raw)}})
		w := call(h, "GET", protocol.RouteFarm, "", testToken)
		if w.Code != 500 || strings.Contains(w.Body.String(), "18446744073709550001") {
			t.Fatal("malformed request exposed data/status", w.Code)
		}
	}
	oversize := bytes.Repeat([]byte{' '}, protocol.MaxSnapshotBytes+1)
	if got, ok := projectFarmSnapshot(oversize); ok || got != nil {
		t.Fatal("oversize accepted")
	}
	invalidUTF8 := []byte{'{', '"', 0xff, '"', ':', '1', '}'}
	if _, ok := projectFarmSnapshot(invalidUTF8); ok {
		t.Fatal("invalid UTF8 accepted")
	}
}

func BenchmarkFarmFishingProjection(b *testing.B) {
	for _, c := range []struct {
		name string
		raw  []byte
	}{
		{"fresh", projectionFixture(b, false).Data},
		{"rod", projectionFixture(b, true).Data},
	} {
		b.Run(c.name+"/old_validObject", func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(c.raw)))
			for i := 0; i < b.N; i++ {
				if !validObject(c.raw, protocol.MaxSnapshotBytes) {
					b.Fatal("bad fixture")
				}
			}
		})
		b.Run(c.name+"/project", func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(c.raw)))
			for i := 0; i < b.N; i++ {
				if _, ok := projectFarmSnapshot(c.raw); !ok {
					b.Fatal("bad fixture")
				}
			}
		})
	}
}
