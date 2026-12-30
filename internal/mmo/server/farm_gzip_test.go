package server

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func denseGzipFixture(t testing.TB, f domain.Farm) domain.Farm {
	t.Helper()
	s, err := domain.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	for row := 0; row < r.Rows && len(s.Fields) < 5624; row++ {
		for col := 0; col < r.Cols && len(s.Fields) < 5624; col++ {
			p := r.At(row, col)
			if !s.CanCultivate(p) {
				continue
			}
			s.Fields[p.ID()] = r.Plot{Moist: 60, Growth: .5, Planted: true, Crop: r.CropWheat}
		}
	}
	if len(s.Fields) != 5624 {
		t.Fatalf("dense plots %d", len(s.Fields))
	}
	if err := s.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	f.Data, err = json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := domain.Decode(f); err != nil {
		t.Fatal(err)
	}
	return f
}

func gzipFarmRequest(h http.Handler, coding, proof, bearer string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, protocol.RouteFarm, nil)
	if coding != "" {
		req.Header.Set("Accept-Encoding", coding)
	}
	if proof != "" {
		req.Header.Set(protocol.FarmViewHeader, proof)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func unzipFarmResponse(t *testing.T, w *httptest.ResponseRecorder) []byte {
	t.Helper()
	z, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	b, err := io.ReadAll(io.LimitReader(z, protocol.MaxSnapshotBytes+1<<20+1))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFarmSnapshotGzipNegotiationAndProjection(t *testing.T) {
	_, a, f := fixture()
	snapshot := denseGzipFixture(t, projectionFixture(t, true))
	h := NewHandler(a, &projectionBackend{fakeFarm: f, snapshot: snapshot})
	plain := gzipFarmRequest(h, "", "", testToken)
	if plain.Code != 200 || plain.Body.Len() < farmGzipThreshold || plain.Header().Get("Content-Encoding") != "" {
		t.Fatal("bad baseline")
	}
	for _, tc := range []struct {
		coding   string
		compress bool
	}{{"gzip", true}, {"br, GZIP; q=0.5", true}, {"gzip;q=1.000", true}, {"gzip;q=0", false}, {"gzip;q=0.000", false}, {"gzip;q=1.01", false}, {"gzip;q=NaN", false}, {"gzip;q=.5", false}, {"gzip;q=1,gzip;q=0", false}, {"*", false}, {"br", false}} {
		w := gzipFarmRequest(h, tc.coding, "", testToken)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("Vary"), "Accept-Encoding") {
			t.Fatal(tc.coding, w.Code)
		}
		if (w.Header().Get("Content-Encoding") == "gzip") != tc.compress {
			t.Fatal("encoding", tc.coding)
		}
		if tc.compress {
			encoded := w.Body.Len()
			if b := unzipFarmResponse(t, w); !bytes.Equal(b, plain.Body.Bytes()) {
				t.Fatal("projection changed or redaction leaked", tc.coding)
			}
			if encoded >= plain.Body.Len() {
				t.Fatal("larger payload")
			}
			t.Logf("synthetic 5624-field full response %d -> %d bytes", plain.Body.Len(), encoded)
		} else if !bytes.Equal(w.Body.Bytes(), plain.Body.Bytes()) {
			t.Fatal("identity changed")
		}
	}
	if bad := gzipFarmRequest(h, "gzip", "", ""); bad.Code != 401 || bad.Header().Get("Content-Encoding") != "" {
		t.Fatal("compressed unrelated/unauthenticated reply")
	}
}

func TestConditionalFarmGzipFullOnly(t *testing.T) {
	h, _, repo, _, raw := conditionalHTTPFixture(t)
	f := denseGzipFixture(t, domain.Farm{SchemaVersion: raw.SchemaVersion, LastSimulatedAt: raw.LastSimulatedAt, Data: raw.Data})
	raw.Data = f.Data
	repo.farms[raw.FarmID] = raw
	plain := gzipFarmRequest(h, "", "", testToken)
	first := gzipFarmRequest(h, "gzip", protocol.FarmViewInit, testToken)
	token := first.Header().Get(protocol.FarmViewHeader)
	if first.Code != 200 || first.Header().Get("Content-Encoding") != "gzip" || !protocol.ValidFarmViewToken(token) || !bytes.Equal(unzipFarmResponse(t, first), plain.Body.Bytes()) {
		t.Fatal("conditional full compressed response mismatch")
	}
	same := gzipFarmRequest(h, "gzip", token, testToken)
	var unchanged protocol.FarmUnchangedResponse
	if same.Code != 200 || same.Header().Get("Content-Encoding") != "" || json.Unmarshal(same.Body.Bytes(), &unchanged) != nil || !unchanged.Unchanged {
		t.Fatal("small unchanged response touched")
	}
}

func BenchmarkFarmSnapshotGzip(b *testing.B) {
	snapshot := denseGzipFixture(b, projectionFixture(b, false))
	data := protocol.FarmResponse{FarmID: "farm-a", SchemaVersion: snapshot.SchemaVersion, Revision: 1, ServerTime: snapshot.LastSimulatedAt, LastSimulatedAt: snapshot.LastSimulatedAt, Snapshot: json.RawMessage(snapshot.Data)}
	for _, coding := range []string{"identity", "gzip"} {
		b.Run(coding, func(b *testing.B) {
			req := httptest.NewRequest("GET", protocol.RouteFarm, nil)
			req.Header.Set("Accept-Encoding", coding)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				w := httptest.NewRecorder()
				writeFarmSnapshot(w, req, data)
				b.ReportMetric(float64(w.Body.Len()), "wireB/op")
			}
		})
	}
}
