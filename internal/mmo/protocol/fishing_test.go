package protocol

import (
	"strings"
	"testing"
)

func TestFishingStrictWireRequests(t *testing.T) {
	id := "10000000-0000-4000-8000-000000000001"
	start := `{"request_id":"` + id + `","expected_revision":0,"mode":"easy"}`
	if _, e := DecodeFishingStart(strings.NewReader(start)); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{strings.Replace(start, `"mode":"easy"`, `"mode":"easy","seed":1`, 1), strings.Replace(start, `"mode":"easy"`, `"mode":"easy","mode":"standard"`, 1), strings.Replace(start, `"mode":"easy"`, `"Mode":"easy"`, 1), strings.Replace(start, `"expected_revision":0`, `"expected_revision":-1`, 1), start + `{}`, strings.Replace(start, `"easy"`, `null`, 1)} {
		if _, e := DecodeFishingStart(strings.NewReader(bad)); e == nil {
			t.Fatal("accepted", bad)
		}
	}
	input := `{"start_request_id":"` + id + `","generation":1,"seq":1,"down":false}`
	if _, e := DecodeFishingInput(strings.NewReader(input)); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{strings.Replace(input, `"seq":1`, `"seq":0`, 1), strings.Replace(input, `"generation":1`, `"generation":0`, 1), strings.Replace(input, `"down":false`, `"down":false,"elapsed":10`, 1), strings.Replace(input, `"down":false`, `"down":null`, 1)} {
		if _, e := DecodeFishingInput(strings.NewReader(bad)); e == nil {
			t.Fatal("accepted", bad)
		}
	}
	action := `{"request_id":"` + id + `","expected_revision":0,"action":"introduce","cast_id":0,"confirm":true}`
	if _, e := DecodeFishingAction(strings.NewReader(action)); e != nil {
		t.Fatal(e)
	}
	if _, e := DecodeFishingAction(strings.NewReader(strings.Replace(action, `"confirm":true`, `"confirm":false`, 1))); e == nil {
		t.Fatal("unconfirmed intro")
	}
}
