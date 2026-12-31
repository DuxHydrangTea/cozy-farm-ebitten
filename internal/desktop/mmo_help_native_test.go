//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestMMOHelpNeutralEdges(t *testing.T) {
	h := mmoHelpUI{open: true}
	base := mmoHelpInput{focused: true, ready: true, quiet: true, viewport: [2]int{960, 600}}
	edge := base
	edge.quiet = false
	edge.toggle = true
	if h.step(edge) != 0 || h.neutral {
		t.Fatal("held opener activated")
	}
	h.step(base)
	if !h.neutral || h.step(edge) != mmoHelpToggle {
		t.Fatal("fresh toggle rejected")
	}
	if h.step(edge) != 0 {
		t.Fatal("repeated held toggle")
	}
	h.step(base)
	mixed := edge
	mixed.close = true
	if h.step(mixed) != 0 {
		t.Fatal("conflicting keys")
	}
	h.step(base)
	press := base
	press.press = true
	press.down = true
	press.hit = mmoHelpToggle
	h.step(press)
	lost := base
	lost.focused = false
	h.step(lost)
	release := base
	release.release = true
	release.hit = mmoHelpToggle
	if h.step(release) != 0 {
		t.Fatal("interrupted click")
	}
	h.step(base)
	h.step(press)
	drag := base
	drag.down = true
	h.step(drag)
	if h.step(release) != 0 {
		t.Fatal("drag-out click")
	}
	h.step(base)
	h.step(press)
	resized := release
	resized.viewport = [2]int{1280, 720}
	if h.step(resized) != 0 {
		t.Fatal("resize activated")
	}
	base.viewport = resized.viewport
	h.step(base)
	close := base
	close.close = true
	close.quiet = false
	if h.step(close) != mmoHelpClose {
		t.Fatal("fresh close rejected")
	}
}

func TestMMOMotionPreferenceNamespace(t *testing.T) {
	dir := t.TempDir()
	offline := filepath.Join(dir, "CozyFarmGolang")
	if err := os.Mkdir(offline, 0700); err != nil {
		t.Fatal(err)
	}
	sentinel := []byte("offline untouched")
	for _, name := range []string{"river-ui-options-v1.json", "river-v1.json"} {
		if err := os.WriteFile(filepath.Join(offline, name), sentinel, 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := mmoMotionPreferenceAt(dir)
	online := filepath.Join(dir, mmoMotionNamespace)
	if _, err := os.Stat(online); !os.IsNotExist(err) {
		t.Fatal("startup created profile", err)
	}
	p.toggle()
	if !p.reduced || !mmoMotionPreferenceAt(dir).reduced {
		t.Fatalf("not persisted: %s", p.status)
	}
	p.toggle()
	if p.reduced || mmoMotionPreferenceAt(dir).reduced {
		t.Fatal("explicit false not retained")
	}
	opts := filepath.Join(online, "CozyFarmGolang", "river-ui-options-v1.json")
	entries, err := os.ReadDir(filepath.Dir(opts))
	if err != nil {
		t.Fatal(err)
	}
	foundOptions := false
	for _, entry := range entries {
		info, err := os.Lstat(filepath.Join(filepath.Dir(opts), entry.Name()))
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			t.Fatal("nonregular preference artifact", entry.Name(), err)
		}
		switch entry.Name() {
		case filepath.Base(opts):
			foundOptions = true
		case "profile-write.lock":
			// The existing Windows save service intentionally retains its
			// regular LockFileEx inode; other platforms remove the lock.
			if runtime.GOOS != "windows" {
				t.Fatal("unexpected lock outside Windows")
			}
		default:
			t.Fatal("unexpected preference artifact", entry.Name())
		}
	}
	if !foundOptions {
		t.Fatal("missing options file")
	}
	for _, name := range []string{"river-ui-options-v1.json", "river-v1.json"} {
		val, err := os.ReadFile(filepath.Join(offline, name))
		if err != nil || !bytes.Equal(val, sentinel) {
			t.Fatal("offline changed", name, err)
		}
	}
	if err := os.WriteFile(opts, []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	bad := mmoMotionPreferenceAt(dir)
	bad.toggle()
	val, err := os.ReadFile(opts)
	if err != nil || string(val) != "bad" {
		t.Fatal("replaced malformed options", err)
	}
	symlinkRoot := t.TempDir()
	if err := os.Symlink(dir, filepath.Join(symlinkRoot, mmoMotionNamespace)); err == nil {
		q := mmoMotionPreferenceAt(symlinkRoot)
		q.toggle()
		val, err := os.ReadFile(filepath.Join(offline, "river-ui-options-v1.json"))
		if err != nil || !bytes.Equal(val, sentinel) {
			t.Fatal("symlink escaped profile", err)
		}
	}
}

func TestMMOHelpFarmRealTransportReadOnly(t *testing.T) {
	g, wire, now := nativeViewFixture(t)
	g.ui = &Game{}
	g.preview.ui = g.ui
	g.helpMotion = mmoMotionPreferenceAt(t.TempDir())
	waitViewTestStopped(g)
	g.shipping.open = true
	if g.beginMMOHelp() {
		t.Fatal("overlapped shipping")
	}
	g.shipping.open = false
	before, err := json.Marshal(g.preview.s)
	if err != nil {
		t.Fatal(err)
	}
	v := g.loaded.Farm.Revision
	if !g.beginMMOHelp() || g.helpUI.scope.mode != "farm" {
		t.Fatal("live farm help rejected")
	}
	g.toggleMMOMotion()
	if !g.ui.reduced || !g.preview.ui.reduced {
		t.Fatal("real renderer flag unchanged")
	}
	q, err := client.NewShipmentCommand(v, protocol.CommandShip, 32, 1)
	if err != nil {
		t.Fatal(err)
	}
	g.sendFarmCommand(q)
	if g.pending != nil || len(g.tracker.byOwner) != 0 {
		t.Fatal("help permitted command")
	}
	viewTick(g, now.Add(time.Minute), true)
	if g.pending != nil || wire.count() != 0 {
		t.Fatal("help permitted background GET")
	}
	g.closeMMOHelp()
	if g.helpUI.open || !g.helpUI.releaseBlocked {
		t.Fatal("close omitted release gate")
	}
	after, err := json.Marshal(g.preview.s)
	if err != nil || !bytes.Equal(before, after) || g.loaded.Farm.Revision != v {
		t.Fatal("state or revision changed", err)
	}
}

func TestMMOHelpActualModeContents(t *testing.T) {
	for _, mode := range []string{"farm", "town", "indoor"} {
		title, lines := mmoHelpContent(mode)
		if title == "" || len(lines) < 6 || len(lines) > 8 {
			t.Fatal(mode, title, lines)
		}
		for _, line := range lines {
			if line.key == "" || line.text == "" {
				t.Fatal(mode, line)
			}
		}
	}
}
