package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func serviceFixture(t *testing.T, k r.Kind) (*r.State, protocol.BuildingRef) {
	t.Helper()
	s := decoded(t, fresh(t))
	s.Coins = 100000
	s.Acquire(k, false)
	o := inventoryPlaceFixture(t, s, k)
	ref := buildingRef(o)
	i := s.Index(o.Foot)
	if !s.FarmServiceAtDoor(i) {
		t.Fatal("fixture service door not reachable", k)
	}
	return s, ref
}
func serviceObject(s *r.State, ref protocol.BuildingRef) r.Object {
	return s.Objects[s.Index(r.At(ref.Row, ref.Col))]
}

func TestM2ServiceSiloExactTransferAndAuto(t *testing.T) {
	s, ref := serviceFixture(t, r.Silo)
	if s.Silo == nil {
		t.Fatal("missing silo reserve")
	}
	s.Economy.Bag[r.RationItem] = 12
	f := fieldSnapshot(t, s)
	p := protocol.SiloTransferPayload{Target: ref, Quantity: 5}
	wrong := p
	wrong.Target.Col++
	rejectField(t, f, epoch, "silo_deposit", buildJSON(t, wrong), ErrInvalidAction)
	wrong = p
	wrong.Quantity = 13
	rejectField(t, f, epoch, "silo_deposit", buildJSON(t, wrong), ErrInvalidAction)
	f, res := action(t, f, epoch, "silo_deposit", buildJSON(t, p))
	s = decoded(t, f)
	if res.Service == nil || res.Service.Reserve == nil || *res.Service.Reserve != 5 || res.Service.ReserveDelta != 5 || res.Service.Bag[0] != (InventoryItemDelta{ItemID: int(r.RationItem), Delta: -5}) || s.Silo.Rations != 5 || s.BagQty(r.RationItem) != 7 {
		t.Fatal("silo deposit", res)
	}
	p.Quantity = 3
	f, res = action(t, f, epoch, "silo_withdraw", buildJSON(t, p))
	s = decoded(t, f)
	if res.Service.ReserveDelta != -3 || *res.Service.Reserve != 2 || res.Service.Bag[0].Delta != 3 || s.Silo.Rations != 2 || s.BagQty(r.RationItem) != 10 {
		t.Fatal("silo withdraw", res)
	}
	auto := s.Silo.Auto
	f, res = action(t, f, epoch, "silo_toggle_auto", buildJSON(t, protocol.SiloTogglePayload{Target: ref}))
	s = decoded(t, f)
	if res.Service.Auto == nil || *res.Service.Auto == auto || s.Silo.Auto == auto || s.Silo.Rations != 2 || s.BagQty(r.RationItem) != 10 {
		t.Fatal("silo toggle", res)
	}
	s.Economy.Bag = map[r.FarmItem]int{r.RationItem: r.BagSlots * s.ItemStackLimit(r.RationItem)}
	full := fieldSnapshot(t, s)
	p.Quantity = 1
	rejectField(t, full, epoch, "silo_withdraw", buildJSON(t, p), ErrBagFull)
	s.Player = r.StarterPosition().Center()
	far := fieldSnapshot(t, s)
	rejectField(t, far, epoch, "silo_toggle_auto", buildJSON(t, protocol.SiloTogglePayload{Target: ref}), ErrInvalidAction)
}

func TestM2ServiceGreenhouseV12WholeLotFreedSlot(t *testing.T) {
	s, ref := serviceFixture(t, r.Glass)
	item, seed := r.ProduceItem(r.CropWheat), r.SeedItem(r.CropWheat)
	s.Economy.Bag = map[r.FarmItem]int{item: 101, r.RationItem: 35 * s.ItemStackLimit(r.RationItem)}
	p := protocol.GreenhouseSeedPayload{Target: ref, CropID: uint8(r.CropWheat)}
	f := fieldSnapshot(t, s)
	rejectField(t, f, epoch, "greenhouse_seed", buildJSON(t, p), ErrBagFull)
	s.Economy.Bag[item] = 100
	f = fieldSnapshot(t, s)
	coins, stored := s.Coins, serviceObject(s, ref).Stored
	f, res := action(t, f, epoch, "greenhouse_seed", buildJSON(t, p))
	s = decoded(t, f)
	if res.Service == nil || res.Quantity != 2 || res.ItemID == nil || *res.ItemID != int(seed) || len(res.Service.Bag) != 2 || res.Service.Bag[0].Delta != -100 || res.Service.Bag[1].Delta != 2 || s.BagQty(item) != 0 || s.BagQty(seed) != 2 || s.Coins != coins || serviceObject(s, ref).Stored != stored {
		t.Fatal("V12 greenhouse conversion", res)
	}
	rejectField(t, f, epoch, "greenhouse_seed", buildJSON(t, p), ErrInvalidAction)
	wrong := p
	wrong.Target.Row--
	rejectField(t, f, epoch, "greenhouse_seed", buildJSON(t, wrong), ErrInvalidAction)
}

func TestM2ServiceTimedStationV12QueueAndHeldOutput(t *testing.T) {
	s, ref := serviceFixture(t, r.Mill)
	berry, apple := r.ProduceItem(r.CropPurpleBerry), r.ProduceItem(r.CropApple)
	s.Economy.Bag = map[r.FarmItem]int{berry: 320, apple: 60}
	p := protocol.StationStartPayload{Target: ref, RecipeKind: 0, CropID: uint8(r.CropPurpleBerry), Batches: 2}
	f := fieldSnapshot(t, s)
	baseMinute := s.Minutes
	f, res := action(t, f, epoch, "station_start", buildJSON(t, p))
	s = decoded(t, f)
	if res.Service == nil || res.Service.Ref == nil || res.Service.Ref.StationID == "" || res.Service.Job == nil || res.Service.Job.Batches != 2 || res.Service.Job.StartMinute != baseMinute+1 || res.Service.Job.ReadyMinute != baseMinute+121 || res.Service.Job.PendingOutputs[0] != (ResultItem{ItemID: int(r.BerryJamItem), Quantity: 2}) || res.Service.Bag[0].Delta != -320 || s.BagQty(berry) != 0 || s.BagQty(r.BerryJamItem) != 0 {
		t.Fatal("station escrow not exact", res)
	}
	current := *res.Service.Ref
	first := res.Service.Job
	rejectField(t, f, epoch, "station_start", buildJSON(t, p), ErrInvalidAction) // empty ID is not wildcard
	p.Target = current
	p.RecipeKind = 1
	p.CropID = uint8(r.CropApple)
	p.Batches = 1
	f, res = action(t, f, epoch, "station_start", buildJSON(t, p))
	s = decoded(t, f)
	second := res.Service.Job
	if second.StartMinute != first.ReadyMinute || second.ReadyMinute != first.ReadyMinute+45 || second.PendingOutputs[0].ItemID != int(r.FruitJuiceItem) || res.Service.Bag[0].Delta != -60 || s.BagQty(apple) != 0 {
		t.Fatal("second serialized job", res)
	}
	rejectField(t, f, epoch, "station_start", buildJSON(t, p), ErrInvalidAction)
	collect := protocol.StationCollectPayload{Target: current, JobID: first.ID}
	rejectField(t, f, epoch, "station_collect", buildJSON(t, collect), ErrInvalidAction)
	wrong := collect
	wrong.Target.StationID = "station:999"
	rejectField(t, f, epoch, "station_collect", buildJSON(t, wrong), ErrInvalidAction)
	when := epoch.Add(time.Duration(first.ReadyMinute-baseMinute) * time.Minute)
	step, err := Sync(context.Background(), f, when)
	if err != nil || step.RemainingMinutes != 0 {
		t.Fatal(err)
	}
	s = decoded(t, step.Farm)
	s.Economy.Bag = map[r.FarmItem]int{r.BerryJamItem: r.BagSlots*s.ItemStackLimit(r.BerryJamItem) - 1}
	full := fieldSnapshot(t, s)
	rejectField(t, full, when, "station_collect", buildJSON(t, collect), ErrBagFull)
	s.Economy.Bag = map[r.FarmItem]int{}
	f = fieldSnapshot(t, s)
	f, res = action(t, f, when, "station_collect", buildJSON(t, collect))
	s = decoded(t, f)
	jobs := s.ProcessingJobs(s.Index(r.At(current.Row, current.Col)))
	if res.ItemID == nil || *res.ItemID != int(r.BerryJamItem) || res.Quantity != 2 || res.Service.Job.ID != first.ID || len(res.Service.Job.PendingOutputs) != 0 || s.BagQty(r.BerryJamItem) != 2 || len(jobs) != 1 || jobs[0].ID != second.ID || jobs[0].ReadyMinute != second.ReadyMinute {
		t.Fatal("collect lost held second job", res, jobs)
	}
	rejectField(t, f, when, "station_collect", buildJSON(t, collect), ErrInvalidAction)
	collect.JobID = second.ID
	rejectField(t, f, when, "station_collect", buildJSON(t, collect), ErrInvalidAction)
	when2 := epoch.Add(time.Duration(second.ReadyMinute-baseMinute) * time.Minute)
	step, err = Sync(context.Background(), f, when2)
	if err != nil {
		t.Fatal(err)
	}
	f, res = action(t, step.Farm, when2, "station_collect", buildJSON(t, collect))
	s = decoded(t, f)
	if res.Quantity != 1 || s.BagQty(r.FruitJuiceItem) != 1 || len(s.ProcessingJobs(s.Index(r.At(current.Row, current.Col)))) != 0 {
		t.Fatal("second job collect", res)
	}
}

func TestM2ServiceWateringUpgradeKeepsFarmPolicy(t *testing.T) {
	s := decoded(t, fresh(t))
	s.Coins = 10000
	s.Can = 1
	f := fieldSnapshot(t, s)
	f, res := action(t, f, epoch, "watering_upgrade", `{}`)
	s = decoded(t, f)
	if res.Service == nil || res.Service.Ref != nil || res.Service.CoinDelta != -2500 || *res.Service.Level != 1 || *res.Service.Water != 40 || *res.Service.WaterCapacity != 40 || s.Coins != 7500 || s.Can != 40 {
		t.Fatal("watering upgrade", res)
	}
	rejectField(t, f, epoch, "watering_upgrade", `{"price":0}`, ErrInvalidAction)
	s.Coins = 2499
	rejectField(t, fieldSnapshot(t, s), epoch, "watering_upgrade", `{}`, ErrInvalidAction)
	s.Coins = 100000
	s.Level = 4
	s.Can = s.Capacity()
	rejectField(t, fieldSnapshot(t, s), epoch, "watering_upgrade", `{}`, ErrInvalidAction)
}

func TestM2ServiceFingerprintDetachedConcurrent(t *testing.T) {
	ctx := context.Background()
	s, ref := serviceFixture(t, r.Glass)
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 100
	f := fieldSnapshot(t, s)
	p := protocol.GreenhouseSeedPayload{Target: ref, CropID: uint8(r.CropWheat)}
	raw := buildJSON(t, p)
	prepared, err := PrepareCommand(ctx, epoch, 8, Command{"greenhouse_seed", json.RawMessage(raw)})
	if err != nil {
		t.Fatal(err)
	}
	p.CropID = uint8(r.CropTomato)
	other, err := PrepareCommand(ctx, epoch, 8, Command{"greenhouse_seed", json.RawMessage(buildJSON(t, p))})
	if err != nil || prepared.Hash == other.Hash {
		t.Fatal("recipe omitted from hash", err)
	}
	before := bytes.Clone(f.Data)
	type witness struct {
		farm Farm
		body []byte
		err  error
	}
	out := make(chan witness, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); next, body, err := prepared.Mutate(f); out <- witness{next, body, err} }()
	}
	wg.Wait()
	a, b := <-out, <-out
	if a.err != nil || b.err != nil || !bytes.Equal(a.farm.Data, b.farm.Data) || !bytes.Equal(a.body, b.body) || !bytes.Equal(f.Data, before) {
		t.Fatal("candidate not detached or deterministic", a.err, b.err)
	}
	legacy, err := json.Marshal(Result{Affected: 1})
	if err != nil || string(legacy) != `{"affected":1}` {
		t.Fatal("legacy receipt changed", string(legacy), err)
	}
}
