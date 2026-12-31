//go:build cozydev && !js

package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	d "cozyfarm.local/golang/pkg/cozykit/diagnostics"
	"cozyfarm.local/golang/pkg/cozykit/ebitenkit/devtools"
	e "github.com/hajimehoshi/ebiten/v2"
)

func devKey(k e.Key) bool {
	return k == e.KeyF8 || k == e.KeyF9 || k == e.KeyF10 || k == e.KeyF11 || k == e.KeyF12
}

type devGame struct {
	*mmoShell
	menu     d.Menu
	lines    []string
	meter    d.Meter
	profiler d.Profiler
	log      *d.Log
	timeline *d.TimelineInfo
	exporter *d.Exporter
	current  d.Report
	finished bool
}

func runMMOGame(g *mmoShell) error {
	parent := os.Getenv("COZY_DEVTOOLS_DIR")
	dir, err := os.MkdirTemp(parent, "cozydev-")
	if err != nil {
		return fmt.Errorf("cannot create diagnostics folder: %w", err)
	}
	log, err := d.OpenLog(filepath.Join(dir, "events.jsonl"), 256, 1<<20)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "CozyKit DevTools", dir)
	a := &devGame{mmoShell: g, log: log, timeline: d.NewTimeline(256, log), exporter: d.NewExporter(dir)}
	if h, ok := g.api.(*client.HTTP); ok {
		h.Observe(&a.meter)
	}
	a.menu.Visible = true
	a.timeline.Mark(0, d.Started, 0)
	defer a.catch()
	err = e.RunGame(a)
	if err != nil && !errors.Is(err, e.Termination) {
		a.finish("error", nil)
	} else {
		a.finish("stop", nil)
	}
	return err
}

// Không ghi giá trị panic vì có thể chứa thông tin người dùng.
func (a *devGame) catch() {
	if v := recover(); v != nil {
		if !a.finished {
			a.finish("panic", d.Frames())
		}
		panic(v)
	}
}

func (a *devGame) finish(reason string, stack []string) {
	if a.finished {
		return
	}
	a.finished = true
	code := d.Stopped
	if reason != "stop" {
		code = d.Fault
	}
	a.timeline.Mark(a.frame, code, 0)
	a.log.Close()
	r := a.report(reason)
	r.Stack = stack
	if err := a.exporter.Finish(r); err != nil || r.Failures > 0 {
		fmt.Fprintln(os.Stderr, "CozyKit: incomplete diagnostics")
	}
}

func (a *devGame) report(reason string) d.Report {
	r := a.current
	r.Tick = a.frame
	r.Schema = d.Schema
	r.At = time.Now().UTC()
	r.Reason = reason
	r.Events = a.timeline.Recent([]d.Event{})
	r.Recent = a.log.Recent([]d.Record{})
	r.Dropped = a.log.Dropped()
	r.Failures = a.log.Failures()
	r.Skipped, r.WriteErrors = a.exporter.Stats()
	return r
}

func (a *devGame) keys() bool {
	f := &a.controls
	if !f.focused {
		return false
	}
	if f.tap(e.KeyF12) {
		a.menu.Export = true
	}
	if f.tap(e.KeyF8) {
		a.menu.Visible = !a.menu.Visible
		return true
	}
	if !a.menu.Visible {
		return false
	}
	if f.tap(e.KeyF9) {
		a.menu.Next()
		return true
	}
	if a.menu.Page != d.Console {
		return false
	}
	if f.tap(e.KeyF10) {
		a.menu.Select()
		return true
	}
	if f.tap(e.KeyF11) {
		return a.menu.Run(a.menu.Command(), a.log)
	}
	return false
}

func (a *devGame) Update() error {
	defer a.catch()
	start := time.Now()
	err := a.mmoShell.Update()
	elapsed := time.Since(start)
	a.profiler.Update.Add(elapsed)
	if err != nil {
		return err
	}
	if elapsed > time.Second/60 {
		a.timeline.Mark(a.frame, d.FrameSlow, elapsed.Microseconds())
	}
	changed := a.keys()
	v := &a.current
	previousScene := v.Player.Scene
	v.Player = a.devPlayer()
	// Không lấy ký tự, phím cụ thể hoặc tọa độ click. Loại cả tick đăng nhập.
	if previousScene == v.Player.Scene && previousScene != "login" && previousScene != "transition" && a.controls.focused {
		if a.controls.primary().pressed {
			a.timeline.Mark(a.frame, d.PrimaryInput, 1)
		}
		if a.controls.interact() {
			a.timeline.Mark(a.frame, d.InteractInput, 1)
		}
	}
	v.Net = a.devNetwork(&a.meter, v.Player)
	v.World = a.devWorld(v.Player.Scene)
	a.timeline.Observe(a.frame, v.Player, v.Net, v.World.Revision)
	if a.frame == 1 || a.frame%30 == 0 {
		var gpu e.DebugInfo
		e.ReadDebugInfo(&gpu)
		v.Perf = a.profiler.Sample(e.ActualFPS(), e.ActualTPS(), gpu.TotalGPUImageMemoryUsageInBytes)
	}
	if a.menu.Export {
		a.menu.Export = !a.exporter.Try(a.report("manual"))
	} else if a.frame == 1 || a.frame%60 == 0 {
		a.exporter.Try(a.report("periodic"))
	}
	if a.menu.Visible && (changed || a.frame == 1 || a.frame%10 == 0) {
		a.lines = devtools.Lines(a.menu, a.report("periodic"))
	}
	return nil
}

func (a *devGame) Draw(dst *e.Image) {
	defer a.catch()
	start := time.Now()
	a.mmoShell.Draw(dst)
	a.profiler.Draw.Add(time.Since(start))
	devtools.Draw(dst, a.menu, a.frame, a.lines)
}
