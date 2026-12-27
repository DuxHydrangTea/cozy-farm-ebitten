package protocol

import (
	"fmt"
	"strings"
	"testing"
)

func TestM2TownCommerceStrictPayloads(t *testing.T) {
	for _, tc := range []struct {
		kind CommandType
		raw  string
		ok   bool
	}{
		{CommandTownTrade, `{"mode":"buy","item_id":0,"quantity":2}`, true},
		{CommandTownTrade, `{"mode":"sell","item_id":32,"quantity":100}`, true},
		{CommandTownTrade, `{"mode":"buy","item_id":0,"quantity":2,"price":1}`, false},
		{CommandTownTrade, `{"mode":"gift","item_id":0,"quantity":1}`, false},
		{CommandLocalOrder, `{"sequence":0}`, true},
		{CommandLocalOrder, `{"sequence":null}`, false},
		{CommandResidentDelivery, `{"offer_id":"resident-order/lien/0"}`, true},
		{CommandResidentDelivery, `{"offer_id":"resident-order/lien/0","reward":100}`, false},
		{CommandMarketDeposit, `{"slot":0,"item_id":32,"quantity":100,"percent":110}`, true},
		{CommandMarketDeposit, `{"slot":0,"item_id":32,"quantity":100,"percent":120}`, false},
		{CommandMarketWithdraw, `{"slot":0,"quantity":1}`, true},
		{CommandMarketWithdraw, `{"slot":0,"quantity":1,"item_id":38}`, false},
		{CommandMarketReprice, `{"slot":4,"percent":100}`, false},
		{CommandMarketOpen, `{}`, true}, {CommandMarketClose, `{}`, true},
		{CommandMarketCollect, `{"quantity":1}`, false},
		{CommandFairEntry, `{"item_id":65}`, true},
		{CommandFairEntry, `{"item_id":65,"quantity":1}`, false},
		{CommandFairReturn, `{"day":7,"slot":0}`, true},
		{CommandFairReturn, `{"day":8,"slot":0}`, false},
		{CommandFairClaim, `{"day":7,"threshold":4}`, true},
		{CommandFairClaim, `{"day":7,"threshold":5}`, false},
		{CommandFairOrder, `{"coin":20}`, false},
	} {
		body := fmt.Sprintf(`{"request_id":"123e4567-e89b-42d3-a456-426614174000","expected_revision":0,"type":%q,"payload":%s}`, tc.kind, tc.raw)
		_, err := DecodeCommand(strings.NewReader(body))
		if (err == nil) != tc.ok {
			t.Fatalf("%s %s: %v", tc.kind, tc.raw, err)
		}
	}
}
