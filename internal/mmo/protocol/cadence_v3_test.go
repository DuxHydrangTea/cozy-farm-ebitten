package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

const v3RequestID = "00000000-0000-4000-8000-000000000013"

func TestFarmV3StrictActionAndHash(t *testing.T) {
	raw := `{"type":"tool_action_v3","op_seq":1,"generation":9,"op":"arm","request":{"request_id":"` + v3RequestID + `","expected_revision":2,"type":"harvest","payload":{"row":59,"col":94}}}`
	a, e := DecodeFarmV3Action([]byte(raw))
	if e != nil {
		t.Fatal(e)
	}
	h, e := ToolIntentHash(a.Request)
	if e != nil {
		t.Fatal(e)
	}
	// Exact cadence-v1 canonical bytes are the existing durable contract.
	const want = "sha256:b2530f95058b31457a79a7f176c32d1ef90478c7be375ab2654ee369ea80e8e7"
	if got := ToolIntentHashText(h); got != want {
		t.Fatalf("hash %s", got)
	}
	for _, bad := range []string{
		strings.Replace(raw, `"op_seq":1`, `"op_seq":0`, 1),
		strings.Replace(raw, `"op_seq":1`, `"op_seq":1,"op_seq":2`, 1),
		strings.Replace(raw, `"op_seq":1`, `"Op_seq":1`, 1),
		strings.Replace(raw, `"generation":9`, `"generation":null`, 1),
		strings.Replace(raw, `"op":"arm"`, `"op":"harvest"`, 1),
		strings.Replace(raw, `"op":"arm"`, `"op":"arm","owner_id":"spoof"`, 1),
		strings.Replace(raw, `"row":59`, `"row":59,"row":60`, 1),
		strings.Replace(raw, `"row":59`, `"row":59,"yield":99999`, 1),
		raw + " {}", strings.Repeat(" ", MaxFarmV3ActionBytes) + raw,
	} {
		if _, e := DecodeFarmV3Action([]byte(bad)); e == nil {
			t.Fatalf("accepted malformed action %q", bad)
		}
	}
}
func TestFarmV3StrictEventUnion(t *testing.T) {
	zero := int64(0)
	gen := uint64(0)
	v := FarmV3Event{Type: FarmV3AckType, EventSeq: 1, OpSeq: 1, Generation: 9, RequestID: v3RequestID, ExpectedRevision: &zero, AckGeneration: &gen, Phase: ActionNotPending, ServerTime: "2026-12-30T07:00:00Z"}
	raw, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = DecodeFarmV3Event(raw); e != nil {
		t.Fatal(e, string(raw))
	}
	s := string(raw)
	for _, bad := range []string{
		strings.Replace(s, `"ack_generation":0,`, "", 1),
		strings.Replace(s, `"event_seq":1`, `"event_seq":1,"event_seq":2`, 1),
		strings.Replace(s, `"event_seq":1`, `"event_seq":0`, 1),
		strings.Replace(s, `"phase":"not_pending"`, `"phase":"not_pending","impact_at":""`, 1),
		strings.Replace(s, `"phase":"not_pending"`, `"phase":"not_pending","receipt_b64":"AA=="`, 1),
		strings.Replace(s, `"phase":"not_pending"`, `"phase":"not_pending","expected_revision":3`, 1),
		strings.Replace(s, `"generation":9`, `"Generation":9`, 1),
	} {
		if _, e := DecodeFarmV3Event([]byte(bad)); e == nil {
			t.Fatalf("accepted malformed event %q", bad)
		}
	}
}
