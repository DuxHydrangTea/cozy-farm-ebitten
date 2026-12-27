package protocol

import (
	"encoding/json"
	"testing"
)

func TestPenHiveMutationPayloadsStrict(t *testing.T) {
	valid := []struct {
		kind CommandType
		raw  string
	}{
		{CommandPenBuy, `{"row":65,"col":105,"pen_id":0}`},
		{CommandPenUpgrade, `{"row":65,"col":105,"pen_id":9}`},
		{CommandPenConvert, `{"row":65,"col":105,"pen_id":0,"confirm":true}`},
		{CommandPenRetire, `{"row":65,"col":105,"pen_id":9,"animal_id":12,"confirm":true}`},
		{CommandHiveBuy, `{}`},
		{CommandHivePlace, `{"row":75,"col":110}`},
		{CommandHiveMove, `{"hive_id":1,"from":{"row":75,"col":110},"to":{"row":76,"col":110}}`},
		{CommandHiveReturn, `{"hive_id":1,"row":75,"col":110,"confirm":true}`},
	}
	for _, v := range valid {
		if _, err := DecodeCommandPayload(CommandRequest{Type: v.kind, Payload: json.RawMessage(v.raw)}); err != nil {
			t.Fatalf("%s: %v", v.kind, err)
		}
	}
	invalid := []struct {
		kind CommandType
		raw  string
	}{
		{CommandPenBuy, `{"row":65,"col":105,"pen_id":0,"coin":1}`},
		{CommandPenBuy, `{"row":65,"col":105}`},
		{CommandPenUpgrade, `{"row":65,"col":105,"pen_id":9,"level":3}`},
		{CommandPenConvert, `{"row":65,"col":105,"pen_id":0,"confirm":false}`},
		{CommandPenConvert, `{"row":65,"col":105,"pen_id":0,"confirm":true,"stock":999}`},
		{CommandPenRetire, `{"row":65,"col":105,"pen_id":9,"animal_id":2147483648,"confirm":true}`},
		{CommandPenRetire, `{"row":65,"col":105,"pen_id":9,"animal_id":12,"confirm":false}`},
		{CommandHiveBuy, `{"quantity":1}`},
		{CommandHivePlace, `{"row":75,"col":110,"hive_id":1}`},
		{CommandHiveMove, `{"hive_id":0,"from":{"row":75,"col":110},"to":{"row":76,"col":110}}`},
		{CommandHiveMove, `{"hive_id":1,"from":{"row":75,"col":110},"to":{"row":76,"col":110,"honey":0}}`},
		{CommandHiveReturn, `{"hive_id":1,"row":75,"col":110,"confirm":null}`},
	}
	for _, v := range invalid {
		if _, err := DecodeCommandPayload(CommandRequest{Type: v.kind, Payload: json.RawMessage(v.raw)}); err == nil {
			t.Fatalf("accepted %s %s", v.kind, v.raw)
		}
	}
}
