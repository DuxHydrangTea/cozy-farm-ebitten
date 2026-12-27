package protocol

import (
	"encoding/json"
	"fmt"
	"testing"
)

func serviceTestRef(kind int, station string) string {
	return fmt.Sprintf(`{"kind":%d,"row":60,"col":90,"sub_row":0,"sub_col":0,"object_id":0,"station_id":%q}`, kind, station)
}
func TestM2ServiceStrictPayloads(t *testing.T) {
	silo, glass, mill, station := serviceTestRef(26, ""), serviceTestRef(5, ""), serviceTestRef(6, ""), serviceTestRef(6, "station:1")
	for _, v := range []struct {
		kind CommandType
		raw  string
	}{
		{CommandSiloDeposit, `{"target":` + silo + `,"quantity":3}`},
		{CommandSiloWithdraw, `{"target":` + silo + `,"quantity":1}`},
		{CommandSiloToggleAuto, `{"target":` + silo + `}`},
		{CommandGreenhouseSeed, `{"target":` + glass + `,"crop_id":0}`},
		{CommandStationStart, `{"target":` + mill + `,"recipe_kind":0,"crop_id":22,"batches":2}`},
		{CommandStationCollect, `{"target":` + station + `,"job_id":1}`},
		{CommandWateringUpgrade, `{}`},
	} {
		if _, err := DecodeCommandPayload(CommandRequest{Type: v.kind, Payload: json.RawMessage(v.raw)}); err != nil {
			t.Fatal(v.kind, err)
		}
	}
	for _, v := range []struct {
		kind CommandType
		raw  string
	}{
		{CommandSiloDeposit, `{"target":` + silo + `,"quantity":0}`},
		{CommandSiloDeposit, `{"target":` + silo + `,"quantity":2147483648}`},
		{CommandSiloDeposit, `{"target":` + glass + `,"quantity":1}`},
		{CommandSiloToggleAuto, `{"target":` + silo + `,"auto":true}`},
		{CommandSiloWithdraw, `{"target":` + silo + `,"quantity":1,"reserve":999}`},
		{CommandGreenhouseSeed, `{"target":` + glass + `,"crop_id":28}`},
		{CommandGreenhouseSeed, `{"target":` + glass + `,"crop_id":0,"give":999}`},
		{CommandStationStart, `{"target":` + mill + `,"recipe_kind":2,"crop_id":22,"batches":1}`},
		{CommandStationStart, `{"target":` + mill + `,"recipe_kind":0,"crop_id":22,"batches":11}`},
		{CommandStationStart, `{"target":` + mill + `,"recipe_kind":0,"crop_id":22,"batches":1,"ready_minute":0}`},
		{CommandStationCollect, `{"target":` + mill + `,"job_id":1}`},
		{CommandStationCollect, `{"target":` + station + `,"job_id":0}`},
		{CommandStationCollect, `{"target":` + station + `,"job_id":1,"outputs":[]}`},
		{CommandWateringUpgrade, `{"level":4}`},
	} {
		if _, err := DecodeCommandPayload(CommandRequest{Type: v.kind, Payload: json.RawMessage(v.raw)}); err == nil {
			t.Fatal("unsafe payload accepted", v.kind, v.raw)
		}
	}
}
