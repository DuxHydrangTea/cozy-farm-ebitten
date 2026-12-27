package clientreceipt

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestActualCommittedInventoryReceipts(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC)
	f, err := domain.NewFarm(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	s, err := domain.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	item := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[item] = 250
	s.Player = s.Objects[1].Door().Center()
	f.Data, err = json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	run := func(kind protocol.CommandType, p string) {
		t.Helper()
		next, res, e := domain.Execute(ctx, f, now, domain.Command{Type: string(kind), Payload: json.RawMessage(p)})
		if e != nil {
			t.Fatalf("%s: %v", kind, e)
		}
		raw, e := json.Marshal(res)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = Validate(kind, json.RawMessage(p), raw); e != nil {
			t.Fatalf("actual %s: %s: %v", kind, raw, e)
		}
		f = next
	}
	run(protocol.CommandShip, fmt.Sprintf(`{"item_id":%d,"quantity":100}`, item))
	run(protocol.CommandWithdrawShip, fmt.Sprintf(`{"item_id":%d,"quantity":50}`, item))
	o := s.Objects[1]
	run(protocol.CommandWarehouseDeposit, fmt.Sprintf(`{"warehouse_id":%d,"row":%d,"col":%d,"item_id":%d,"quantity":50}`, o.WarehouseID, o.Foot.Row, o.Foot.Col, item))
	s, err = domain.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	o = s.Objects[1]
	run(protocol.CommandWarehouseWithdraw, fmt.Sprintf(`{"warehouse_id":%d,"row":%d,"col":%d,"item_id":%d,"quantity":50}`, o.WarehouseID, o.Foot.Row, o.Foot.Col, item))
	run(protocol.CommandFarmProcess, `{"recipe_id":1,"batches":2}`)
	run(protocol.CommandCutFodder, `{}`)
}
func TestRejectFalseInventorySuccess(t *testing.T) {
	const payload = `{"item_id":32,"quantity":100}`
	cases := []string{
		`{}`,
		`{"affected":0,"item_id":32,"quantity":100,"inventory":{"bag":[{"item_id":32,"delta":-100}],"shipping_delta":100}}`,
		`{"affected":1,"item_id":32,"quantity":100,"inventory":{"bag":[{"item_id":32,"delta":-100}],"shipping_delta":100,"coin_delta":1}}`,
		`{"affected":1,"item_id":32,"quantity":100,"inventory":{"bag":[{"item_id":32,"delta":100}],"shipping_delta":100}}`,
		`{"affected":1,"item_id":32,"quantity":100,"inventory":{"bag":[{"item_id":32,"delta":-100}],"shipping_delta":100},"tree":null}`,
		`{"affected":1,"item_id":32,"quantity":100,"inventory":{"bag":[{"item_id":32,"delta":-100}],"shipping_delta":100,"shipping_delta":100}}`,
		`{"affected":1,"item_id":32,"quantity":100,"inventory":{"Bag":[{"item_id":32,"delta":-100}],"shipping_delta":100}}`,
		`{"affected":1,"item_id":32,"quantity":100,"inventory":{"bag":[{"item_id":32,"delta":-100}],"shipping_delta":100,"coin_delta":0}}`,
		`{"affected":1,"item_id":33,"quantity":100,"inventory":{"bag":[{"item_id":33,"delta":-100}],"shipping_delta":100}}`,
	}
	for _, raw := range cases {
		if _, e := Validate(protocol.CommandShip, json.RawMessage(payload), json.RawMessage(raw)); e == nil {
			t.Fatalf("false success accepted: %s", raw)
		}
	}
	if _, e := Validate(protocol.CommandShip, json.RawMessage(payload), json.RawMessage(`{"affected":1,"item_id":32,"quantity":100,"inventory":{"bag":[{"item_id":32,"delta":-100}],"shipping_delta":100}}`)); e != nil {
		t.Fatal(e)
	}
}
func TestFieldAndLivestockWire(t *testing.T) {
	cases := []struct {
		kind         protocol.CommandType
		payload, raw string
		valid        bool
	}{
		{protocol.CommandSow, `{"row":1,"col":2,"crop_id":0}`, `{"affected":1}`, true},
		{protocol.CommandHarvest, `{"row":1,"col":2}`, `{"affected":1,"item_id":32,"quantity":100}`, true},
		{protocol.CommandHarvest, `{"row":1,"col":2}`, `{"affected":1,"item_id":0,"quantity":100}`, false},
		{protocol.CommandWaterPattern, `{"row":1,"col":2,"charge":1}`, `{"affected":4}`, false},
		{protocol.CommandPenFeed, `{"row":1,"col":2,"pen_id":0}`, `{"affected":1,"quantity":4,"livestock":{"feed_delta":4,"feed_after":4,"stored_left":0}}`, true},
		{protocol.CommandPenCollect, `{"row":1,"col":2,"pen_id":0}`, `{"affected":1,"quantity":10,"item_id":65,"livestock":{"items":[{"item_id":65,"quantity":10}],"stored_left":0}}`, true},
		{protocol.CommandPenCollect, `{"row":1,"col":2,"pen_id":0}`, `{"affected":1,"quantity":10,"item_id":65,"livestock":{"items":[{"item_id":65,"quantity":9}],"stored_left":0}}`, false},
		{protocol.CommandPenFeed, `{"row":1,"col":2,"pen_id":0}`, `{"affected":1,"quantity":4,"livestock":{"feed_delta":4,"feed_after":4}}`, false},
		{protocol.CommandBuildAcquire, `{"kind":3}`, `{"affected":1}`, false},
	}
	for _, c := range cases {
		_, e := Validate(c.kind, json.RawMessage(c.payload), json.RawMessage(c.raw))
		if (e == nil) != c.valid {
			t.Fatalf("%s %s: %v", c.kind, c.raw, e)
		}
	}
}

func TestActualCommittedFieldAndPenReceipts(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 14, 0, 0, 0, time.UTC)
	f, err := domain.NewFarm(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	s, err := domain.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	run := func(kind protocol.CommandType, p string) {
		t.Helper()
		next, res, e := domain.Execute(ctx, f, now, domain.Command{Type: string(kind), Payload: json.RawMessage(p)})
		if e != nil {
			t.Fatalf("%s: %v", kind, e)
		}
		raw, e := json.Marshal(res)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = Validate(kind, json.RawMessage(p), raw); e != nil {
			t.Fatalf("actual %s: %s: %v", kind, raw, e)
		}
		f = next
	}
	var cell r.Cell
	found := false
	for row := 55; row < 64 && !found; row++ {
		for col := 89; col < 98; col++ {
			q := r.At(row, col)
			dx, dy := q.Center().X-s.Player.X, q.Center().Y-s.Player.Y
			if dx*dx+dy*dy <= 64*64 && s.CanCultivate(q) {
				cell = q
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no legal starter field")
	}
	s.Fields[cell.ID()] = r.Plot{Planted: true, Crop: r.CropWheat, Growth: 1, Moist: 10}
	f.Data, err = json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	run(protocol.CommandHarvest, fmt.Sprintf(`{"row":%d,"col":%d}`, cell.Row, cell.Col))
	s, err = domain.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	for i, o := range s.Objects {
		if o.Kind == r.Coop {
			s.Player = o.Door().Center()
			s.Objects[i].Herd[0].Goods = 10
			s.Objects[i].LegacyGoods = 3
			f.Data, err = json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			p := fmt.Sprintf(`{"row":%d,"col":%d,"pen_id":0}`, o.Foot.Row, o.Foot.Col)
			run(protocol.CommandPenCollect, p)
			run(protocol.CommandPenFeedNext, p)
			return
		}
	}
	t.Fatal("no starter coop")
}
