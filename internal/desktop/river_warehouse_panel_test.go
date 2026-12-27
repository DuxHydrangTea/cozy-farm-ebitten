package desktop

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func warehouseUISnapshot(t *testing.T, s *r.State) []byte {
	t.Helper()
	b, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func warehouseUIEnabled(g *riverGame, id int) bool {
	for _, b := range g.warehouseButtons() {
		if b.id == id {
			return b.enabled
		}
	}
	return false
}
func warehouseUIStarter(t *testing.T) *riverGame {
	t.Helper()
	g := farmCheckGame()
	s := g.s
	s.Player = s.Objects[1].Door().Center()
	if !g.openWarehousePanel(1) {
		t.Fatal("starter door")
	}
	return g
}
func TestWarehousePanelPreviewCancelAndFullStack(t *testing.T) {
	g := warehouseUIStarter(t)
	s := g.s
	s.Economy.Bag = map[r.FarmItem]int{r.MilkItem: 12}
	g.warehouseSelectFirst()
	before := warehouseUISnapshot(t, s)
	g.activateWarehouse(whFive)
	g.activateWarehouse(whPreview)
	if g.warehousePanel.focus != whCancel || g.warehousePanel.ticket == nil || !bytes.Equal(before, warehouseUISnapshot(t, s)) {
		t.Fatal("preview mutated or wrong default")
	}
	g.activateWarehouse(whCancel)
	if !bytes.Equal(before, warehouseUISnapshot(t, s)) {
		t.Fatal("cancel changed save")
	}
	g.activateWarehouse(whOne)
	g.activateWarehouse(whPreview)
	g.activateWarehouse(whConfirm)
	if s.WarehouseQty(r.MilkItem) != 1 || s.BagQty(r.MilkItem) != 11 || g.warehousePanel.id == 0 || !g.warehousePanelValid() {
		t.Fatal("first real transfer did not keep modal")
	}
	// A valid full-capacity fixture with exactly three units in the partial stack.
	s.Warehouse.Goods[r.MilkItem] = 35*r.StackLimit + 96
	if !warehouseUIEnabled(g, whMax) || warehouseUIEnabled(g, whFive) || g.warehouseMax() != 3 {
		t.Fatal("matching stack capacity")
	}
	g.activateWarehouse(whFive)
	if g.warehousePanel.amount == 5 {
		t.Fatal("disabled five selected")
	}
	g.activateWarehouse(whMax)
	g.activateWarehouse(whPreview)
	if g.warehousePanel.ticket.Quote().Quantity != 3 {
		t.Fatal("MAX wrong")
	}
	g.activateWarehouse(whConfirm)
	if s.WarehouseQty(r.MilkItem) != 36*r.StackLimit || s.BagQty(r.MilkItem) != 8 || g.warehouseMax() != 0 {
		t.Fatal("full transfer wrong")
	}
	after := warehouseUISnapshot(t, s)
	g.activateWarehouse(whConfirm)
	if !bytes.Equal(after, warehouseUISnapshot(t, s)) {
		t.Fatal("double commit")
	}
}
func TestWarehousePanelAcrossDoorsUpgradeAndWood(t *testing.T) {
	g := warehouseUIStarter(t)
	s := g.s
	s.Wood = 999
	s.Coins = 9999
	s.Economy.Bag = map[r.FarmItem]int{r.MilkItem: 12, r.StoneItem: 99}
	s.Acquire(r.Shed, true)
	o := r.Object{Kind: r.Shed, Foot: r.At(57, 85)}
	if why := s.Place(o, -1, true); why != "" {
		t.Fatal(why)
	}
	i := s.Index(o.Foot)
	g.warehousePanel.selected = r.MilkItem
	g.activateWarehouse(whFive)
	g.activateWarehouse(whPreview)
	g.activateWarehouse(whConfirm)
	if s.WarehouseQty(r.MilkItem) != 5 {
		t.Fatal("deposit")
	}
	s.Player = s.Objects[i].Door().Center()
	if !g.openWarehousePanel(i) {
		t.Fatal("second door")
	}
	g.activateWarehouse(whWithdraw)
	g.activateWarehouse(whFive)
	g.activateWarehouse(whPreview)
	g.activateWarehouse(whConfirm)
	if s.WarehouseQty(r.MilkItem) != 0 || s.BagQty(r.MilkItem) != 12 {
		t.Fatal("cross door")
	}
	for level := 1; level < 3; level++ {
		before := warehouseUISnapshot(t, s)
		old := s.WarehouseCapacity()
		g.activateWarehouse(whUpgrade)
		q := g.warehousePanel.ticket.Quote()
		if q.NewLevel != level+1 || q.BeforeCap != old || q.AfterCap != old+18 || !bytes.Equal(before, warehouseUISnapshot(t, s)) {
			t.Fatal("upgrade preview")
		}
		g.activateWarehouse(whConfirm)
		if s.WarehouseCapacity() != old+18 || s.WarehouseView(i).Level != level+1 {
			t.Fatal("upgrade")
		}
	}
	if warehouseUIEnabled(g, whUpgrade) {
		t.Fatal("max upgrade active")
	}
	s.Objects[i].Stored = 13
	before := warehouseUISnapshot(t, s)
	g.activateWarehouse(whWood)
	if g.warehousePanel.open || !g.inv.open || !g.inv.warehouse || !bytes.Equal(before, warehouseUISnapshot(t, s)) {
		t.Fatal("legacy wood routing")
	}
}
func TestWarehousePanelStaleInputAndOwner(t *testing.T) {
	g := warehouseUIStarter(t)
	s := g.s
	s.Economy.Bag = map[r.FarmItem]int{r.MilkItem: 12}
	g.warehouseSelectFirst()
	g.activateWarehouse(whPreview)
	g.interruptWarehouseInput()
	before := warehouseUISnapshot(t, s)
	g.activateWarehouse(whConfirm)
	if !bytes.Equal(before, warehouseUISnapshot(t, s)) {
		t.Fatal("focus loss committed")
	}
	g.activateWarehouse(whPreview)
	s.Economy.Bag[r.MilkItem]--
	before = warehouseUISnapshot(t, s)
	g.activateWarehouse(whConfirm)
	if !bytes.Equal(before, warehouseUISnapshot(t, s)) || g.warehousePanel.ticket != nil {
		t.Fatal("stale transfer committed")
	}
	g.activateWarehouse(whPreview)
	g.warehouseDirection(r.WarehouseWithdraw)
	if g.warehousePanel.ticket != nil || g.warehousePanel.selected != -1 {
		t.Fatal("direction did not cancel")
	}
	g.warehouseDirection(r.WarehouseDeposit)
	g.activateWarehouse(whPreview)
	s.Player.X++
	if !s.WarehouseView(1).Near {
		t.Fatal("within-range movement fixture")
	}
	before = warehouseUISnapshot(t, s)
	g.activateWarehouse(whConfirm)
	if g.warehousePanel.open || !bytes.Equal(before, warehouseUISnapshot(t, s)) {
		t.Fatal("within-range avatar relocation kept stale modal or committed")
	}
	s.Player = r.At(80, 120).Center()
	if s.WarehouseView(1).Near {
		t.Fatal("expected far from starter")
	}
	before = warehouseUISnapshot(t, s)
	if g.openWarehousePanel(1) {
		t.Fatal("remote warehouse opened")
	}
	g.activateWarehouse(whConfirm)
	if !bytes.Equal(before, warehouseUISnapshot(t, s)) {
		t.Fatal("remote confirm mutated")
	}
	g = warehouseUIStarter(t)
	g.s.Economy.Bag = map[r.FarmItem]int{r.MilkItem: 12}
	g.warehouseSelectFirst()
	g.activateWarehouse(whPreview)
	g.s = r.New()
	before = warehouseUISnapshot(t, g.s)
	g.activateWarehouse(whConfirm)
	if g.warehousePanel.open || !bytes.Equal(before, warehouseUISnapshot(t, g.s)) {
		t.Fatal("reload committed old ticket")
	}
}

func TestWarehousePanelHoneyProduceFilter(t *testing.T) {
	g := warehouseUIStarter(t)
	s := g.s
	s.Economy.Bag = map[r.FarmItem]int{r.HoneyItem: 3, r.RationItem: 1}
	before := warehouseUISnapshot(t, s)
	g.activateWarehouse(whFilter + 2)
	if !slices.Equal(g.warehouseItems(), []r.FarmItem{r.HoneyItem}) || g.warehousePanel.selected != r.HoneyItem {
		t.Fatal("honey missing from produce deposit filter")
	}
	g.activateWarehouse(whFilter + 5)
	if slices.Contains(g.warehouseItems(), r.HoneyItem) {
		t.Fatal("honey misclassified as other")
	}
	if !bytes.Equal(before, warehouseUISnapshot(t, s)) {
		t.Fatal("category filtering mutated save")
	}
	g.activateWarehouse(whFilter + 2)
	g.activateWarehouse(whOne)
	g.activateWarehouse(whPreview)
	g.activateWarehouse(whConfirm)
	if s.WarehouseQty(r.HoneyItem) != 1 || s.BagQty(r.HoneyItem) != 2 {
		t.Fatal("honey deposit failed")
	}
	g.activateWarehouse(whWithdraw)
	g.activateWarehouse(whFilter + 2)
	if !slices.Equal(g.warehouseItems(), []r.FarmItem{r.HoneyItem}) || g.warehousePanel.selected != r.HoneyItem {
		t.Fatal("honey missing from produce withdraw filter")
	}
	g.activateWarehouse(whFilter + 5)
	if slices.Contains(g.warehouseItems(), r.HoneyItem) {
		t.Fatal("stored honey misclassified as other")
	}
	g.activateWarehouse(whFilter + 2)
	g.activateWarehouse(whOne)
	g.activateWarehouse(whPreview)
	g.activateWarehouse(whConfirm)
	if s.WarehouseQty(r.HoneyItem) != 0 || s.BagQty(r.HoneyItem) != 3 {
		t.Fatal("honey withdraw failed")
	}
}
