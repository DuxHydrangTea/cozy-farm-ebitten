package protocol

import (
	"encoding/json"
	"testing"
)

func TestForgeFurnitureKitchenStrictPayloads(t *testing.T) {
	good := []struct {
		kind CommandType
		raw  string
	}{
		{CommandForgeUpgrade, `{"tool":"hoe"}`},
		{CommandFurnitureBuy, `{"decor":"interior.chair"}`},
		{CommandFurniturePlace, `{"decor":"interior.chair","x":48,"y":84}`},
		{CommandFurnitureMove, `{"target":{"placement_id":2,"decor":"interior.chair","x":48,"y":84},"to":{"x":64,"y":80}}`},
		{CommandFurnitureReclaim, `{"target":{"placement_id":2,"decor":"interior.chair","x":48,"y":84},"confirm":true}`},
		{CommandKitchenStart, `{"recipe_id":"salad","choices":[33,33],"batches":1}`},
		{CommandKitchenCollect, `{"job_id":1}`},
	}
	for _, v := range good {
		if _, err := DecodeCommandPayload(CommandRequest{Type: v.kind, Payload: json.RawMessage(v.raw)}); err != nil {
			t.Fatal(v.kind, err)
		}
	}
	bad := []struct {
		kind CommandType
		raw  string
	}{
		{CommandForgeUpgrade, `{"tool":"axe","price":0}`},
		{CommandForgeUpgrade, `{"tool":"water"}`},
		{CommandFurnitureBuy, `{"decor":"interior.chair","quantity":1}`},
		{CommandFurniturePlace, `{"decor":"interior.chair","x":-1,"y":80}`},
		{CommandFurniturePlace, `{"decor":"interior.chair","x":2147483648,"y":80}`},
		{CommandFurnitureMove, `{"target":{"placement_id":2,"decor":"interior.chair","x":48,"y":84},"to":{"x":64,"y":80,"price":0}}`},
		{CommandFurnitureReclaim, `{"target":{"placement_id":2,"decor":"interior.chair","x":48,"y":84},"confirm":false}`},
		{CommandKitchenStart, `{"recipe_id":"salad","choices":[33],"batches":1}`},
		{CommandKitchenStart, `{"recipe_id":"salad","choices":[33,null],"batches":1}`},
		{CommandKitchenStart, `{"recipe_id":"salad","choices":[33,33],"batches":11}`},
		{CommandKitchenStart, `{"recipe_id":"salad","choices":[33,33],"batches":1,"output":999}`},
		{CommandKitchenCollect, `{"job_id":0}`},
	}
	for _, v := range bad {
		if _, err := DecodeCommandPayload(CommandRequest{Type: v.kind, Payload: json.RawMessage(v.raw)}); err == nil {
			t.Fatal(v.kind, v.raw)
		}
	}
}
