//go:build !js

package desktop

import (
	"testing"
	"time"
)

// A confirmation pressed before focus interruption must not remain the
// destructive default once physical neutral has returned.
func TestPauliP4MMOLogoutFocusLossDefaultsStay(t *testing.T) {
	var m mmoSystemMenu
	m.begin(true)
	m.step(mmoSystemInput{ready: true, quiet: true}, true)
	m.step(mmoSystemInput{ready: true, choose: true}, true)
	if m.focus != mmoSystemLeave {
		t.Fatal("test did not select destructive confirmation")
	}
	m.step(mmoSystemInput{ready: false}, true)
	m.step(mmoSystemInput{ready: true, quiet: true}, true)
	if got := m.step(mmoSystemInput{ready: true, activate: true}, true); got == mmoSystemLogout {
		t.Fatal("stale destructive focus survived interruption; fresh Enter logged out instead of safe Stay")
	}
}

// Mirror the actual Update ordering: mmoFocusInput is sampled before poll
// and tickMMORecovery; that tick can newly quarantine the transition frame.
// The system menu must use the updated gate, not pre-recovery readiness.
func TestPauliP4MMORecoveryTransitionConsumesStaleRelease(t *testing.T) {
	g, _, _ := makeMMOCommandQA(t)
	g.commands.kind = ""
	g.recovery = mmoAutoRecovery{owner: g.commandOwner(), epoch: g.sessionEpoch, active: true, kind: "farm"}
	g.systemMenu.begin(true)
	g.systemMenu.step(mmoSystemInput{ready: true, quiet: true}, true)
	g.systemMenu.step(mmoSystemInput{ready: true, press: true, down: true, hit: mmoSystemLeave}, true)
	inputReady := g.mmoFocusInput(true, false, false)
	if !inputReady {
		t.Fatal("old input not ready")
	}
	before := g.recovery
	if !g.tickMMORecovery(time.Now()) || g.recovery.active || !g.inputFocusBlocked {
		t.Fatal("test did not settle recovery and quarantine transition")
	}
	got := g.stepMMOSystemMenu(mmoSystemInput{ready: inputReady, release: true, hit: mmoSystemLeave}, before)
	if got == mmoSystemLogout || !g.systemMenu.neutral || g.systemMenu.pressed != 0 || g.systemMenu.focus != mmoSystemStay {
		t.Fatal("pre-recovery click crosses new input-focus quarantine on recovered revision")
	}
	g.inputFocusBlocked = false
	g.stepMMOSystemMenu(mmoSystemInput{ready: true, quiet: true}, g.recovery)
	if got := g.stepMMOSystemMenu(mmoSystemInput{ready: true, activate: true}, g.recovery); got == mmoSystemLogout {
		t.Fatal("recovery stale destructive selection survived neutral")
	}
}

func TestMMOSystemMenuRecoveryPhaseChangesRetireGesture(t *testing.T) {
	for _, tc := range []struct {
		name          string
		before, after mmoAutoRecovery
	}{
		{"enter", mmoAutoRecovery{}, mmoAutoRecovery{active: true, kind: "farm"}},
		{"change", mmoAutoRecovery{active: true, kind: "farm"}, mmoAutoRecovery{active: true, kind: "command-receipt"}},
		{"settle", mmoAutoRecovery{active: true, kind: "farm"}, mmoAutoRecovery{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &mmoShell{
				mmoSession: mmoSession{recovery: tc.before},
			}
			g.systemMenu.begin(true)
			g.stepMMOSystemMenu(mmoSystemInput{ready: true, quiet: true}, tc.before)
			g.stepMMOSystemMenu(mmoSystemInput{ready: true, press: true, down: true, hit: mmoSystemLeave}, tc.before)
			g.recovery = tc.after
			if got := g.stepMMOSystemMenu(mmoSystemInput{ready: true, release: true, hit: mmoSystemLeave}, tc.before); got != mmoSystemNone || !g.systemMenu.neutral || g.systemMenu.focus != mmoSystemStay {
				t.Fatalf("phase edge leaked: %v %+v", got, g.systemMenu)
			}
			g.stepMMOSystemMenu(mmoSystemInput{ready: true, quiet: true}, tc.after)
			g.stepMMOSystemMenu(mmoSystemInput{ready: true, press: true, down: true, hit: mmoSystemLeave}, tc.after)
			if got := g.stepMMOSystemMenu(mmoSystemInput{ready: true, release: true, hit: mmoSystemLeave}, tc.after); got != mmoSystemLogout {
				t.Fatal("fresh explicit confirmation unavailable after neutral")
			}
		})
	}
}
