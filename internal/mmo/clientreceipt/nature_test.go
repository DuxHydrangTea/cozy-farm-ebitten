package clientreceipt

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	"encoding/json"
	"fmt"
	"testing"
)

func TestNatureTypedReceiptValidation(t *testing.T) {
	p := json.RawMessage(`{"fixture_id":"meadow-gold"}`)
	good := json.RawMessage(`{"affected":1,"social":{"fixture_id":"meadow-gold","observation_id":"nature.flower-purple"}}`)
	if _, e := Validate(protocol.CommandCollectionObserve, p, good); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{`{"affected":1,"social":{"fixture_id":"meadow-gold","observation_id":"nature.butterfly"}}`, `{"affected":1,"quantity":1,"social":{"fixture_id":"meadow-gold","observation_id":"nature.flower-purple"}}`, `{"affected":1,"social":{"fixture_id":"meadow-gold","observation_id":"nature.flower-purple","coin_delta":300}}`, `{"affected":1,"social":{"fixture_id":"garden-butterfly","observation_id":"nature.butterfly"}}`} {
		if _, e := Validate(protocol.CommandCollectionObserve, p, json.RawMessage(bad)); e == nil {
			t.Fatal(bad)
		}
	}
	for tier, coins := range map[string]int{"nature:25": 300, "nature:50": 500, "nature:100": 1000} {
		p := json.RawMessage(fmt.Sprintf(`{"milestone_id":%q}`, tier))
		good := json.RawMessage(fmt.Sprintf(`{"affected":1,"social":{"milestone_id":%q,"coin_delta":%d}}`, tier, coins))
		if _, e := Validate(protocol.CommandCollectionClaim, p, good); e != nil {
			t.Fatal(e)
		}
	}
}
