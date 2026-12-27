package protocol

import (
	"strings"
	"testing"
)

func TestToolActionStrictIntentDTO(t *testing.T) {
	const prefix = `{"request_id":"00000000-0000-4000-8000-000000000001","expected_revision":0,"type":"water","payload":`
	good := prefix + `{"row":59,"col":94}}`
	if _, err := DecodeToolAction(strings.NewReader(good)); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		`{"row":59,"col":94,"charge":4}`, `{"row":59,"col":94,"hold_ms":1600}`,
		`{"row":59,"col":94,"pose":{"x":1,"y":1}}`, `{"row":59,"row":60,"col":94}`,
		`{"row":null,"col":94}`, `{"Row":59,"col":94}`, `{"col":94}`, `{"row":128,"col":94}`,
		`{"row":59,"col":94,"crop_id":0}`, `{"row":59,"col":94,"timestamp":"2026-01-01"}`,
	} {
		if _, err := DecodeToolAction(strings.NewReader(prefix + p + "}")); err == nil {
			t.Fatal("forged payload", p)
		}
	}
	for _, bad := range []string{strings.Replace(good, `"water"`, `"water_pattern"`, 1), strings.Replace(good, `"expected_revision":0`, `"expected_revision":-1`, 1), strings.Replace(good, `"payload":`, `"generation":1,"payload":`, 1)} {
		if _, err := DecodeToolAction(strings.NewReader(bad)); err == nil {
			t.Fatal("accepted bad envelope")
		}
	}
}
