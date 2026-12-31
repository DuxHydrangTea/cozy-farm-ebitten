package diagnostics

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func TestLogging(t *testing.T) {
	p := filepath.Join(t.TempDir(), "events.jsonl")
	l, err := OpenLog(p, 16, 256)
	if err != nil {
		t.Fatal(err)
	}
	l.Write(0, slog.LevelDebug, Fault, 0)
	for i := 1; i <= 10; i++ {
		l.Write(i, slog.LevelInfo, Started, 0)
	}
	l.Close()
	l.Close()
	if len(l.Recent(nil)) != 10 || l.Dropped()+l.Failures() != 0 {
		t.Fatal("history")
	}
	for _, f := range []string{p, p + ".1"} {
		b, err := os.ReadFile(f)
		for _, line := range bytes.Split(bytes.TrimSpace(b), []byte{10}) {
			if !json.Valid(line) {
				t.Fatal(string(line))
			}
		}
		if err != nil || len(b) > 256 || !bytes.Contains(b, []byte(Schema)) {
			t.Fatal(err, string(b))
		}
	}
	var off *Log
	off.Write(0, 0, 0, 0)
}

func BenchmarkE20(b *testing.B) {
	l := NewLog(128)
	b.Run("filtered", func(b *testing.B) {
		for b.Loop() {
			l.Write(1, slog.LevelDebug, Started, 0)
		}
	})
	b.Run("memory", func(b *testing.B) {
		for b.Loop() {
			l.Write(1, 0, Started, 0)
		}
	})
}
