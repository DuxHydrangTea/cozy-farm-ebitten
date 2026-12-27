package protocol

import (
	"fmt"
	"strings"
	"testing"
)

func TestM2InventoryPayloadsStrict(t *testing.T) {
	for _, tc := range []struct {
		kind    CommandType
		payload string
		valid   bool
	}{
		{CommandShip, `{"item_id":32,"quantity":1}`, true},
		{CommandShip, `{"item_id":0,"quantity":1}`, true}, // domain rejects unsellable seed
		{CommandShip, `{"item_id":28,"quantity":1}`, false},
		{CommandShip, `{"item_id":32,"quantity":0}`, false},
		{CommandShip, `{"item_id":32,"quantity":2147483648}`, false},
		{CommandShip, `{"item_id":32,"quantity":1,"coin":10}`, false},
		{CommandWithdrawShip, `{"item_id":32,"quantity":1,"farm_id":"foreign"}`, false},
		{CommandWarehouseDeposit, `{"warehouse_id":0,"row":0,"col":0,"item_id":0,"quantity":1}`, true},
		{CommandWarehouseDeposit, `{"row":0,"col":0,"item_id":0,"quantity":1}`, false},
		{CommandWarehouseWithdraw, `{"warehouse_id":1,"row":0,"col":0,"item_id":32,"quantity":1,"stored":123}`, false},
		{CommandFarmProcess, `{"recipe_id":0,"batches":10}`, true},
		{CommandFarmProcess, `{"recipe_id":3,"batches":1}`, false},
		{CommandFarmProcess, `{"recipe_id":0,"batches":11}`, false},
		{CommandCutFodder, `{}`, true},
		{CommandCutFodder, `{"quantity":100}`, false},
		{CommandStallMaterialSell, `{"row":0,"col":0,"quantity":1}`, true},
		{CommandStallMaterialSell, `{"row":0,"col":0,"quantity":1,"price":100}`, false},
		{CommandLegacyBatchStart, `{"kind":6,"row":0,"col":0}`, true},
		{CommandLegacyBatchSell, `{"kind":8,"row":0,"col":0}`, false},
		{CommandLegacyBatchSell, `{"kind":6,"row":0,"col":0,"due_minute":0}`, false},
	} {
		body := fmt.Sprintf(`{"request_id":"123e4567-e89b-42d3-a456-426614174000","expected_revision":0,"type":%q,"payload":%s}`, tc.kind, tc.payload)
		_, err := DecodeCommand(strings.NewReader(body))
		if (err == nil) != tc.valid {
			t.Fatalf("%s %s: %v", tc.kind, tc.payload, err)
		}
	}
}
