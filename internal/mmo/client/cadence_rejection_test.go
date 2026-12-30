package client

import (
	"net/http"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestCadenceRejectArmRequiresExactProofAndOriginalCallback(t *testing.T) {
	l := cadenceLeaseFixture()
	q, err := NewToolIntent(5, protocol.CommandHarvest, 4, 8, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []protocol.ErrorCode{protocol.CodeInvalidAction, protocol.CodeBagFull, protocol.CodeActionBusy, protocol.CodeActionCooldown} {
		var c CadenceTracker
		arm, err := c.Begin(q, l)
		if err != nil {
			t.Fatal(err)
		}
		f := &ActionFailure{Code: string(code)}
		if c.RejectArm(*arm, f) || !c.Pending() {
			t.Fatal("generic error unlocked")
		}
		f.armProof = protocol.FarmArmRejectionProof(protocol.ToolActionRequest(q), l.Generation+1, code)
		if c.RejectArm(*arm, f) {
			t.Fatal("foreign generation unlocked")
		}
		changed := q
		changed.ExpectedRevision++
		f.armProof = protocol.FarmArmRejectionProof(protocol.ToolActionRequest(changed), l.Generation, code)
		if c.RejectArm(*arm, f) {
			t.Fatal("foreign revision unlocked")
		}
		f.armProof = protocol.FarmArmRejectionProof(protocol.ToolActionRequest(q), l.Generation, code)
		c.Release(l)
		if !c.RejectArm(*arm, f) || c.Pending() || c.Release(l) != nil || c.Status(l) != nil || c.Cancel(l) != nil {
			t.Fatal("proof did not settle exact ARM")
		}
		next, err := c.Begin(q, l)
		if err != nil || next.serial == arm.serial {
			t.Fatal("serial reset")
		}
		if c.RejectArm(*arm, f) || !c.Pending() {
			t.Fatal("late callback settled successor")
		}
		c.Disconnect()
		if c.RejectArm(*next, f) || c.Phase() != CadenceUnresolved {
			t.Fatal("old lease callback settled disconnect")
		}
	}
}

func TestCadenceRejectProofNeverClearsStatusReleaseCancelOrUnknown(t *testing.T) {
	l := cadenceLeaseFixture()
	q, _ := NewToolIntent(5, protocol.CommandHarvest, 4, 8, 0)
	f := &ActionFailure{Code: "INVALID_ACTION", armProof: protocol.FarmArmRejectionProof(protocol.ToolActionRequest(q), l.Generation, protocol.CodeInvalidAction)}
	var c CadenceTracker
	a, _ := c.Begin(q, l)
	if c.RejectArm(*a, ErrTransport) || !c.Fail(*a) {
		t.Fatal("timeout settled")
	}
	s := c.Status(l)
	if c.RejectArm(*s, f) {
		t.Fatal("status settled from ARM proof")
	}
	tomb, read, err := c.Accept(*s, cadenceAckFixture(t, q, 0, "not_pending", 5))
	if err != nil || read || tomb == nil || tomb.Operation != CadenceCancel || c.RejectArm(*tomb, f) || !c.Pending() {
		t.Fatal("absence lost tombstone", err)
	}
	_, read, err = c.Accept(*tomb, cadenceAckFixture(t, q, l.Generation, "cancelled", 5))
	if err != nil || !read || !c.ConfirmRead(l, 5) {
		t.Fatal("terminal cancel proof lost read", err)
	}
	a, _ = c.Begin(q, l)
	_, _, err = c.Accept(*a, cadenceAckFixture(t, q, l.Generation, "armed", 5))
	if err != nil {
		t.Fatal(err)
	}
	rel := c.Release(l)
	if c.RejectArm(*rel, f) || !c.Pending() {
		t.Fatal("release settled")
	}
}

func TestArmRejectionErrorStrictCodes(t *testing.T) {
	l := cadenceLeaseFixture()
	q, _ := NewToolIntent(5, protocol.CommandHarvest, 4, 8, 0)
	var c CadenceTracker
	a, _ := c.Begin(q, l)
	for _, tc := range []struct {
		status int
		raw    string
	}{
		{400, `{"error":{"code":"INVALID_ACTION","message":"x"}}`},
		{409, `{"error":{"code":"BAG_FULL","message":"x"}}`},
		{409, `{"error":{"code":"ACTION_BUSY","message":"x"}}`},
		{409, `{"error":{"code":"ACTION_COOLDOWN","message":"x","retry_at":"2026-12-28T00:00:00Z"}}`},
		{400, `{"error":{"code":"INVALID_ACTION","message":"x","retry_at":null}}`},
		{500, `{"error":{"code":"INVALID_ACTION","message":"x"}}`},
	} {
		if c.RejectArm(*a, decodeFarmActionError(tc.status, []byte(tc.raw))) {
			t.Fatal("raw error only unlocked", tc)
		}
	}
}

func TestBoundArmRejectionStrictHTTPProof(t *testing.T) {
	l := cadenceLeaseFixture()
	q, _ := NewToolIntent(5, protocol.CommandHarvest, 4, 8, 0)
	good := protocol.FarmArmRejectionProof(protocol.ToolActionRequest(q), l.Generation, protocol.CodeInvalidAction)
	body := `{"error":{"code":"INVALID_ACTION","message":"x"}}`
	for _, tc := range []struct {
		name   string
		status int
		raw    string
		values []string
		op     CadenceOperation
		want   bool
	}{
		{"valid", 400, body, []string{good}, CadenceArm, true},
		{"old-server", 400, body, nil, CadenceArm, false},
		{"wrong-hash", 400, body, []string{"wrong"}, CadenceArm, false},
		{"two-proofs", 400, body, []string{good, good}, CadenceArm, false},
		{"wrong-status", 409, body, []string{good}, CadenceArm, false},
		{"wrong-code", 409, `{"error":{"code":"ACTION_BUSY","message":"x"}}`, []string{good}, CadenceArm, false},
		{"duplicate-code", 400, `{"error":{"code":"INVALID_ACTION","message":"x","code":"INVALID_ACTION"}}`, []string{good}, CadenceArm, false},
		{"release", 400, body, []string{good}, CadenceRelease, false},
		{"status", 400, body, []string{good}, CadenceStatus, false},
		{"cancel", 400, body, []string{good}, CadenceCancel, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var c CadenceTracker
			arm, _ := c.Begin(q, l)
			transportTicket := *arm
			transportTicket.Operation = tc.op
			h := http.Header{}
			for _, v := range tc.values {
				h.Add(protocol.FarmArmRejectedHeader, v)
			}
			err := decodeBoundFarmActionError(tc.status, []byte(tc.raw), h, transportTicket)
			if got := c.RejectArm(*arm, err); got != tc.want || c.Pending() == tc.want {
				t.Fatalf("got %t pending %t want %t", got, c.Pending(), tc.want)
			}
		})
	}
}
