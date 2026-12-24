package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

// The replay uses the same facing, tool swing, and impact path as normal
// play. Positioning at a walkable adjacent tile only shortens travel in QA.
func qaTapRiverFarmTool(g *riverGame, tool r.Tool, q r.Cell) error {
	for _, d := range []r.Cell{r.At(-1, 0), r.At(0, 1), r.At(1, 0), r.At(0, -1)} {
		p := q.Add(-d.Row, -d.Col).Center()
		if !g.s.Fits(p) {
			continue
		}
		g.s.Player, g.dir, g.tool, g.pointer = p, d, tool, false
		if err := g.stepRiver(riverInput{use: true}, 0, 0, false); err != nil {
			return err
		}
		for i := 0; g.swing != nil && i < 7*poseTicks; i++ {
			if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
				return err
			}
		}
		if g.swing != nil || g.held != 0 {
			return fmt.Errorf("river journey: unfinished action %v at %v", tool, q)
		}
		return nil
	}
	return fmt.Errorf("river journey: no approach to %v", q)
}

func qaApproachRiverDoor(g *riverGame, object int) error {
	d := g.s.Objects[object].Door()
	g.s.Player, g.dir, g.pointer = d.Add(1, 0).Center(), r.At(-1, 0), false
	if !g.s.Fits(g.s.Player) {
		return fmt.Errorf("river journey: blocked approach to %v", d)
	}
	return g.stepRiver(riverInput{act: true}, 0, 0, false)
}

func qaSleepRiverToDawn(g *riverGame) error {
	before := g.s.Minutes
	if err := qaApproachRiverDoor(g, 0); err != nil {
		return err
	}
	if g.s.Minutes <= before || g.s.Minutes%r.Day != 360 {
		return fmt.Errorf("river journey: explicit door did not advance to 06:00")
	}
	return nil
}

func qaShipRiverItem(g *riverGame, item r.FarmItem, count int) error {
	g.openFarmPanel(farmShipping, -1)
	g.farmActivate(fShipFilter + int(shipAvailable))
	items := g.farmGridItems()
	at := slices.Index(items, item)
	if at < 0 || g.s.BagQty(item) != count {
		return fmt.Errorf("river journey: wrong available shipment: %v", items)
	}
	for range at / 8 {
		g.farmActivate(fNext)
	}
	g.farmActivate(fCell + at%8)
	g.farmActivate(fAct + 1)
	if !g.farmPanel.send.open || g.s.BagQty(item) != count {
		return fmt.Errorf("river journey: expected read-only shipment review")
	}
	g.activateShippingSend(sendConfirm)
	if g.s.ShipQty(item) != count || g.s.BagQty(item) != 0 {
		return fmt.Errorf("river journey: wrong queued shipment quantity")
	}
	g.farmActivate(fClose)
	return nil
}

func qaRunRiverOrderSaveJourney(g *riverGame, path string) error {
	initial, initialRevision, err := save.OpenRiverObserved(path)
	if err != nil {
		return err
	}
	if err := save.SaveRiverObserved(path, initial, &initialRevision); err != nil {
		return err
	}
	s, revision, err := save.OpenRiverObserved(path)
	if err != nil {
		return err
	}
	old, oldRevision, err := save.OpenRiverObserved(path)
	if err != nil {
		return err
	}
	g.s, g.path, g.saveRevision = s, path, revision
	g.route = s.VisitorRoute()
	s.DebugGrowth = 120
	seed, wheat := r.SeedItem(r.CropWheat), r.ProduceItem(r.CropWheat)

	g.tool = r.Hoe
	if !g.tryOpenCropPicker(true) {
		return fmt.Errorf("river journey: starter seed picker could not be opened")
	}
	g.confirmRiverCrop(0)
	for col := 94; col <= 97; col++ {
		q := r.At(59, col)
		if err := qaTapRiverFarmTool(g, r.Sow, q); err != nil {
			return err
		}
		if !s.Fields[q.ID()].Planted {
			return fmt.Errorf("river journey: normal sow failed at %v", q)
		}
		if err := qaTapRiverFarmTool(g, r.Pour, q); err != nil {
			return err
		}
		if s.Fields[q.ID()].Moist != 100 {
			return fmt.Errorf("river journey: normal watering failed at %v", q)
		}
	}
	for col := 94; col <= 97; col++ {
		q := r.At(59, col)
		if err := qaGrow(s, q, 1); err != nil {
			return err
		}
		if err := qaTapRiverFarmTool(g, r.Reap, q); err != nil {
			return err
		}
	}
	if s.BagQty(seed) != 8 || s.BagQty(wheat) != 4 || s.Coins != 100 {
		return fmt.Errorf("river journey: expected four wheat and no harvest coins")
	}
	g.openFarmPanel(farmShipping, -1)
	g.farmActivate(fTab + int(farmOrders))
	g.farmActivate(fAct)
	if !g.farmPanel.confirm || s.Coins != 100 || s.BagQty(wheat) != 4 {
		return fmt.Errorf("river journey: first order press did more than review")
	}
	g.farmActivate(fAct)
	g.farmActivate(fAct)
	if s.BagQty(wheat) != 1 || s.Coins != 122 || s.LocalOrder().Available || s.Economy.LatestReceipt != nil {
		return fmt.Errorf("river journey: optional order must hand over three wheat and pay 22 once")
	}
	g.farmActivate(fClose)
	if err := qaShipRiverItem(g, wheat, 1); err != nil {
		return err
	}
	if s.Coins != 122 || s.ShipmentValue() != 6 {
		return fmt.Errorf("river journey: payment ran before 06:00")
	}
	if err := qaSleepRiverToDawn(g); err != nil {
		return err
	}
	if s.Coins != 128 || s.ShipmentValue() != 0 || s.LocalOrder().Sequence != 1 || !s.LocalOrder().Available {
		return fmt.Errorf("river journey: shipment and next guest order did not settle separately")
	}
	g.openFarmPanel(farmReceipt, -1)
	before := g.farmPanel
	clock := s.Minutes
	if _, closed, err := g.beginRiverSaveFrame(true, false, g.writeRiverObserved); err != nil || closed || g.farmPanel != before || s.Minutes != clock {
		return fmt.Errorf("river journey: F5 shifted the receipt or paused clock: %v", err)
	}
	persisted, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	stale := &riverGame{s: old, path: path, saveRevision: oldRevision}
	old.Coins += 11
	if _, closing, err := stale.beginRiverSaveFrame(true, false, stale.writeRiverObserved); err != nil || closing || !stale.saveConflict {
		return fmt.Errorf("river journey: stale window did not reject F5 safely: %v", err)
	}
	if _, closing, err := stale.beginRiverSaveFrame(false, true, stale.writeRiverObserved); err != nil || !closing || !stale.saveExit.open || stale.saveExit.discard {
		return fmt.Errorf("river journey: stale close lost safe default: %v", err)
	}
	if stale.stepRiverSaveExit(riverSaveExitInput{confirm: true}) {
		return fmt.Errorf("river journey: default confirmation must stay")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, persisted) {
		return fmt.Errorf("river journey: stale attempt changed valid newer bytes: %v", err)
	}
	loaded, err := save.OpenRiver(path)
	if err != nil {
		return err
	}
	history := loaded.Economy.LatestReceipt
	if loaded.Coins != 128 || loaded.BagQty(seed) != 8 || loaded.BagQty(wheat) != 0 || loaded.DebugGrowth != 0 ||
		loaded.LocalOrder().Sequence != 1 || history == nil || history.Total != 6 ||
		len(history.Lines) != 1 || history.Lines[0].Item != wheat || history.Lines[0].Quantity != 1 || history.Lines[0].UnitPrice != 6 {
		return fmt.Errorf("river journey: resumed save lost coins, inventory, order, or exact shipment receipt")
	}
	g.s, g.path = loaded, ""
	g.route = loaded.VisitorRoute()
	g.follow.reset(loaded.Player)
	g.openFarmPanel(farmReceipt, -1)
	return nil
}

// Reach the empty-wallet scenario through normal game transactions: spend
// only earned/starter coins, keep the starter animals, and leave no crops or
// goods in the bag/queue/pen. Debug growth changes only the speed of this replay.
func qaExhaustRiverStarterResources(g *riverGame) (int, error) {
	s := g.s
	s.DebugGrowth = 120
	seed, wheat := r.SeedItem(r.CropWheat), r.ProduceItem(r.CropWheat)
	for row := 59; row < 62; row++ {
		for col := 94; col < 98; col++ {
			if err := qaTapRiverFarmTool(g, r.Sow, r.At(row, col)); err != nil {
				return -1, err
			}
		}
	}
	if s.BagQty(seed) != 0 {
		return -1, fmt.Errorf("river journey: failed to plant all starter seeds")
	}
	coop := -1
	var pens []int
	for i, pen := range s.Objects {
		if !pen.Kind.Pen() {
			continue
		}
		pens = append(pens, i)
		if pen.Kind == r.Coop {
			coop = i
		}
		if err := qaApproachRiverDoor(g, i); err != nil {
			return -1, err
		}
		if !g.farmPanel.open || g.farmPanel.mode != farmPen || g.farmPanel.object != i {
			return -1, fmt.Errorf("river journey: couldn't reach starter pen %d", i)
		}
		g.farmActivate(fAct)
		g.farmActivate(fClose)
	}
	if coop < 0 || len(pens) != 2 || s.BagQty(r.RationItem) != 0 {
		return -1, fmt.Errorf("river journey: failed to feed starter animals from all starter rations")
	}
	for range 3 {
		if err := qaSleepRiverToDawn(g); err != nil {
			return -1, err
		}
	}
	for _, i := range pens {
		if s.Objects[i].Feed != 0 {
			return -1, fmt.Errorf("river journey: starter feed wasn't exhausted")
		}
		if err := qaApproachRiverDoor(g, i); err != nil {
			return -1, err
		}
		g.farmActivate(fAct + 1)
		g.farmActivate(fClose)
	}
	for row := 59; row < 62; row++ {
		for col := 94; col < 98; col++ {
			q := r.At(row, col)
			if err := qaGrow(s, q, 1); err != nil {
				return -1, err
			}
			if err := qaTapRiverFarmTool(g, r.Reap, q); err != nil {
				return -1, err
			}
		}
	}
	for _, line := range []struct {
		item  r.FarmItem
		count int
	}{{wheat, 12}, {r.EggItem, 6}, {r.MilkItem, 3}} {
		if err := qaShipRiverItem(g, line.item, line.count); err != nil {
			return -1, err
		}
	}
	if err := qaSleepRiverToDawn(g); err != nil {
		return -1, err
	}
	if s.Coins != 226 || s.Economy.LastPayment != 126 {
		return -1, fmt.Errorf("river journey: starter total should be 100 + 126 shipping")
	}
	for _, kind := range []r.Kind{r.Barn, r.Coop, r.Windmill, r.Bench, r.Barrel} {
		s.Acquire(kind, false)
	}
	if s.Coins != 0 || len(g.farmPouch()) != 0 || s.ShipmentValue() != 0 ||
		s.PenCollection(pens[0]).Stored()+s.PenCollection(pens[1]).Stored() != 0 {
		return -1, fmt.Errorf("river journey: starter resources weren't exhausted through ordinary rules")
	}
	return coop, nil
}

func qaRunRiverZeroResourceJourney(g *riverGame) error {
	s := g.s
	coop, err := qaExhaustRiverStarterResources(g)
	if err != nil {
		return err
	}
	seed := r.SeedItem(r.CropWheat)
	g.openFarmPanel(farmShop, -1)
	if !strings.Contains(riverSeedRecoveryHint(s), "Cắt cỏ lấy cám") {
		return fmt.Errorf("river journey: no route to free feed shown at empty seed shop")
	}
	g.farmActivate(fClose)
	g.openFarmPanel(farmWorkshop, -1)
	g.farmActivate(fAct + 3)
	g.farmActivate(fAct + 3)
	if s.BagQty(r.RationItem) != 3 || s.Coins != 0 {
		return fmt.Errorf("river journey: free feed did not work exactly once")
	}
	g.farmActivate(fClose)
	if err := qaApproachRiverDoor(g, coop); err != nil {
		return err
	}
	if !g.farmPanel.open || g.farmPanel.mode != farmPen {
		return fmt.Errorf("river journey: E at coop did not reach feed controls")
	}
	g.farmActivate(fAct)
	if s.Objects[coop].Feed != 3 || s.BagQty(r.RationItem) != 0 {
		return fmt.Errorf("river journey: free feed did not reach the trough")
	}
	g.farmActivate(fClose)
	if err := qaSleepRiverToDawn(g); err != nil {
		return err
	}
	if err := qaApproachRiverDoor(g, coop); err != nil {
		return err
	}
	g.farmActivate(fAct + 1)
	if s.BagQty(r.EggItem) != 2 || s.Coins != 0 {
		return fmt.Errorf("river journey: starter coop did not produce two breakfast eggs")
	}
	g.farmActivate(fClose)
	if err := qaShipRiverItem(g, r.EggItem, 2); err != nil {
		return err
	}
	if err := qaSleepRiverToDawn(g); err != nil {
		return err
	}
	if s.Coins != 10 || s.Economy.LastPayment != 10 {
		return fmt.Errorf("river journey: free feed and sale should restore exactly ten coins")
	}
	if err := g.qaTownSeedTrip(r.CropWheat, 1); err != nil {
		return err
	}
	if s.BagQty(seed) != 1 || s.Coins != 8 {
		return fmt.Errorf("river journey: expected one wheat seed and eight coins")
	}
	g.openFarmPanel(farmShop, -1)
	g.farmActivate(fAct + 2)
	q := r.At(59, 94)
	if err := qaTapRiverFarmTool(g, r.Sow, q); err != nil {
		return err
	}
	if !s.Fields[q.ID()].Planted || s.BagQty(seed) != 0 || s.Coins != 8 {
		return fmt.Errorf("river journey: could not replant from zero resources through normal controls")
	}
	g.say("Từ 0 xu: cắt cỏ → thu 2 trứng → mua hạt → gieo lại. Còn 8 xu.")
	return nil
}

// Early River versions started with the house, shed and well but no
// livestock. Use those historical coordinates and natural resource samples
// to verify a real migrated no-pen profile, rather than deleting live animals.
func qaRunLegacyRiverRecoveryJourney(g *riverGame, path string) error {
	legacy := &r.State{
		Version: 1, Player: r.At(54, 92).Center(), Minutes: 360, Remaining: 300, Seed: 123456,
		Coins: 100, Wood: 12, Can: 20, Fields: map[int]r.Plot{},
		Objects: []r.Object{{Kind: r.House, Foot: r.At(49, 92)},
			{Kind: r.Shed, Foot: r.At(51, 100)}, {Kind: r.Well, Foot: r.At(51, 85)}},
	}
	for row := 59; row < 62; row++ {
		for col := 94; col < 99; col++ {
			legacy.Fields[r.At(row, col).ID()] = r.Plot{Moist: 80}
		}
	}
	points := []r.Cell{r.At(50, 82), r.At(47, 87), r.At(47, 97), r.At(48, 104), r.At(53, 78), r.At(54, 108), r.At(63, 103), r.At(64, 84), r.At(60, 80), r.At(49, 80)}
	for _, point := range points {
		legacy.Objects = append(legacy.Objects, r.Object{Kind: r.Oak, Foot: point})
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		return err
	}
	s, err := save.OpenRiver(path)
	if err != nil || !s.LegacyEconomyLoaded {
		return fmt.Errorf("river journey: pre-pen legacy snapshot did not migrate: %v", err)
	}
	g.s = s
	g.route = s.VisitorRoute()
	s.DebugGrowth = 120
	seed, wheat := r.SeedItem(r.CropWheat), r.ProduceItem(r.CropWheat)
	for row := 59; row < 62; row++ {
		for col := 94; col < 98; col++ {
			q := r.At(row, col)
			if err := qaTapRiverFarmTool(g, r.Sow, q); err != nil {
				return err
			}
			if err := qaGrow(s, q, 1); err != nil {
				return err
			}
			if err := qaTapRiverFarmTool(g, r.Reap, q); err != nil {
				return err
			}
		}
	}
	if err := qaShipRiverItem(g, wheat, 12); err != nil {
		return err
	}
	if err := qaSleepRiverToDawn(g); err != nil {
		return err
	}
	if s.Coins != 172 {
		return fmt.Errorf("river journey: migrated farm shipment paid the wrong amount")
	}
	for _, kind := range []r.Kind{r.Barn, r.Coop, r.Picnic, r.Scarecrow, r.Bench} {
		s.Acquire(kind, false)
	}
	if s.Coins != 0 || s.BagQty(seed) != 0 || !strings.Contains(riverSeedRecoveryHint(s), "chế Quầy hàng") {
		return fmt.Errorf("river journey: did not reach the real no-pen seed fallback")
	}
	for _, point := range points[:7] {
		for hit := 0; hit < 3 && s.Index(point) >= 0; hit++ {
			if err := qaTapRiverFarmTool(g, r.Clear, point); err != nil {
				return err
			}
		}
		if s.Index(point) >= 0 || !s.Fits(point.Center()) {
			return fmt.Errorf("river journey: legacy tree/trunk did not clear")
		}
		s.Player = point.Center()
		for range 60 {
			if err := g.stepRiver(riverInput{}, 0, 0, false); err != nil {
				return err
			}
		}
	}
	if s.Wood != 26 {
		return fmt.Errorf("river journey: clearing legacy vegetation didn't yield fourteen materials")
	}
	unsafe := r.At(53, 84) // Would cover the well's entrance.
	g.build, g.kind, g.aim = true, r.Stall, unsafe
	g.construction(riverInput{craft: true}, 0, 0)
	if s.Wood != 1 || s.Stock[r.Stall] != 1 {
		return fmt.Errorf("river journey: using materials couldn't make a stall without coins")
	}
	g.construction(riverInput{use: true}, 0, 0)
	if s.Stock[r.Stall] != 1 || s.Index(unsafe) >= 0 || !strings.Contains(g.problem, "Giếng") {
		return fmt.Errorf("river journey: trying to block the well did not preserve the stall blueprint: %s", g.problem)
	}
	stall := r.At(54, 80)
	g.aim = stall
	g.construction(riverInput{use: true}, 0, 0)
	i := s.Index(stall)
	if i < 0 || s.Objects[i].Kind != r.Stall {
		return fmt.Errorf("river journey: crafted stall was not placed: %s", g.problem)
	}
	g.build = false
	if err := qaApproachRiverDoor(g, i); err != nil {
		return err
	}
	if !g.farmPanel.open || g.farmPanel.mode != farmShipping || g.farmPanel.object != i {
		return fmt.Errorf("river journey: E at old farm stall did not open material sales")
	}
	g.farmActivate(fAct + 4)
	if !g.farmPanel.stall.open || s.Coins != 0 || s.Wood != 1 {
		return fmt.Errorf("river journey: expected read-only one-material review")
	}
	g.activateStallReview(stallConfirm)
	if s.Coins != 2 || s.Wood != 0 {
		return fmt.Errorf("river journey: one spare material must give two coins")
	}
	g.farmActivate(fClose)
	if err := g.qaTownSeedTrip(r.CropWheat, 1); err != nil {
		return err
	}
	if s.BagQty(seed) != 1 || s.Coins != 0 {
		return fmt.Errorf("river journey: materials couldn't buy one wheat seed")
	}
	g.openFarmPanel(farmShop, -1)
	g.farmActivate(fAct + 2)
	q := r.At(59, 94)
	if err := qaTapRiverFarmTool(g, r.Sow, q); err != nil {
		return err
	}
	if !s.Fields[q.ID()].Planted || s.BagQty(seed) != 0 {
		return fmt.Errorf("river journey: fallback seed did not plant normally")
	}
	g.say("Nông trại cũ không có đàn: chế quầy, bán vật liệu, mua hạt rồi gieo.")
	return nil
}
