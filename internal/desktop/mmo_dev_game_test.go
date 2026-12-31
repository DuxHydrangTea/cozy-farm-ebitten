//go:build cozydev && !js

package desktop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	d "cozyfarm.local/golang/pkg/cozykit/diagnostics"
	"cozyfarm.local/golang/pkg/cozykit/ebitenkit/devtools"
	e "github.com/hajimehoshi/ebiten/v2"
)

func TestDevDashboard(t *testing.T) {
	var g mmoShell
	g.username = "redacted_user"
	g.password = "redacted_password"
	g.auth.AccessToken = "redacted_token"
	l := d.NewLog(8)
	dir := t.TempDir()
	a := devGame{mmoShell: &g, log: l, timeline: d.NewTimeline(8, l), exporter: d.NewExporter(dir)}
	a.controls.keys[e.KeyF8].pressed = true
	if a.keys() {
		t.Fatal("focus")
	}
	a.controls.focused = true
	if !a.keys() || !a.menu.Visible {
		t.Fatal("toggle")
	}
	if devKey(e.KeyF6) || !devKey(e.KeyF8) {
		t.Fatal("bindings")
	}
	a.current.Player = g.devPlayer()
	for range 8 {
		_ = devtools.Lines(a.menu, a.report("manual"))
		a.menu.Next()
	}
	func() {
		defer func() {
			if recover() != "redacted_panic" {
				t.Fatal("panic must propagate")
			}
		}()
		defer a.catch()
		panic("redacted_panic")
	}()
	b, err := os.ReadFile(filepath.Join(dir, "crash.json"))
	var r d.Report
	if err != nil || strings.Contains(string(b), "redacted_") || json.Unmarshal(b, &r) != nil || r.Validate() != nil || len(r.Stack) == 0 || r.Reason != "panic" {
		t.Fatal(err, string(b))
	}
}

func BenchmarkE28(b *testing.B) {
	m := d.Menu{Visible: true, Page: d.Performance}
	for b.Loop() {
		devtools.Lines(m, d.Report{})
	}
}
