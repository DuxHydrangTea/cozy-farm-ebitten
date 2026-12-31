package diagnostics

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestReport(t *testing.T) {
	dir := t.TempDir()
	e := NewExporter(dir)
	r := Report{Schema: Schema, At: time.Now(), Reason: "periodic", Tick: 1, Events: []Event{{Sequence: 1, Tick: 1}}}
	if !e.Try(r) {
		t.Fatal("enqueue")
	}
	r.Reason = "panic"
	r.Stack = Frames()
	if err := e.Finish(r); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"latest.json", "crash.json"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		var decoded Report
		if json.Unmarshal(b, &decoded) != nil || decoded.Validate() != nil || strings.Contains(string(b), "Users") {
			t.Fatal(string(b))
		}
	}
	r.Schema = "bad"
	if r.Validate() == nil {
		t.Fatal("schema")
	}
	r.Schema = Schema
	r.Events[0].Tick = 2
	if r.Validate() == nil {
		t.Fatal("tick")
	}
}

func BenchmarkE27(b *testing.B) {
	r := Report{Schema: Schema, At: time.Now(), Reason: "periodic", Events: make([]Event, 128)}
	for i := range r.Events {
		r.Events[i] = Event{Sequence: uint64(i + 1), Name: StateChanged.String(), Before: "idle", After: "move"}
	}
	for b.Loop() {
		json.Marshal(r)
	}
}
