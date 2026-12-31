//go:build !js

package desktop

import (
	"fmt"
	"os"
	"testing"

	e "github.com/hajimehoshi/ebiten/v2"
)

// Opt-in native visual witness of the real F1 Draw path. The mode and armed
// control are fixed presentation fixtures, not live gameplay sessions.
func TestMocLaHelpNativeGPU(t *testing.T) {
	if os.Getenv("COZY_MOCLA_HELP_GPU") != "1" {
		t.Skip("opt-in native F1 screenshot witness")
	}
	out := os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if out == "" {
		t.Fatal("need capture directory")
	}
	width, height := 1280, 720
	if os.Getenv("COZY_MMO_WIDTH") == "960" {
		width, height = 960, 600
	}
	face, err := riverSessionFace(nil)
	if err != nil {
		t.Fatal(err)
	}
	q := &mocLaHelpWitness{
		shell: &mmoShell{
			mmoPresentation: mmoPresentation{ui: &Game{font: face, riverMetrics: &riverTextMetrics{}}},
		},
		capture: mmoNativeWitness{out: out, width: width, height: height},
	}
	e.SetWindowSize(width, height)
	e.SetRunnableOnUnfocused(true)
	if err = e.RunGame(q); err != nil {
		t.Fatal(err)
	}
	if q.err != nil || q.phase != 4 {
		t.Fatalf("phase=%d error=%v", q.phase, q.err)
	}
}

type mocLaHelpWitness struct {
	shell    *mmoShell
	capture  mmoNativeWitness
	phase    int
	captured bool
	err      error
}

func (q *mocLaHelpWitness) Layout(_, _ int) (int, int) { return 1280, 720 }
func (q *mocLaHelpWitness) Update() error {
	if q.err != nil || q.phase == 4 {
		return e.Termination
	}
	if q.captured {
		q.phase++
		q.captured = false
	}
	if q.phase == 4 {
		return e.Termination
	}
	g := q.shell
	g.helpUI = mmoHelpUI{open: true, scope: mmoHelpScope{mode: []string{"farm", "town", "indoor", "farm"}[q.phase]}}
	g.helpMotion = riverMotionPreference{reduced: q.phase == 3}
	if q.phase == 3 {
		g.helpUI.armed = mmoHelpToggle
		g.helpMotion.status = "Đã lưu tùy chọn."
	}
	return nil
}
func (q *mocLaHelpWitness) Draw(dst *e.Image) {
	if q.captured || q.phase >= 4 {
		return
	}
	if !q.shell.drawMMOHelp(dst) {
		q.err = fmt.Errorf("failed to draw F1 help")
		return
	}
	q.err = q.capture.write(dst, []string{"help-farm", "help-town", "help-indoor", "help-reduced"}[q.phase])
	q.captured = q.err == nil
}
