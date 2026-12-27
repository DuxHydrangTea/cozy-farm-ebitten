package protocol

import (
	"encoding/json"
	"testing"
)

func TestSocialStrictPayloads(t *testing.T) {
	cases := []struct {
		kind      CommandType
		good, bad string
	}{
		{CommandGardenDonate, `{"material":"wheat","quantity":100}`, `{"material":"wheat","quantity":100,"price":1}`},
		{CommandGardenClaim, `{}`, `{"reward":3}`},
		{CommandGardenInauguration, `{}`, `{"seen":true}`},
		{CommandResidentGreet, `{"resident_id":"lien"}`, `{"resident_id":"lien","time":1}`},
		{CommandResidentStory, `{"resident_id":"lien","milestone":0}`, `{"resident_id":"lien","milestone":-1}`},
		{CommandResidentGift, `{"resident_id":"lien","item_id":1}`, `{"resident_id":"lien","item_id":1,"quantity":0}`},
		{CommandResidentPin, `{"offer_id":"resident-order/abc/0","pinned":false}`, `{"offer_id":"resident-order/abc/0"}`},
		{CommandCollectionClaim, `{"milestone_id":"animals:25"}`, `{"milestone_id":"animals:25","nature_ready":true}`},
	}
	for _, c := range cases {
		if _, e := DecodeCommandPayload(CommandRequest{Type: c.kind, Payload: json.RawMessage(c.good)}); e != nil {
			t.Errorf("%s valid: %v", c.kind, e)
		}
		if _, e := DecodeCommandPayload(CommandRequest{Type: c.kind, Payload: json.RawMessage(c.bad)}); e == nil {
			t.Errorf("%s accepted invalid payload", c.kind)
		}
	}
}

func TestCollectionObserveStrictFixtureOnly(t *testing.T) {
	for _, s := range []string{`{"fixture_id":"central-cluster-a"}`, `{"fixture_id":"central-cluster-b"}`, `{"fixture_id":"meadow-gold"}`, `{"fixture_id":"garden-butterfly"}`} {
		if _, e := DecodeCommandPayload(CommandRequest{Type: CommandCollectionObserve, Payload: json.RawMessage(s)}); e != nil {
			t.Fatal(s, e)
		}
	}
	for _, s := range []string{`{"fixture_id":"unknown"}`, `{"fixture_id":"meadow-gold","nature_ready":true}`, `{"fixture_id":"meadow-gold","minute":420}`, `{"fixture_id":"meadow-gold","observation_id":"nature.flower-purple"}`, `{"fixture_id":"meadow-gold","fixture_id":"garden-butterfly"}`, `{"Fixture_ID":"meadow-gold"}`, `{"fixture_id":null}`} {
		if _, e := DecodeCommandPayload(CommandRequest{Type: CommandCollectionObserve, Payload: json.RawMessage(s)}); e == nil {
			t.Fatal("accepted", s)
		}
	}
}
