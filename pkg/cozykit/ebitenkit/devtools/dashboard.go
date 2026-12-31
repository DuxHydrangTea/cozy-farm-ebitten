//go:build cozydev

// Package devtools vẽ báo cáo đã lấy mẫu. Không giữ tham chiếu đến game.
package devtools

import (
	"fmt"
	"image/color"
	"strings"

	d "cozyfarm.local/golang/pkg/cozykit/diagnostics"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

func Lines(m d.Menu, r d.Report) []string {
	p, w, n, f := r.Player, r.World, r.Net, r.Perf
	var lines []string
	add := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	switch m.Page {
	case d.Overview:
		add("Scene   %s    %s", p.Scene, p.Action)
		add("FPS %.1f    TPS %.1f", f.FPS, f.TPS)
		add("HTTP %d    WS upgrades %d", n.Requests, n.Upgrades)
		add("F9 cycles through 8 panels")
		add("Console: F10 select, F11 run")
		add("F12 saves manual.json")
		add("Live game - no pause")
	case d.Console:
		add("> %s", m.Command())
		add("F10 select / F11 run")
		for _, v := range r.Recent[max(0, len(r.Recent)-8):] {
			add("%d %s %s %d", v.Tick, v.Level, v.Event, v.Value)
		}
	case d.Performance:
		add("FPS %.1f   TPS %.1f", f.FPS, f.TPS)
		add("CPU us     mean   p95    max")
		for i, c := range []d.Cost{f.Update, f.Draw} {
			add("%-7s %7d %6d %6d", []string{"Update", "Draw"}[i], c.MeanUS, c.P95US, c.MaxUS)
			add("%s", strings.Repeat("=", min(36, max(0, int(c.P95US*36/16667)))))
		}
		add("Heap %.1f MiB   GC %d", float64(f.HeapBytes)/(1<<20), f.GC)
		add("GPU images %.1f MiB", float64(f.GPUImages)/(1<<20))
	case d.Player:
		add("%s  %s -> %s", p.Scene, p.Previous, p.Action)
		add("Entered tick %d", p.Entered)
		add("Intent %s    focus %t", p.Direction, p.Focused)
		add("Neutral required %t", p.NeutralRequired)
		if p.PoseValid {
			add("Server %.2f, %.2f   %s", p.X, p.Y, p.Facing)
		} else {
			add("No confirmed pose")
		}
	case d.World:
		add("%s   revision %d", p.Scene, w.Revision)
		if !w.Available {
			add("No world sample")
			break
		}
		if p.Scene == "town" {
			add("Snapshot peers %d", w.Peers)
			break
		}
		add("Objects %d   fields %d", w.Objects, w.Plots)
		add("Camera %d, %d", w.CameraX, w.CameraY)
		if w.Hover {
			add("Row %d   col %d", w.Row, w.Col)
			if w.Planted {
				add("Crop %d   growth %.2f   moist %.2f", w.Crop, w.Growth, w.Moist)
			}
			if w.Object {
				add("Kind %d   solid %t   herd %d", w.Kind, w.Solid, w.Animals)
			}
		}
	case d.Network:
		add("HTTP %d  errors %d   last %d", n.Requests, n.Errors, n.LastStatus)
		add("Headers %d us   delta %d us", n.HeaderUS, n.JitterUS)
		add("HTTP body in/out %d / %d", n.HTTPIn, n.HTTPOut)
		add("WS bytes in/out %d / %d", n.WSIn, n.WSOut)
		add("Socket %t   upgrades %d", n.Link, n.Upgrades)
		add("Pending %t   busy %t", n.Pending, n.Command)
		add("Server tick %d   ACK %d", n.ServerTick, n.Ack)
		add("Visual gap %.2f   predicted %t", n.VisualGap, n.Predicted)
	case d.Timeline:
		for _, v := range r.Events[max(0, len(r.Events)-10):] {
			add("%d %s %s>%s %d", v.Tick, v.Name, v.Before, v.After, v.Value)
		}
	case d.Reports:
		add("%s", r.Schema)
		add("latest.json   every 60 ticks")
		add("manual.json   F12")
		add("crash.json    error / panic")
		add("events.jsonl  rotating")
		add("Skipped %d   errors %d", r.Skipped, r.WriteErrors)
		add("Log drops %d   errors %d", r.Dropped, r.Failures)
	}
	return lines
}

// Draw dùng khung logic 1280×720 của client, giới hạn độ dài từng dòng.
func Draw(dst *e.Image, m d.Menu, tick int, lines []string) {
	if !m.Visible {
		return
	}
	x := float32(max(0, dst.Bounds().Dx()-400))
	vector.FillRect(dst, x, 12, 388, 318, color.NRGBA{R: 13, G: 35, B: 39, A: 242}, false)
	vector.FillRect(dst, x, 12, 388, 4, color.RGBA{R: 123, G: 220, B: 170, A: 255}, false)
	printAt := func(y int, s string) { ebitenutil.DebugPrintAt(dst, s[:min(len(s), 59)], int(x)+12, y) }
	printAt(25, fmt.Sprintf("CozyKit / %s   tick %d", m.Page, tick))
	for i, s := range lines {
		printAt(56+i*22, s)
	}
	printAt(302, "F8 hide    F9 next    F12 export")
}
