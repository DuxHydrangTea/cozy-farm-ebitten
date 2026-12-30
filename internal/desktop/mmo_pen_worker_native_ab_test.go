//go:build !js

package desktop

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const penWorkerQASnapshotHash = "c80a20037c2ef494961e5cbfee6adaffd5838a6cc763e9aef685bfd7ae7848be"

// Real desktop e.RunGame, private fixture only. No server or save.OpenRiver.
// Worker decodes the exact source bytes, Update installs validated snapshot,
// Draw calls the actual world renderer (including movement presentation).
// Draw time measures CPU submission, frame interval includes presentation.
// No forced ReadPixels or GC in the sampled interval.
func TestMMOPenWorkerNativeAB(t *testing.T) {
	path, root := os.Getenv("COZY_QA_RENDER_FIXTURE"), os.Getenv("COZY_QA_ASSETS")
	if path == "" || root == "" {
		t.Skip("requires private exact QA fixture and owner art")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != penWorkerQASnapshotHash {
		t.Fatal("wrong QA fixture")
	}
	var dto r.State
	if err = json.Unmarshal(raw, &dto); err != nil || dto.Realtime == nil {
		t.Fatal("fixture cursor", err)
	}
	if len(dto.Fields) != 5624 || len(dto.Objects) != 1185 {
		t.Fatal("wrong fixture counts")
	}
	cursor := time.Unix(dto.Realtime.AppliedUnix, 0).UTC()
	f := client.Farm{FarmID: "qa-pen-worker", SchemaVersion: 12, Revision: 23, Snapshot: raw, LastSimulatedAt: cursor, ServerTime: cursor}
	account := client.Account{ID: "qa-pen-worker-account", Username: "qa_pen_worker"}
	a := client.Auth{Account: account, FarmID: f.FarmID, AccessToken: "local-render-witness-no-network"}
	profile := client.Profile{Account: account, FarmID: f.FarmID, AppearanceID: protocol.DefaultAppearanceKey}
	face, err := riverSessionFace(nil)
	if err != nil {
		t.Fatal(err)
	}
	shell := &mmoShell{auth: a, root: root, ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}, movement: mmoMovementUI{enabled: true}}
	w := &penWorkerAB{shell: shell, loaded: client.Loaded{Profile: profile, Farm: f}, phaseStart: time.Now()}
	w.startDecode()
	e.SetWindowSize(1280, 720)
	e.SetVsyncEnabled(false)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(w); err != nil {
		t.Fatal(err)
	}
	if w.installs != 21 || len(w.postDraw) != 20 {
		t.Fatalf("incomplete: installs=%d post=%d", w.installs, len(w.postDraw))
	}
	after, err := json.Marshal(w.shell.preview.s)
	if err != nil || !bytes.Equal(w.durable, after) {
		t.Fatal("render modified snapshot", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, data) {
		t.Fatal("fixture changed")
	}
	var result runtime.MemStats
	runtime.ReadMemStats(&result)
	for _, s := range []struct {
		name string
		v    []float64
	}{
		{"decode_worker_ms", w.decode}, {"install_ui_ms", w.install}, {"install_to_first_draw_end_ms", w.postTotal},
		{"post_install_world_draw_ms", w.postDraw}, {"post_install_interval_ms", w.postInterval},
		{"first_to_next_draw_interval_ms", w.afterPostInterval}, {"worker_completion_to_adopt_ms", w.workerWait},
		{"stable_world_draw_ms", w.stableDraw}, {"stable_interval_ms", w.stableInterval},
		{"decode_busy_world_draw_ms", w.busyDraw}, {"decode_busy_interval_ms", w.busyInterval},
	} {
		t.Logf("%s n=%d p50=%.3f p95=%.3f p99=%.3f max=%.3f", s.name, len(s.v), qaPenPercentile(s.v, .5), qaPenPercentile(s.v, .95), qaPenPercentile(s.v, .99), qaPenPercentile(s.v, 1))
	}
	t.Logf("sampled_window_process_total_alloc=%d mallocs=%d gc=%d; whole process, NOT per-thread attribution", result.TotalAlloc-w.mem.TotalAlloc, result.Mallocs-w.mem.Mallocs, result.NumGC-w.mem.NumGC)
}

type penWorkerABResult struct {
	state     *r.State
	err       error
	elapsed   float64
	completed time.Time
}
type penWorkerAB struct {
	shell                                                                                                                                 *mmoShell
	loaded                                                                                                                                client.Loaded
	pending                                                                                                                               chan penWorkerABResult
	installs, sinceInstall                                                                                                                int
	phaseStart, adoptedAt, lastDraw                                                                                                       time.Time
	post, afterPost                                                                                                                       bool
	durable                                                                                                                               []byte
	mem                                                                                                                                   runtime.MemStats
	decode, install, postDraw, postInterval, postTotal, stableDraw, stableInterval, busyDraw, busyInterval, afterPostInterval, workerWait []float64
}

func (w *penWorkerAB) startDecode() {
	ch := make(chan penWorkerABResult, 1)
	w.pending = ch
	f := w.loaded.Farm
	go func() {
		start := time.Now()
		s, err := decodeMMOFarm(f)
		done := time.Now()
		ch <- penWorkerABResult{s, err, float64(done.Sub(start).Nanoseconds()) / 1e6, done}
	}()
}
func (w *penWorkerAB) Layout(_, _ int) (int, int) { return 1280, 720 }
func (w *penWorkerAB) Update() error {
	if time.Since(w.phaseStart) > 3*time.Minute {
		return fmt.Errorf("native timeout installs=%d draws=%d", w.installs, len(w.postDraw))
	}
	if w.pending != nil {
		select {
		case v := <-w.pending:
			w.pending = nil
			if v.err != nil {
				return v.err
			}
			if w.installs > 0 {
				w.loaded.Farm.Revision++
			}
			start := time.Now()
			if !w.shell.installMMOSnapshot(w.loaded, v.state) {
				return fmt.Errorf("install: %s", w.shell.notice)
			}
			elapsed := float64(time.Since(start).Nanoseconds()) / 1e6
			w.adoptedAt = start
			w.installs++
			w.sinceInstall = 0
			w.post = w.installs > 1
			if w.post {
				w.decode = append(w.decode, v.elapsed)
				w.workerWait = append(w.workerWait, float64(start.Sub(v.completed).Nanoseconds())/1e6)
				w.install = append(w.install, elapsed)
			}
			if w.installs == 1 {
				w.durable, _ = json.Marshal(v.state) // outside sampled window
				pos := v.state.Player
				w.shell.movement.hasPose = true
				w.shell.movement.from, w.shell.movement.to, w.shell.movement.lastVisual = pos, pos, pos
				w.shell.movement.at = time.Now()
				w.shell.movement.pose = client.FarmPose{X: pos.X, Y: pos.Y, Facing: protocol.DirectionDown}
			}
		default:
		}
	}
	if w.installs == 0 {
		return nil
	}
	w.shell.frame++
	w.shell.updateMMOFeel(time.Now(), true)
	if w.pending == nil && w.sinceInstall >= 30 {
		if w.installs == 21 {
			return e.Termination
		}
		if w.installs == 1 {
			runtime.ReadMemStats(&w.mem)
		}
		w.startDecode()
	}
	return nil
}
func (w *penWorkerAB) Draw(screen *e.Image) {
	if w.installs == 0 {
		return
	}
	start := time.Now()
	interval := float64(start.Sub(w.lastDraw).Nanoseconds()) / 1e6
	w.lastDraw = start
	afterPost := w.afterPost
	if w.afterPost {
		w.afterPostInterval = append(w.afterPostInterval, interval)
		w.afterPost = false
	}
	p := w.shell.preview
	p.frame = w.shell.frame
	p.idle = float64(p.frame%120) / 60
	p.wind.begin(p.frame, p.s.Rain())
	w.shell.drawMMOFarmScene(screen)
	end := time.Now()
	draw := float64(end.Sub(start).Nanoseconds()) / 1e6
	if w.post {
		w.postDraw = append(w.postDraw, draw)
		w.postInterval = append(w.postInterval, interval)
		w.postTotal = append(w.postTotal, float64(end.Sub(w.adoptedAt).Nanoseconds())/1e6)
		w.post = false
		w.afterPost = true
	} else if !afterPost && (w.installs > 1 || w.pending != nil) {
		if w.pending == nil {
			w.stableDraw = append(w.stableDraw, draw)
			w.stableInterval = append(w.stableInterval, interval)
		} else {
			w.busyDraw = append(w.busyDraw, draw)
			w.busyInterval = append(w.busyInterval, interval)
		}
	}
	w.sinceInstall++
}
func qaPenPercentile(v []float64, p float64) float64 {
	if len(v) == 0 {
		return 0
	}
	v = slices.Clone(v)
	slices.Sort(v)
	at := max(0, min(len(v)-1, int(float64(len(v)-1)*p+.999999999)))
	return v[at]
}
