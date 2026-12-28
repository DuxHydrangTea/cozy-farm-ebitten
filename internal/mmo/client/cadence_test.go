package client

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

func cadenceLeaseFixture() CadenceLease {
	return CadenceLease{AccountID: "a", FarmID: "f", Connection: 1, Generation: 9}
}
func cadenceAckFixture(t *testing.T, q protocol.CommandRequest, generation uint64, phase string, revision int64) []byte {
	t.Helper()
	now := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	a := CadenceAck{Type: "farm_action_ack", RequestID: q.RequestID, Generation: generation, Phase: protocol.ActionPhase(phase), Revision: revision, ServerTime: now}
	if phase == "armed" {
		v := now.Add(4 * time.Second)
		a.ExpiresAt = &v
	}
	if phase == "scheduled" {
		v := now.Add(200 * time.Millisecond)
		a.ImpactAt = &v
		exp := v.Add(5 * time.Second)
		a.ExpiresAt = &exp
	}
	raw, err := json.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
func cadenceReceiptFixture(t *testing.T, q protocol.CommandRequest) []byte {
	t.Helper()
	r := protocol.CommandResponse{Revision: q.ExpectedRevision + 1, ServerTime: time.Date(2026, 12, 28, 0, 0, 1, 0, time.UTC), Result: json.RawMessage(`{"affected":1,"item_id":32,"quantity":100}`)}
	raw, e := json.Marshal(r)
	if e != nil {
		t.Fatal(e)
	}
	return raw
}
func TestCadenceReleaseEdgeBeforeArmAck(t *testing.T) {
	var c CadenceTracker
	l := cadenceLeaseFixture()
	q, _ := NewCommand(5, protocol.CommandHarvest, 4, 8, 0)
	arm, e := c.Begin(q, l)
	if e != nil || arm == nil || arm.Operation != CadenceArm {
		t.Fatal("arm", e)
	}
	if c.Release(l) != nil {
		t.Fatal("released before verified arm")
	}
	if _, e = c.Begin(q, l); e == nil {
		t.Fatal("parallel intent")
	}
	rel, read, e := c.Accept(*arm, cadenceAckFixture(t, q, l.Generation, "armed", 5))
	if e != nil || read || rel == nil || rel.Operation != CadenceRelease || !bytes.Equal(rel.Intent.Payload, q.Payload) || rel.Intent.RequestID != q.RequestID {
		t.Fatal("buffered release wrong", e)
	}
	if _, read, e = c.Accept(*rel, cadenceAckFixture(t, q, l.Generation, "scheduled", 5)); e != nil || read || c.Phase() != CadenceScheduled {
		t.Fatal("pending ack became commit", e)
	}
	if _, ok := c.Receipt(); ok {
		t.Fatal("pending has receipt")
	}
	stat := c.Status(l)
	if stat == nil || stat.Operation != CadenceStatus {
		t.Fatal("status missing")
	}
	if _, read, e = c.Accept(*stat, cadenceReceiptFixture(t, q)); e != nil || !read || c.Phase() != CadenceReading {
		t.Fatal("terminal receipt", e)
	}
	if c.ConfirmRead(l, 5) {
		t.Fatal("stale snapshot unlocked")
	}
	other := l
	other.FarmID = "wrong"
	if c.ConfirmRead(other, 6) {
		t.Fatal("foreign snapshot unlocked")
	}
	if !c.ConfirmRead(l, 6) || c.Pending() {
		t.Fatal("valid reconciliation did not unlock")
	}
}
func TestCadenceReconnectOnlyStatusAndNoStaleCallback(t *testing.T) {
	var c CadenceTracker
	l := cadenceLeaseFixture()
	q, _ := NewCommand(5, protocol.CommandHarvest, 4, 8, 0)
	arm, _ := c.Begin(q, l)
	c.Release(l)
	c.Disconnect()
	newL := l
	newL.Connection++
	newL.Generation++
	if c.Release(newL) != nil || c.Cancel(newL) != nil {
		t.Fatal("new lease reused old input")
	}
	if _, _, e := c.Accept(*arm, cadenceAckFixture(t, q, l.Generation, "armed", 5)); e == nil {
		t.Fatal("old callback accepted")
	}
	stat := c.Status(newL)
	if stat == nil || stat.Intent.RequestID != q.RequestID {
		t.Fatal("status original ID missing")
	}
	if next, read, e := c.Accept(*stat, cadenceAckFixture(t, q, l.Generation, "armed", 5)); e == nil || next != nil || read {
		t.Fatal("new lease exposed old pending timing")
	}
	if c.Release(newL) != nil || c.Release(l) != nil || c.Cancel(newL) != nil {
		t.Fatal("old queued gesture survived disconnect")
	}
	stat = c.Status(newL)
	if stat == nil {
		t.Fatal("second status missing")
	}
	if _, read, e := c.Accept(*stat, cadenceAckFixture(t, q, 0, "not_pending", 5)); e != nil || !read {
		t.Fatal("terminal absent", e)
	}
	if !c.ConfirmRead(newL, 6) {
		t.Fatal("verified terminal+read did not unlock")
	}
}
func TestCadenceMalformedAndAmbiguousStayPending(t *testing.T) {
	l := cadenceLeaseFixture()
	q, _ := NewCommand(5, protocol.CommandHarvest, 4, 8, 0)
	for _, raw := range [][]byte{
		[]byte(`{}`), []byte(`{"revision":6,"server_time":"2026-12-28T00:00:00Z","result":{"pending":true}}`),
		cadenceAckFixture(t, q, l.Generation+1, "armed", 5),
		cadenceAckFixture(t, q, l.Generation, "armed", 6),
		cadenceAckFixture(t, q, 0, "not_pending", 5), // wrong route
		bytes.Replace(cadenceAckFixture(t, q, l.Generation, "armed", 5), []byte(`"phase":"armed"`), []byte(`"phase":"armed","phase":"armed"`), 1),
		bytes.Replace(cadenceAckFixture(t, q, l.Generation, "armed", 5), []byte(`"phase":"armed"`), []byte(`"phase":"armed","impact_at":null`), 1),
	} {
		var c CadenceTracker
		arm, _ := c.Begin(q, l)
		c.Release(l)
		if next, read, e := c.Accept(*arm, raw); e == nil || next != nil || read || c.Phase() != CadenceUnresolved {
			t.Fatalf("malformed unlocked: %s", raw)
		}
		original, _ := c.Intent()
		if original.RequestID != q.RequestID || c.Release(l) != nil || c.Cancel(l) != nil {
			t.Fatal("uncertainty lost request or edge")
		}
		if c.Status(l) == nil {
			t.Fatal("status recovery missing")
		}
	}
}
func TestCadenceCancelWhileArming(t *testing.T) {
	var c CadenceTracker
	l := cadenceLeaseFixture()
	q, _ := NewCommand(5, protocol.CommandHarvest, 4, 8, 0)
	arm, _ := c.Begin(q, l)
	c.Release(l)
	c.Cancel(l)
	cancel, read, e := c.Accept(*arm, cadenceAckFixture(t, q, l.Generation, "armed", 5))
	if e != nil || read || cancel == nil || cancel.Operation != CadenceCancel {
		t.Fatal("cancel lost to release", e)
	}
	if _, read, e = c.Accept(*cancel, cadenceAckFixture(t, q, l.Generation, "cancelled", 5)); e != nil || !read {
		t.Fatal("cancel not terminal", e)
	}
	if _, ok := c.Receipt(); ok {
		t.Fatal("cancel acknowledged commit")
	}
	if !c.ConfirmRead(l, 5) {
		t.Fatal("cancel read did not unlock")
	}
}
func TestCadenceFailedReleaseStatusReturnsExactReceipt(t *testing.T) {
	var c CadenceTracker
	l := cadenceLeaseFixture()
	q, _ := NewCommand(5, protocol.CommandHarvest, 4, 8, 0)
	arm, _ := c.Begin(q, l)
	_, _, _ = c.Accept(*arm, cadenceAckFixture(t, q, l.Generation, "armed", 5))
	rel := c.Release(l)
	if rel == nil || !c.Fail(*rel) {
		t.Fatal("release fail")
	}
	newL := l
	newL.Generation++
	newL.Connection++
	st := c.Status(newL)
	if _, read, e := c.Accept(*st, cadenceReceiptFixture(t, q)); e != nil || !read {
		t.Fatal("lost receipt status", e)
	}
	r, ok := c.Receipt()
	if !ok || r.Revision != 6 {
		t.Fatal("missing receipt")
	}
	c.Disconnect() // known commit: GET only, no retry of ARM/RELEASE.
	if c.Status(newL) != nil || c.Release(newL) != nil {
		t.Fatal("known commit retried")
	}
	if !c.ConfirmRead(newL, 6) {
		t.Fatal("GET resolution")
	}
}

func TestCadenceCancelWhileReleaseInFlight(t *testing.T) {
	var c CadenceTracker
	l := cadenceLeaseFixture()
	q, _ := NewCommand(5, protocol.CommandHarvest, 4, 8, 0)
	arm, _ := c.Begin(q, l)
	_, _, _ = c.Accept(*arm, cadenceAckFixture(t, q, l.Generation, "armed", 5))
	if c.Status(l) != nil {
		t.Fatal("live armed should not poll during hold")
	}
	rel := c.Release(l)
	if rel == nil || c.Cancel(l) != nil {
		t.Fatal("cancel should wait for in-flight release response")
	}
	cancel, read, e := c.Accept(*rel, cadenceAckFixture(t, q, l.Generation, "scheduled", 5))
	if e != nil || read || cancel == nil || cancel.Operation != CadenceCancel {
		t.Fatal("cancel edge lost", e)
	}
	if _, read, e = c.Accept(*cancel, cadenceReceiptFixture(t, q)); e != nil || !read {
		t.Fatal("impact won cancel race, receipt must survive", e)
	}
	if !c.ConfirmRead(l, 6) {
		t.Fatal("receipt read")
	}
}
func TestCadenceStatusCannotRegressScheduledAndAdapterCannotEditIntent(t *testing.T) {
	var c CadenceTracker
	l := cadenceLeaseFixture()
	q, _ := NewCommand(5, protocol.CommandHarvest, 4, 8, 0)
	arm, _ := c.Begin(q, l)
	q.Payload[0] = '!' // caller-owned value cannot mutate retained intent.
	original, _ := c.Intent()
	if arm.Intent.Payload[0] != '{' || original.Payload[0] != '{' {
		t.Fatal("intent alias")
	}
	_, _, _ = c.Accept(*arm, cadenceAckFixture(t, original, l.Generation, "armed", 5))
	rel := c.Release(l)
	_, _, _ = c.Accept(*rel, cadenceAckFixture(t, original, l.Generation, "scheduled", 5))
	st := c.Status(l)
	if _, read, e := c.Accept(*st, cadenceAckFixture(t, original, l.Generation, "armed", 5)); e == nil || read || c.Phase() != CadenceUnresolved {
		t.Fatal("scheduled regressed to armed")
	}
	if c.Release(l) != nil {
		t.Fatal("regression released")
	}
}

func TestCadenceWaterMultitileReceiptDoesNotWeakenM1(t *testing.T) {
	q, _ := NewCommand(5, protocol.CommandWater, 4, 8, 0)
	v := protocol.CommandResponse{Revision: 6, ServerTime: time.Now().UTC(), Result: json.RawMessage(`{"affected":25}`)}
	if validateCadenceReceipt(q, v) != nil || validateCommandReceipt(q, v) == nil {
		t.Fatal("cadence and M1 water receipts conflated")
	}
	for _, raw := range []string{`{"affected":26}`, `{"affected":0}`, `{"affected":3,"quantity":100}`, `{"affected":3,"affected":3}`} {
		v.Result = json.RawMessage(raw)
		if validateCadenceReceipt(q, v) == nil {
			t.Fatal("bad charged water result")
		}
	}
}

func TestCadenceLateArmAbsentNeedsTombstoneOrNewGeneration(t *testing.T) {
	l := cadenceLeaseFixture()
	q, _ := NewCommand(5, protocol.CommandHarvest, 4, 8, 0)
	var c CadenceTracker
	arm, _ := c.Begin(q, l)
	c.Fail(*arm)
	stat := c.Status(l)
	cancel, read, e := c.Accept(*stat, cadenceAckFixture(t, q, 0, "not_pending", 5))
	if e != nil || read || cancel == nil || cancel.Operation != CadenceCancel || cancel.Intent.RequestID != q.RequestID {
		t.Fatal("same generation absence unlocked late ARM", e)
	}
	// No cancelled ACK means the tombstone is not proven.
	if _, read, e = c.Accept(*cancel, cadenceAckFixture(t, q, 0, "not_pending", 5)); e != nil || read || c.Phase() != CadenceUnresolved {
		t.Fatal("unconfirmed cancel unlocked", e)
	}
	// A local connection epoch alone is not proof the server lease changed.
	same := l
	same.Connection++
	stat = c.Status(same)
	cancel, read, e = c.Accept(*stat, cadenceAckFixture(t, q, 0, "not_pending", 5))
	if e != nil || read || cancel == nil || cancel.Operation != CadenceCancel {
		t.Fatal("same server generation bypass", e)
	}
	if _, read, e = c.Accept(*cancel, cadenceAckFixture(t, q, l.Generation, "cancelled", 5)); e != nil || !read {
		t.Fatal("tombstone not terminal", e)
	}
	if !c.ConfirmRead(same, 5) {
		t.Fatal("reconciled tombstone not unlocked")
	}
}

func TestCadenceSixToolReceiptsAndIntent(t *testing.T) {
	l := cadenceLeaseFixture()
	now := time.Now().UTC()
	witness := SurfaceReceiptWitness{ItemID: 70, Quantity: 4}
	for _, tc := range []struct {
		kind      protocol.CommandType
		good, bad string
		witness   SurfaceReceiptWitness
	}{
		{protocol.CommandHoe, `{"affected":2}`, `{"affected":3}`, SurfaceReceiptWitness{}},
		{protocol.CommandClear, `{"affected":1,"item_id":64,"quantity":1}`, `{"affected":1,"item_id":64,"quantity":2}`, SurfaceReceiptWitness{}},
		{protocol.CommandStrikeSurface, `{"affected":1,"item_id":70,"quantity":4}`, `{"affected":1,"item_id":71,"quantity":4}`, witness},
		{protocol.CommandStrikeSurface, `{"affected":1}`, `{"affected":1,"item_id":70,"quantity":5}`, witness},
	} {
		q, e := NewToolIntent(5, tc.kind, 4, 8, 0)
		if e != nil {
			t.Fatal(e)
		}
		out := protocol.CommandResponse{Revision: 6, ServerTime: now, Result: json.RawMessage(tc.good)}
		if e = validateCadenceReceiptWithWitness(q, out, tc.witness); e != nil {
			t.Fatalf("%s valid receipt: %v", tc.kind, e)
		}
		out.Result = json.RawMessage(tc.bad)
		if validateCadenceReceiptWithWitness(q, out, tc.witness) == nil {
			t.Fatalf("%s invalid accepted", tc.kind)
		}
		var tracker CadenceTracker
		if _, e = tracker.BeginWithSurface(q, l, tc.witness); e != nil {
			t.Fatalf("%s typed intent", tc.kind)
		}
	}
	if _, e := NewToolIntent(5, protocol.CommandWaterPattern, 4, 8, 0); e == nil {
		t.Fatal("client supplied legacy charge path")
	}
	q, _ := NewToolIntent(5, protocol.CommandStrikeSurface, 4, 8, 0)
	var tracker CadenceTracker
	if _, e := tracker.Begin(q, l); e == nil {
		t.Fatal("strike without projection witness")
	}
}

func TestCadenceCancellationBindsExactLiveGeneration(t *testing.T) {
	original := cadenceLeaseFixture()
	original.Generation = 1<<53 + 19
	for _, tc := range []struct {
		name      string
		reconnect bool
		gen       uint64
		ok        bool
	}{
		{"zero", false, 0, false},
		{"old", false, original.Generation - 1, false},
		{"foreign", false, original.Generation + 1, false},
		{"exact", false, original.Generation, true},
		{"reconnect-old", true, original.Generation, false},
		{"reconnect-foreign", true, original.Generation + 2, false},
		{"reconnect-live", true, original.Generation + 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c CadenceTracker
			q, _ := NewToolIntent(5, protocol.CommandSow, 4, 8, 1)
			arm, err := c.Begin(q, original)
			if err != nil {
				t.Fatal(err)
			}
			l := original
			var ticket *CadenceTicket
			if tc.reconnect {
				c.Disconnect()
				l.Connection++
				l.Generation++
				ticket = c.Status(l)
			} else {
				_, _, err = c.Accept(*arm, cadenceAckFixture(t, q, l.Generation, "armed", 5))
				if err != nil {
					t.Fatal(err)
				}
				ticket = c.Cancel(l)
			}
			if ticket == nil {
				t.Fatal("missing ticket")
			}
			next, read, err := c.Accept(*ticket, cadenceAckFixture(t, q, tc.gen, "cancelled", 5))
			if tc.ok {
				if next != nil || !read || err != nil || !c.ConfirmRead(l, 5) {
					t.Fatal("exact live refusal", err)
				}
			} else {
				if next != nil || read || err == nil || c.Phase() != CadenceUnresolved || c.ConfirmRead(l, 6) {
					t.Fatal("foreign cancellation unlocked", err)
				}
				st := c.Status(l)
				if st == nil || st.Intent.RequestID != q.RequestID {
					t.Fatal("lost exact unresolved intent")
				}
			}
		})
	}
}

func TestCadenceCancelWhileStatusPending(t *testing.T) {
	var c CadenceTracker
	l := cadenceLeaseFixture()
	q, _ := NewToolIntent(5, protocol.CommandWater, 4, 8, 0)
	arm, _ := c.Begin(q, l)
	c.Accept(*arm, cadenceAckFixture(t, q, l.Generation, "armed", 5))
	rel := c.Release(l)
	c.Accept(*rel, cadenceAckFixture(t, q, l.Generation, "scheduled", 5))
	status := c.Status(l)
	if c.Cancel(l) != nil {
		t.Fatal("cancel overtook status")
	}
	cancel, read, err := c.Accept(*status, cadenceAckFixture(t, q, l.Generation, "scheduled", 5))
	if err != nil || read || cancel == nil || cancel.Operation != CadenceCancel || cancel.Intent.RequestID != q.RequestID {
		t.Fatal("cancel edge lost", err)
	}
	// Already due: server can retain scheduled; do not cancel-loop. Status
	// must eventually deliver authoritative receipt.
	next, read, err := c.Accept(*cancel, cadenceAckFixture(t, q, l.Generation, "scheduled", 5))
	if err != nil || read || next != nil || c.Phase() != CadenceScheduled {
		t.Fatal("due cancellation loop", err)
	}
}
