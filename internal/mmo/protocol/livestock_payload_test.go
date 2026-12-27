package protocol

import (
	"encoding/json"
	"testing"
)

func TestM2LivestockStrictPayloads(t *testing.T) {
	for _, v := range []struct {
		kind CommandType
		raw  string
	}{
		{CommandPenFeed, `{"row":65,"col":105,"pen_id":0}`},
		{CommandPenFeedNext, `{"pen_id":2,"row":65,"col":105}`},
		{CommandPenCollect, `{"row":65,"col":105,"pen_id":1}`},
		{CommandHiveCollect, `{"row":75,"col":110,"hive_id":1}`},
		{CommandHiveUpgrade, `{"row":75,"col":110,"hive_id":2}`},
	} {
		if _, err := DecodeCommandPayload(CommandRequest{Type: v.kind, Payload: json.RawMessage(v.raw)}); err != nil {
			t.Fatal(v.kind, err)
		}
	}
	for _, v := range []struct {
		kind CommandType
		raw  string
	}{
		{CommandPenFeed, `{"row":65,"col":105}`},
		{CommandPenFeed, `{"row":65,"col":105,"pen_id":null}`},
		{CommandPenFeed, `{"row":65,"col":105,"pen_id":-1}`},
		{CommandPenFeed, `{"row":65,"col":105,"pen_id":1.5}`},
		{CommandPenFeed, `{"row":65,"col":105,"pen_id":18446744073709551616}`},
		{CommandPenFeed, `{"row":128,"col":105,"pen_id":0}`},
		{CommandPenFeed, `{"row":65,"col":105,"pen_id":0,"quantity":999}`},
		{CommandPenCollect, `{"row":65,"col":105,"pen_id":0,"herd":[]}`},
		{CommandPenCollect, `{"row":65,"col":105,"pen_id":0,"pen_id":1}`},
		{CommandHiveCollect, `{"row":75,"col":110,"hive_id":0}`},
		{CommandHiveCollect, `{"row":75,"col":110,"hive_id":1,"honey":999}`},
		{CommandHiveUpgrade, `{"row":75,"col":110,"hive_id":1,"price":0}`},
		{CommandHiveUpgrade, `{"row":75,"col":110,"hive_id":1,"clock":0}`},
	} {
		if _, err := DecodeCommandPayload(CommandRequest{Type: v.kind, Payload: json.RawMessage(v.raw)}); err == nil {
			t.Fatal("unsafe payload accepted", v.kind, v.raw)
		}
	}
}
