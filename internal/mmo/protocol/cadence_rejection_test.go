package protocol

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestFarmArmRejectionProofBindsImmutableRequest(t *testing.T) {
	q := ToolActionRequest{RequestID: "00000000-0000-4000-8000-000000000001", ExpectedRevision: 3, Type: CommandSow, Payload: json.RawMessage(`{ "row": 59, "col": 94, "crop_id": 0 }`)}
	p := FarmArmRejectionProof(q, 9007199254740997, CodeInvalidAction)
	raw, err := json.Marshal(q)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := DecodeToolAction(bytes.NewReader(raw))
	if err != nil || len(p) != 64 || FarmArmRejectionProof(wire, 9007199254740997, CodeInvalidAction) != p {
		t.Fatal("exact transmitted intent mismatch", err)
	}
	for _, mut := range []func(*ToolActionRequest){
		func(v *ToolActionRequest) { v.RequestID = "00000000-0000-4000-8000-000000000002" },
		func(v *ToolActionRequest) { v.ExpectedRevision++ },
		func(v *ToolActionRequest) { v.Payload = json.RawMessage(`{"row":59,"col":95,"crop_id":0}`) },
	} {
		v := q
		mut(&v)
		if FarmArmRejectionProof(v, 9007199254740997, CodeInvalidAction) == p {
			t.Fatal("proof did not bind intent")
		}
	}
	if FarmArmRejectionProof(q, 9007199254740998, CodeInvalidAction) == p || FarmArmRejectionProof(q, 0, CodeInvalidAction) != "" || FarmArmRejectionProof(q, 9007199254740997, CodeUnavailable) != "" || FarmArmRejectionProof(q, 9007199254740997, CodeActionBusy) == p {
		t.Fatal("proof scope/code mismatch")
	}
}
