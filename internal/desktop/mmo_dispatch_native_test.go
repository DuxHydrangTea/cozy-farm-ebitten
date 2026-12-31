//go:build !js

package desktop

import (
	"context"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
)

type mmoDeliveryProbe struct {
	applied, discarded chan struct{}
}

func (p mmoDeliveryProbe) applyMMO(g *mmoShell, _ mmoViewWitness) mmoObservation {
	close(p.applied)
	g.start(func(context.Context) mmoResult { return mmoLogoutResult{} })
	return mmoObservation{checkWorkerError, nil}
}
func (p mmoDeliveryProbe) discardMMO() { close(p.discarded) }

func TestMMODispatchOwnership(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		var g mmoShell
		p := mmoDeliveryProbe{make(chan struct{}), make(chan struct{})}
		release := make(chan struct{})
		g.start(func(context.Context) mmoResult { <-release; return p })
		if cancel {
			g.password = "temporary"
			g.cancel()
			close(release)
			select {
			case <-p.discarded:
			case <-time.After(5 * time.Second):
				t.Fatal("late completion was not retired")
			}
			g.poll()
			if g.password != "" || g.pending != nil {
				t.Fatal("cancel leaked state")
			}
			select {
			case <-p.applied:
				t.Fatal("canceled completion applied")
			default:
			}
		} else {
			close(release)
			replayWorker(t, &g)
			select {
			case <-p.applied:
			default:
				t.Fatal("completion missing")
			}
			replayWorker(t, &g)
			if g.pending != nil {
				t.Fatal("unexpected extra task")
			}
			select {
			case <-p.discarded:
				t.Fatal("applied completion discarded")
			default:
			}
		}
	}
}

func TestMMODispatchReadSources(t *testing.T) {
	for _, source := range []mmoReadSource{readSession, readCadence, readMovement} {
		g, m, _ := makeMMOCommandQA(t)
		g.commands.busy = true
		g.movement.reading = true
		g.start(func(context.Context) mmoResult {
			return mmoSnapshotResult{auth: m.a, err: client.ErrTransport, source: source}
		})
		replayWorker(t, g)
		if g.commands.busy != (source != readCadence) || g.movement.reading != (source != readMovement) || g.preview != nil || g.auth != m.a {
			t.Fatalf("wrong cleanup for %d", source)
		}
	}
}
