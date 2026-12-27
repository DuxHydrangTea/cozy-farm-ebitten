package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/mmo/perf"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestDevelopmentDiagnosticsAreAggregateOnlyAndOptIn(t *testing.T) {
	db := &sql.DB{} // aggregate stats require no PostgreSQL connection
	d := newDevDiagnostics(db)
	const secret = "fixture-secret-never-in-report"
	base := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		finish := perf.Start(r.Context(), perf.AuthSessionLookup)
		finish()
		w.Header().Set("X-Example", "unchanged")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(secret))
	})
	wrapped := d.wrap(base)
	for _, path := range []string{protocol.RouteRegister, protocol.RouteLogin, protocol.RouteMe, protocol.RouteFarm, protocol.RouteFarm, protocol.RouteFarmCommands, "/" + secret} {
		req := httptest.NewRequest(http.MethodPost, path+"?fixture="+secret, strings.NewReader(secret))
		req.Header.Set("Authorization", "Bearer "+secret)
		rec := httptest.NewRecorder()
		wrapped.ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted || rec.Header().Get("X-Example") != "unchanged" || rec.Body.String() != secret {
			t.Fatal("diagnostic altered HTTP result")
		}
	}
	var b bytes.Buffer
	if err := d.report(&b, db); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), secret) {
		t.Fatal("private request data leaked into aggregate")
	}
	var report diagnosticReport
	if err := json.Unmarshal(b.Bytes(), &report); err != nil || report.Version != 1 || report.GOMAXPROCS < 1 {
		t.Fatal("invalid diagnostic report", err)
	}
	for i, want := range []uint64{2, 1, 2, 1} {
		g := report.Groups[i]
		if g.Scope != diagnosticNames[i] || g.Aggregate.Stages[perf.HTTPHandler].Count != want || g.Aggregate.Stages[perf.AuthSessionLookup].Count != want {
			t.Fatal("wrong fixed route grouping", g.Scope, want)
		}
	}
	var disabled *devDiagnostics
	rec := httptest.NewRecorder()
	disabled.wrap(base).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, protocol.RouteFarm, nil))
	if rec.Code != http.StatusAccepted || rec.Body.String() != secret {
		t.Fatal("disabled diagnostic altered response")
	}
}
