//go:build !js

package desktop

import (
	"bytes"
	"context"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"testing"
	"time"
)

// Uses the same actual loopback HTTP/WS, two synthetic accounts and private
// farm checkpoints as native town wire QA. No local save or purchased art.
// The shell's UI methods, not fabricated socket/pose state, open/read the book.
func TestMMOJournalShellActualOwnedReadAndModeLifetime(t *testing.T) {
	f := newTownWireFixture(t)
	// Trusted disposable setup: an already-met resident with one unlocked
	// story. The actual client must still POST the typed mark-read command.
	a := f.auth[0]
	_, e := f.repo.Apply(context.Background(), a.Account.ID, a.FarmID, "qa-journal-story-setup", f.baseline[0].Revision, [32]byte{99}, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
		st, err := domain.Decode(domain.Farm{SchemaVersion: before.SchemaVersion, LastSimulatedAt: before.LastSimulatedAt, Data: before.Data})
		if err != nil {
			return storage.Snapshot{}, nil, err
		}
		st.Economy.ResidentOrders = &r.ResidentOrderProgress{RotationSeed: uint64(st.Seed), Met: map[string]bool{"lien": true}}
		st.Economy.Affinity = &r.AffinityProgress{Residents: map[string]r.AffinityRecord{"lien": {Score: 25, Talked: true, LastTalkDay: st.EconomyClock().DawnDay}}}
		if err = st.ValidateLoaded(); err != nil {
			return storage.Snapshot{}, nil, err
		}
		before.Data, err = json.Marshal(st)
		return before, []byte(`{"qa_story":true}`), err
	})
	if e != nil {
		t.Fatal("trusted setup", e)
	}
	q := newTownWireRun(t, f, true, "")
	defer q.close()
	g := q.shells[0]
	res := q.loaded[0]
	g.cachedPreview = &riverGame{s: res.state, ui: g.ui}
	if !g.installMMOSnapshot(res.loaded, res.state) {
		t.Fatal(g.notice)
	}
	g.openFarmMovement()
	wait := func(label string, ready func() bool) {
		t.Helper()
		end := time.Now().Add(12 * time.Second)
		for time.Now().Before(end) {
			g.poll()
			g.pollTownStream()
			if g.movement.socket != nil {
				if p, ok := g.movement.socket.LatestPose(); ok {
					g.acceptFarmPose(p)
				}
				g.movement.socket.SetDirection("stop")
			}
			if ready() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("%s: mode=%s notice=%s pending=%v", label, g.town.mode, g.notice, g.pending != nil)
	}
	wait("farm stopped", func() bool { return g.canJoinTown() && g.journalCanOpen() })
	before, err := townWireSnapshotBytes(g)
	if err != nil {
		t.Fatal(err)
	}
	if !g.beginMMOJournal(time.Now()) {
		t.Fatal("farm journal")
	}
	c := g.journalContext(time.Now())
	if g.journal.ui.ready(c) {
		t.Fatal("fresh read was bypassed")
	}
	serial := g.journal.readSerial
	g.startJournalRead(g.journal.scope)
	wait("owned farm GET", func() bool {
		return g.pending == nil && g.journal.readSerial > serial && g.journal.ui.ready(g.journalContext(time.Now()))
	})
	after, _ := townWireSnapshotBytes(g)
	if !bytes.Equal(before, after) {
		t.Fatal("private state changed by opening journal")
	}
	g.closeMMOJournal()
	g.inputFocusBlocked = false
	g.openTownChooser()
	wait("channel list", func() bool { return g.pending == nil && !g.town.panel.loading })
	if err := townWireChoose(g, "town-001"); err != nil {
		t.Fatal(err)
	}
	wait("town mode", func() bool { return g.pending == nil && townWireModeReady(g, "town-001") && g.journalCanOpen() })
	if !g.beginMMOJournal(time.Now()) {
		t.Fatal("town journal")
	}
	serial = g.journal.readSerial
	socket := g.town.conn
	g.town.pump.set("stop")
	g.startJournalRead(g.journal.scope)
	wait("owned town GET", func() bool {
		return g.pending == nil && g.journal.readSerial > serial && g.journal.ui.ready(g.journalContext(time.Now()))
	})
	c = g.journalContext(time.Now())
	if c.Mode != "town" || c.NatureReady || c.LocalNatureReady || g.town.conn != socket || g.movement.socket != nil {
		t.Fatal("journal incorrectly enabled Nature or changed actor")
	}
	// Actual UI preview and default-cancel confirmation followed by shared
	// mode sender's actual bound command POST + receipt + owned GET.
	oldRev, oldFeet := g.loaded.Farm.Revision, g.preview.s.Player
	j := &g.journal.ui
	j.tab = "residents"
	j.resident = "lien"
	j.focus = "story:0"
	journalStep(j, c, mmoJournalInput{Neutral: true})
	journalStep(j, c, mmoJournalInput{Activate: true})
	journalStep(j, c, mmoJournalInput{Neutral: true})
	journalStep(j, c, mmoJournalInput{DX: 1})
	intent, _ := journalStep(j, c, mmoJournalInput{Activate: true})
	if intent == nil || intent.Type != protocol.CommandResidentStory || g.preview.s.ResidentAffinity("lien", 0).Stories[0].Seen {
		t.Fatal("story preview mutated or missing")
	}
	if !g.submitMMOJournalIntent(g.journal.scope, c, intent) {
		t.Fatal("bound send", g.notice)
	}
	wait("story authoritative receipt/GET", func() bool { return g.pending == nil && g.loaded.Farm.Revision == oldRev+1 })
	if !g.preview.s.ResidentAffinity("lien", 0).Stories[0].Seen || g.preview.s.Player != oldFeet || g.town.conn != socket || g.movement.socket != nil || g.acknowledgedFloor[g.commandOwner()] != oldRev+1 {
		t.Fatal("story receipt/read did not reconcile exact owner and town")
	}
	if !g.beginMMOJournal(time.Now()) {
		t.Fatal("reopen after story")
	}
	_ = socket.Close()
	wait("stale socket", func() bool { return g.town.mode == "recover_join" })
	if _, ok := g.journalScope(); ok {
		t.Fatal("dead town still eligible")
	}
	g.updateMMOJournal(false, time.Now())
	if g.journal.ui.open {
		t.Fatal("modal persisted across disconnected mode")
	}
}
