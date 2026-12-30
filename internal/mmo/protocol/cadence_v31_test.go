package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFarmV31StrictNegotiatedWire(t *testing.T) {
	hash := "sha256:" + strings.Repeat("a", 64)
	action := `{"type":"tool_action_v3","op_seq":1,"generation":9,"op":"arm","request":{"request_id":"00000000-0000-4000-8000-000000000013","expected_revision":2,"type":"harvest","payload":{"row":59,"col":94}},"base_view_hash":"` + hash + `"}`
	a, e := DecodeFarmV31Action([]byte(action))
	if e != nil || a.BaseViewHash != hash {
		t.Fatal("v31 action", e)
	}
	if _, e = DecodeFarmV3Action([]byte(action)); e == nil {
		t.Fatal("legacy accepted delta field")
	}
	if _, e = DecodeFarmV31Action([]byte(strings.Replace(action, hash, "bad", 1))); e == nil {
		t.Fatal("invalid base hash")
	}
	base, rev := int64(2), int64(3)
	schema, projection := 12, 1
	nature, bound := false, true
	v := FarmV3Event{Type: FarmV3CommittedType, EventSeq: 1, Generation: 9, RequestID: a.Request.RequestID, FarmID: "f", RequestHash: hash, BaseRevision: &base, Revision: &rev, ServerTime: "2026-12-30T08:00:00Z", ReceiptB64: "AA==", PatchMode: "delta_v1", SchemaVersion: &schema, ProjectionVersion: &projection, ContentDigest: strings.Repeat("b", 64), LastSimulatedAt: "2026-12-30T08:00:00Z", NatureReady: &nature, ModeCommandsBound: &bound, BaseViewHash: hash, ResultViewHash: hash, Patch: json.RawMessage(`{"ops":[]}`)}
	raw, _ := json.Marshal(v)
	if _, e = DecodeFarmV31Event(raw); e != nil {
		t.Fatal("valid v31", e)
	}
	if _, e = DecodeFarmV3Event(raw); e == nil {
		t.Fatal("v3.0 accepted delta")
	}
	for name, mutate := range map[string]func(*FarmV3Event){
		"replay op":               func(v *FarmV3Event) { v.OpSeq = 1 },
		"wrong projection":        func(v *FarmV3Event) { n := 2; v.ProjectionVersion = &n },
		"no cursor":               func(v *FarmV3Event) { v.LastSimulatedAt = "" },
		"no metadata":             func(v *FarmV3Event) { v.NatureReady = nil },
		"receipt-only with patch": func(v *FarmV3Event) { v.PatchMode = "receipt_only"; v.Reason = "no_base" },
	} {
		t.Run(name, func(t *testing.T) {
			v := v
			mutate(&v)
			raw, _ := json.Marshal(v)
			if _, e := DecodeFarmV31Event(raw); e == nil {
				t.Fatal("invalid delta union")
			}
		})
	}
}
