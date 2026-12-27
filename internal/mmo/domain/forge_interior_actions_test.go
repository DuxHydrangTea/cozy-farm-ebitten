package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

func goTownFixture(t *testing.T, s *r.State) {
	t.Helper()
	s.Player = r.FarmTownGate().Center()
	if !s.TryTravel() {
		t.Fatal("actual portal fixture")
	}
}
func TestM2ForgeRealServiceV12(t *testing.T) {
	s := decoded(t, fresh(t))
	s.Coins = 50000
	s.Wood = 100
	s.Economy.Bag[r.OreItem] = 20
	f := fieldSnapshot(t, s)
	rejectField(t, f, epoch, "forge_upgrade", `{"tool":"axe"}`, ErrInvalidAction)
	goTownFixture(t, s)
	s.Player = r.TownExit().Center()
	rejectField(t, fieldSnapshot(t, s), epoch, "forge_upgrade", `{"tool":"axe"}`, ErrInvalidAction)
	s.Player = r.At(34, 40).Center()
	if !s.AtForge() {
		t.Fatal("actual forge approach")
	}
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "forge_upgrade", `{"tool":"axe","price":0}`, ErrInvalidAction)
	rejectField(t, f, epoch, "forge_upgrade", `{"tool":"watering"}`, ErrInvalidAction)
	for _, tool := range []r.UpgradeToolID{r.UpgradeAxe, r.UpgradeHoe} {
		beforeCoins, beforeWood, beforeOre := s.Coins, s.Wood, s.BagQty(r.OreItem)
		var res Result
		f, res = action(t, f, epoch, "forge_upgrade", buildJSON(t, protocol.ForgeUpgradePayload{Tool: string(tool)}))
		// assign outer f explicitly so subsequent tool command sees exact state
		s = decoded(t, f)
		if res.Forge == nil || res.Forge.Tool != string(tool) || res.Forge.Tier != 1 || res.Forge.CoinDelta != -12000 || res.Forge.WoodDelta != -10 || res.Forge.OreDelta != -4 ||
			s.Coins != beforeCoins-12000 || s.Wood != beforeWood-10 || s.BagQty(r.OreItem) != beforeOre-4 || s.ToolUpgrades.Tier(tool) != 1 {
			t.Fatal("V12 upgrade", res)
		}
		rejectField(t, f, epoch, "forge_upgrade", buildJSON(t, protocol.ForgeUpgradePayload{Tool: string(tool)}), ErrInvalidAction)
		// This test's outer f needs the newly encoded candidate.
		// Re-encode from verified state, retaining authoritative clock cursor.
		f = fieldSnapshot(t, s)
	}
	if s.ToolUpgrades.Axe != 1 || s.ToolUpgrades.Hoe != 1 {
		t.Fatal("one upgrade reset the other")
	}
}
func fixtureInterior(t *testing.T) (*r.State, *c.InteriorRoom) {
	t.Helper()
	// Prefer the actual shipped headless room registry, not generated art or
	// arbitrary client scene data. If base activation omitted the optional
	// interior doc, load the existing source registry explicitly.
	if r.ActiveInteriorRoom() == nil {
		old := c.Active()
		pack, err := c.LoadDir("../../../content/river")
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Activate(pack); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := c.Activate(old); err != nil {
				t.Error(err)
			}
		})
	}
	room := r.ActiveInteriorRoom()
	if room == nil || room.ID != "river.main-house" {
		t.Fatal("actual shipped interior registry unavailable")
	}
	s := decoded(t, fresh(t))
	s.Player = s.Objects[0].Door().Center()
	if !s.EnterInterior() || !s.NearInteriorExit() {
		t.Fatal("actual interior doorstep fixture")
	}
	return s, room
}
func legalFurniture(t *testing.T, s *r.State, d c.InteriorDecor, op r.InteriorOperation, id uint64, avoid [2]int) (int, int) {
	t.Helper()
	room := r.ActiveInteriorRoom()
	for y := 0; y < room.Size[1]; y += d.Step {
		for x := 0; x < room.Size[0]; x += d.Step {
			if [2]int{x, y} == avoid {
				continue
			}
			req := r.InteriorRequest{Operation: op, Decor: d.ID, PlacementID: id, X: x, Y: y}
			if op == r.InteriorMove {
				req.Decor = ""
			}
			if ticket, err := s.PreviewInterior(req); err == nil {
				ticket.Cancel()
				return x, y
			}
		}
	}
	t.Fatal("no real legal furniture point")
	return 0, 0
}
func TestM2FurnitureBuyPlaceMoveReclaimActualRoom(t *testing.T) {
	f := fresh(t)
	rejectField(t, f, epoch, "furniture_buy", `{"decor":"interior.chair"}`, ErrInvalidAction)
	s, room := fixtureInterior(t)
	d, ok := room.Find("interior.chair")
	if !ok {
		t.Fatal("actual chair asset registry missing")
	}
	coins := s.Coins
	stock := s.InteriorStock(d.ID)
	count := len(s.InteriorPlacements())
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "furniture_buy", `{"decor":"interior.chair","price":0}`, ErrInvalidAction)
	rejectField(t, f, epoch, "furniture_buy", `{"decor":"does.not.exist"}`, ErrInvalidAction)
	f, res := action(t, f, epoch, "furniture_buy", buildJSON(t, protocol.FurnitureBuyPayload{Decor: d.ID}))
	s = decoded(t, f)
	if res.Furniture == nil || res.Furniture.CoinDelta != -s.CoinScale(d.Price) || res.Furniture.StockDelta != 1 || s.Coins != coins-s.CoinScale(d.Price) || s.InteriorStock(d.ID) != stock+1 || len(s.InteriorPlacements()) != count {
		t.Fatal("purchase", res)
	}
	rejectField(t, f, epoch, "furniture_place", buildJSON(t, protocol.FurniturePlacePayload{Decor: d.ID, X: room.Door[0], Y: room.Door[1]}), ErrInvalidAction)
	x, y := legalFurniture(t, s, d, r.InteriorPlace, 0, [2]int{-1, -1})
	f, res = action(t, f, epoch, "furniture_place", buildJSON(t, protocol.FurniturePlacePayload{Decor: d.ID, X: x, Y: y}))
	s = decoded(t, f)
	ref := *res.Furniture.Placement
	if ref.PlacementID == 0 || res.Furniture.StockDelta != -1 || res.Furniture.CoinDelta != 0 || s.InteriorStock(d.ID) != stock || len(s.InteriorPlacements()) != count+1 {
		t.Fatal("placement", res)
	}
	nx, ny := legalFurniture(t, s, d, r.InteriorMove, ref.PlacementID, [2]int{x, y})
	move := protocol.FurnitureMovePayload{Target: ref, To: protocol.FurnitureDestination{X: nx, Y: ny}}
	bad := move
	bad.Target.X++
	rejectField(t, f, epoch, "furniture_move", buildJSON(t, bad), ErrInvalidAction)
	f, res = action(t, f, epoch, "furniture_move", buildJSON(t, move))
	s = decoded(t, f)
	moved := *res.Furniture.Placement
	if moved.PlacementID != ref.PlacementID || moved.X != nx || moved.Y != ny || s.InteriorStock(d.ID) != stock || res.Furniture.StockDelta != 0 {
		t.Fatal("move", res)
	}
	rejectField(t, f, epoch, "furniture_move", buildJSON(t, move), ErrInvalidAction)
	ret := protocol.FurnitureReclaimPayload{Target: moved}
	rejectField(t, f, epoch, "furniture_reclaim", buildJSON(t, ret), ErrInvalidAction)
	ret.Confirm = true
	f, res = action(t, f, epoch, "furniture_reclaim", buildJSON(t, ret))
	s = decoded(t, f)
	if res.Furniture.StockDelta != 1 || res.Furniture.CoinDelta != 0 || len(s.InteriorPlacements()) != count || s.InteriorStock(d.ID) != stock+1 || s.Interior.NextPlacementID != moved.PlacementID {
		t.Fatal("reclaim", res)
	}
	rejectField(t, f, epoch, "furniture_reclaim", buildJSON(t, ret), ErrInvalidAction)
	if !s.LeaveInterior() {
		t.Fatal("actual exit fixture")
	}
	rejectField(t, fieldSnapshot(t, s), epoch, "furniture_buy", buildJSON(t, protocol.FurnitureBuyPayload{Decor: d.ID}), ErrInvalidAction)
}
func kitchenFixture(t *testing.T) *r.State {
	t.Helper()
	s := decoded(t, fresh(t))
	goTownFixture(t, s)
	// Record the actual resident greeting using the authoritative pose time.
	frame := s.TownLifeRealtime(0, false)
	found := false
	for i := 0; i < frame.Count; i++ {
		a := frame.Actors[i]
		if a.ID != r.KitchenChef {
			continue
		}
		center := r.Locate(a.Pos)
		for row := center.Row - 2; row <= center.Row+2 && !found; row++ {
			for col := center.Col - 2; col <= center.Col+2; col++ {
				p := r.At(row, col).Center()
				if !s.Fits(p) || world.Dist2(p, a.Pos) > 22*22 {
					continue
				}
				s.Player = p
				if id, _ := s.GreetResidentAt(r.RealtimeTownPoseTime(0)); id == r.KitchenChef {
					found = true
					break
				}
			}
		}
	}
	if !found || !s.ResidentMet(r.KitchenChef) {
		t.Fatal("real chef greeting failed")
	}
	s.Player = r.At(13, 24).Center()
	if !s.AtKitchen() {
		t.Fatal("not actual inn approach", s.NearbyVenue())
	}
	return s
}
func TestM2KitchenEscrowRealClockAndBagFull(t *testing.T) {
	s := decoded(t, fresh(t))
	f := fieldSnapshot(t, s)
	start := protocol.KitchenStartPayload{RecipeID: string(r.CookingOmelette), Choices: []int{int(r.EggItem)}, Batches: 2}
	rejectField(t, f, epoch, "kitchen_start", buildJSON(t, start), ErrInvalidAction)
	s = kitchenFixture(t)
	s.Economy.Bag[r.EggItem] = 80
	s.Economy.Shipping[r.EggItem] = 30
	f = fieldSnapshot(t, s)
	rejectField(t, f, epoch, "kitchen_start", `{"recipe_id":"omelette","choices":[66],"batches":2,"ready_minute":0}`, ErrInvalidAction)
	bad := start
	bad.Choices = []int{int(r.MilkItem)}
	rejectField(t, f, epoch, "kitchen_start", buildJSON(t, bad), ErrInvalidAction)
	f, res := action(t, f, epoch, "kitchen_start", buildJSON(t, start))
	s = decoded(t, f)
	jobs := s.KitchenJobs()
	if res.Kitchen == nil || len(jobs) != 1 || jobs[0].ID != res.Kitchen.Job.ID || res.Affected != 2 || s.BagQty(r.EggItem) != 40 || s.BagQty(r.OmeletteItem) != 0 || s.ShipQty(r.EggItem) != 30 || len(res.Kitchen.Bag) != 1 || res.Kitchen.Bag[0].Delta != -40 || jobs[0].StartMinute != s.Minutes+1 || jobs[0].ReadyMinute-jobs[0].StartMinute != 40 {
		t.Fatal("V12 escrow", res)
	}
	id := jobs[0].ID
	collect := buildJSON(t, protocol.KitchenCollectPayload{JobID: id})
	rejectField(t, f, epoch, "kitchen_collect", collect, ErrInvalidAction)
	// Wrong venue never grants even if the actual job is ready.
	rejectField(t, f, epoch.Add(40*time.Minute), "kitchen_collect", collect, ErrInvalidAction)
	when := epoch.Add(time.Duration(jobs[0].ReadyMinute-s.Minutes) * time.Minute)
	syncResult, err := Sync(context.Background(), f, when)
	if err != nil {
		t.Fatal(err)
	}
	f = syncResult.Farm
	s = decoded(t, f)
	if s.KitchenJobs()[0].Phase(s.Minutes) != r.ProcessingReady {
		t.Fatal("real time job not ready")
	}
	s.Player = r.At(34, 40).Center()
	rejectField(t, fieldSnapshot(t, s), when, "kitchen_collect", collect, ErrInvalidAction)
	s.Player = r.At(13, 24).Center()
	s.Economy.Bag = map[r.FarmItem]int{r.RationItem: r.BagSlots * s.ItemStackLimit(r.RationItem)}
	rejectField(t, fieldSnapshot(t, s), when, "kitchen_collect", collect, ErrBagFull)
	s.Economy.Bag[r.RationItem] -= s.ItemStackLimit(r.RationItem)
	f = fieldSnapshot(t, s)
	f, res = action(t, f, when, "kitchen_collect", collect)
	s = decoded(t, f)
	if res.Kitchen == nil || res.Quantity != 2 || res.ItemID == nil || *res.ItemID != int(r.OmeletteItem) || s.BagQty(r.OmeletteItem) != 2 || len(s.KitchenJobs()) != 0 || len(res.Kitchen.Job.PendingOutputs) != 0 {
		t.Fatal("collect", res)
	}
	rejectField(t, f, when, "kitchen_collect", collect, ErrInvalidAction)
}
func TestM2KitchenRepeatedIngredientsAndCanonicalRetry(t *testing.T) {
	s := kitchenFixture(t)
	tomato := r.ProduceItem(r.CropTomato)
	s.Economy.Bag[tomato] = 200
	f := fieldSnapshot(t, s)
	cmd := Command{Type: "kitchen_start", Payload: json.RawMessage(buildJSON(t, protocol.KitchenStartPayload{RecipeID: "salad", Choices: []int{int(tomato), int(tomato)}, Batches: 1}))}
	p, err := PrepareCommand(context.Background(), epoch, 7, cmd)
	if err != nil {
		t.Fatal(err)
	}
	canonical := Command{Type: "kitchen_start", Payload: json.RawMessage(fmt.Sprintf(`{"batches":1,"choices":[%d,%d],"recipe_id":"salad"}`, tomato, tomato))}
	q, err := PrepareCommand(context.Background(), epoch, 7, canonical)
	if err != nil || q.Hash != p.Hash {
		t.Fatal("canonical mismatch", err)
	}
	old := bytes.Clone(f.Data)
	type outcome struct {
		farm Farm
		body []byte
		err  error
	}
	ch := make(chan outcome, 3)
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() { defer wg.Done(); n, b, e := p.Mutate(f); ch <- outcome{n, b, e} }()
	}
	wg.Wait()
	close(ch)
	var first outcome
	for v := range ch {
		if v.err != nil {
			t.Fatal(v.err)
		}
		if first.farm.Data == nil {
			first = v
		} else if !bytes.Equal(first.farm.Data, v.farm.Data) || !bytes.Equal(first.body, v.body) {
			t.Fatal("retry differs")
		}
	}
	after := decoded(t, first.farm)
	if !bytes.Equal(old, f.Data) || after.BagQty(tomato) != 100 || len(after.KitchenJobs()) != 1 || !reflect.DeepEqual(after.KitchenJobs()[0].Inputs, []r.ItemAmount{{Item: tomato, Quantity: 100}}) {
		t.Fatal("duplicate ingredient aggregated wrong")
	}
	b, _ := json.Marshal(Result{Affected: 1, Quantity: 2, Service: &ServiceResult{CoinDelta: 10}})
	if string(b) != `{"affected":1,"quantity":2,"service":{"coin_delta":10}}` {
		t.Fatal("old response changed", string(b))
	}
}

func TestM2KitchenLockedFullQueueAndForgeFunds(t *testing.T) {
	s := decoded(t, fresh(t))
	goTownFixture(t, s)
	s.Player = r.At(13, 24).Center()
	if !s.AtKitchen() {
		t.Fatal("inn approach")
	}
	s.Economy.Bag[r.EggItem] = 100
	start := buildJSON(t, protocol.KitchenStartPayload{RecipeID: "omelette", Choices: []int{int(r.EggItem)}, Batches: 1})
	rejectField(t, fieldSnapshot(t, s), epoch, "kitchen_start", start, ErrInvalidAction)
	s = kitchenFixture(t)
	s.Economy.Bag[r.EggItem] = 100
	f := fieldSnapshot(t, s)
	for n := 0; n < r.ProcessingQueueCapacity; n++ {
		f, _ = action(t, f, epoch, "kitchen_start", start)
	}
	rejectField(t, f, epoch, "kitchen_start", start, ErrInvalidAction)
	s = decoded(t, f)
	if len(s.KitchenJobs()) != r.ProcessingQueueCapacity || s.BagQty(r.EggItem) != 100-20*r.ProcessingQueueCapacity {
		t.Fatal("failed queue mutated escrow")
	}
	s = decoded(t, fresh(t))
	goTownFixture(t, s)
	s.Player = r.At(34, 40).Center()
	s.Coins = 11999
	s.Wood = 10
	s.Economy.Bag[r.OreItem] = 4
	rejectField(t, fieldSnapshot(t, s), epoch, "forge_upgrade", `{"tool":"axe"}`, ErrInvalidAction)
	s.Coins = 12000
	s.Wood = 9
	rejectField(t, fieldSnapshot(t, s), epoch, "forge_upgrade", `{"tool":"axe"}`, ErrInvalidAction)
	s.Wood = 10
	s.Economy.Bag[r.OreItem] = 3
	rejectField(t, fieldSnapshot(t, s), epoch, "forge_upgrade", `{"tool":"axe"}`, ErrInvalidAction)
}
