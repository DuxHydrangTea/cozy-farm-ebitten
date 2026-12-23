package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"cozyfarm.local/golang/internal/save"
	r "cozyfarm.local/golang/internal/world/river"
)

func qaCombinedFarmClick(g *riverGame, id int) error {
	for _, b := range g.farmButtons() {
		if b.id != id || !b.enabled {
			continue
		}
		x, y := b.b.x+b.b.w/2, b.b.y+b.b.h/2
		if g.farmHit(x, y) != id {
			return fmt.Errorf("combined farm: expected active button %d at %d,%d", id, x, y)
		}
		g.farmPointer(x, y, true, false)
		g.farmPointer(x, y, false, true)
		return nil
	}
	return fmt.Errorf("combined farm: button %d unavailable", id)
}

func (g *riverGame) prepareRiverCombinedFarm(scene string) error {
	dir, err := os.MkdirTemp("", "river-combined-farm-")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "combined.json")
	defer os.Remove(dir)
	defer os.Remove(path)
	defer os.Remove(filepath.Join(dir, ".combined.json.write.lock"))
	return qaRunRiverCombinedFarm(g, path, scene)
}

func qaRunRiverCombinedFarm(g *riverGame, path, scene string) error {
	coop, err := qaExhaustRiverStarterResources(g)
	if err != nil {
		return err
	}
	s := g.s
	barn := -1
	for i, o := range s.Objects {
		if o.Kind == r.Barn {
			barn = i
			break
		}
	}
	if barn < 0 {
		return fmt.Errorf("combined farm: no starter barn")
	}
	// Place the legal zero-wallet farm at the minute just before the next
	// care boundary. Nothing is added, paid or freed by this positioning.
	s.Advance((r.Day + 359 - s.Minutes%r.Day) % r.Day)
	day := s.NextDawnDay()
	if s.Coins != 0 || s.BagQty(r.RationItem) != 0 || s.CutFodderStatus() != r.FodderReady {
		return fmt.Errorf("combined farm: legal recovery was not ready")
	}
	g.openFarmPanel(farmWorkshop, -1)
	if err := qaCombinedFarmClick(g, fAct+3); err != nil {
		return err
	}
	font := farmActionBox(3)
	x, y := font.x+font.w/2, font.y+font.h/2
	g.farmPointer(x, y, true, false)
	g.farmPointer(x, y, false, true)
	if g.farmHit(x, y) != 0 || s.Coins != 0 || s.BagQty(r.RationItem) != 3 || s.CutFodderStatus() != r.FodderAlreadyCut {
		return fmt.Errorf("combined farm: one free cut should give exactly 3, with no second grant")
	}
	if scene == "farm-combined-feed" {
		return nil
	}
	if err := qaCombinedFarmClick(g, fClose); err != nil {
		return err
	}
	for _, idx := range []int{coop, barn} {
		if err := qaApproachRiverDoor(g, idx); err != nil {
			return err
		}
		if g.farmPanel.focus != fAct+3 {
			return fmt.Errorf("combined farm: pen %d did not focus the safe dawn refill", idx)
		}
		if err := qaCombinedFarmClick(g, fAct+3); err != nil {
			return err
		}
		if err := qaCombinedFarmClick(g, fClose); err != nil {
			return err
		}
	}
	if s.Objects[coop].Feed != 2 || s.Objects[barn].Feed != 1 || s.BagQty(r.RationItem) != 0 {
		return fmt.Errorf("combined farm: the three starting rations weren't shared 2+1")
	}
	// A real E at displayed 05:59 crosses 06:00 in the same gameplay
	// update. It must not skip an extra morning.
	door := s.Objects[0].Door()
	s.Player, g.dir, g.pointer = door.Add(1, 0).Center(), r.At(-1, 0), false
	g.follow.reset(s.Player)
	g.frame = 119
	in := riverInput{act: true}
	g.advanceRiverInputFrame(&in)
	if err := g.stepRiver(in, 0, 0, false); err != nil {
		return err
	}
	if s.Minutes != day*r.Day+360 || s.Economy.LastPaidDay != day || s.Coins != 0 || s.CutFodderStatus() != r.FodderReady {
		return fmt.Errorf("combined farm: natural dawn skipped or paid unexpectedly")
	}
	for _, idx := range []int{coop, barn} {
		if err := qaApproachRiverDoor(g, idx); err != nil {
			return err
		}
		if err := qaCombinedFarmClick(g, fAct+1); err != nil {
			return err
		}
		if err := qaCombinedFarmClick(g, fClose); err != nil {
			return err
		}
	}
	if s.BagQty(r.EggItem) != 2 || s.BagQty(r.MilkItem) != 1 || s.Objects[coop].Feed != 0 || s.Objects[barn].Feed != 0 {
		return fmt.Errorf("combined farm: expected exactly two eggs and one milk")
	}
	if err := qaShipRiverItem(g, r.EggItem, 2); err != nil {
		return err
	}
	if err := qaShipRiverItem(g, r.MilkItem, 1); err != nil {
		return err
	}
	if s.ShipmentValue() != 18 || s.Coins != 0 || s.NextDawnDay() != day+1 {
		return fmt.Errorf("combined farm: pending shipment should be 18 at following dawn, not paid yet")
	}
	stale, rev, err := save.OpenRiverObserved(path)
	if err != nil {
		return err
	}
	g.path, g.saveRevision = path, rev
	defer func() { g.path = "" }()
	if _, stop, err := g.beginRiverSaveFrame(true, false, g.writeRiverObserved); err != nil || stop || g.saveNotice.failed {
		return fmt.Errorf("combined farm: open-window queued save failed: %v", err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	stale.Coins += 37
	if err := save.SaveRiverObserved(path, stale, &rev); !errors.Is(err, save.ErrRiverSaveConflict) {
		return fmt.Errorf("combined farm: stale profile unexpectedly allowed: %v", err)
	}
	now, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(saved, now) {
		return fmt.Errorf("combined farm: stale attempt changed file")
	}
	s, rev, err = save.OpenRiverObserved(path)
	if err != nil {
		return err
	}
	g.s, g.saveRevision = s, rev
	if s.Coins != 0 || s.ShipmentValue() != 18 || s.Minutes != day*r.Day+360 || s.DebugGrowth != 0 {
		return fmt.Errorf("combined farm: reopening changed queued sale/clock or retained debug growth")
	}
	if err := qaSleepRiverToDawn(g); err != nil {
		return err
	}
	rc := s.Economy.LatestReceipt
	if s.Coins != 18 || s.ShipmentValue() != 0 || rc == nil || rc.PaidDay != day+1 || rc.Total != 18 || len(rc.Lines) != 2 {
		return fmt.Errorf("combined farm: expected exactly 18 paid at the chosen next dawn")
	}
	var egg, milk bool
	for _, l := range rc.Lines {
		if l.Item == r.EggItem && l.Quantity == 2 && l.UnitPrice == 5 {
			egg = true
		}
		if l.Item == r.MilkItem && l.Quantity == 1 && l.UnitPrice == 8 {
			milk = true
		}
	}
	if !egg || !milk {
		return fmt.Errorf("combined farm: itemized payout wrong")
	}
	g.openFarmPanel(farmReceipt, -1)
	if _, stop, err := g.beginRiverSaveFrame(true, false, g.writeRiverObserved); err != nil || stop || g.saveNotice.failed {
		return fmt.Errorf("combined farm: receipt save failed: %v", err)
	}
	if scene == "farm-combined-receipt" {
		return nil
	}
	if err := qaCombinedFarmClick(g, fClose); err != nil {
		return err
	}
	if err := g.qaTownSeedTrip(r.CropWheat, 1); err != nil {
		return err
	}
	if s.Coins != 16 || s.BagQty(r.SeedItem(r.CropWheat)) != 1 {
		return fmt.Errorf("combined farm: buy wheat with saved earnings")
	}
	g.openFarmPanel(farmShop, -1)
	if err := qaCombinedFarmClick(g, fAct+2); err != nil {
		return err
	}
	q := r.At(59, 94)
	if err := qaTapRiverFarmTool(g, r.Sow, q); err != nil {
		return err
	}
	if err := qaTapRiverFarmTool(g, r.Pour, q); err != nil {
		return err
	}
	if s.BagQty(r.SeedItem(r.CropWheat)) != 0 || !s.Fields[q.ID()].Planted || s.Fields[q.ID()].Moist != 100 {
		return fmt.Errorf("combined farm: new wheat failed to sow and water")
	}
	s.DebugGrowth = 120
	if err := qaGrow(s, q, .64); err != nil {
		return err
	}
	p := s.Fields[q.ID()]
	if p.Growth >= 1 || s.Coins != 16 || s.Economy.LatestReceipt.Total != 18 {
		return fmt.Errorf("combined farm: expected visible in-progress wheat and unchanged receipt")
	}
	if _, stop, err := g.beginRiverSaveFrame(true, false, g.writeRiverObserved); err != nil || stop || g.saveNotice.failed {
		return fmt.Errorf("combined farm: final crop save failed: %v", err)
	}
	s, rev, err = save.OpenRiverObserved(path)
	if err != nil {
		return err
	}
	if s.Fields[q.ID()] != p || s.Coins != 16 || s.DebugGrowth != 0 || s.Economy.LatestReceipt == nil || s.Economy.LatestReceipt.Total != 18 {
		return fmt.Errorf("combined farm: latest guarded reopen lost exact wheat or balance")
	}
	g.s, g.saveRevision = s, rev
	g.route = s.VisitorRoute()
	g.follow.reset(s.Player)
	g.aim = q
	g.say("Từ 0 xu: chia cám hai chuồng · Nhận 18 xu · Mua và gieo lúa mì.")
	return nil
}
