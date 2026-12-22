package river

import "fmt"

// FarmItem IDs are persistent: keep the crop and seed ranges stable when adding crops.
type FarmItem int

const (
	seedBase    FarmItem = 0
	produceBase FarmItem = 32
	RationItem  FarmItem = 64 + iota - 2
	EggItem
	MilkItem
	FlourItem
	CheeseItem
	LegacyItem
	FarmItemCount
)
const BagSlots = 36
const StackLimit = 99
const ledgerLimit = 1000000

func SeedItem(c Crop) FarmItem {
	if !c.Valid() {
		return -1
	}
	return seedBase + FarmItem(c)
}
func ProduceItem(c Crop) FarmItem {
	if !c.Valid() {
		return -1
	}
	return produceBase + FarmItem(c)
}
func (i FarmItem) valid() bool {
	return i >= 0 && (i < FarmItem(cropCount) || i >= produceBase && i < produceBase+FarmItem(cropCount) || i >= RationItem && i < FarmItemCount)
}
func (i FarmItem) Name() string {
	switch {
	case !i.valid():
		return "—"
	case i < produceBase:
		return "Hạt " + Crop(i).Name()
	case i < RationItem:
		return Crop(i - produceBase).Name()
	}
	return [...]string{"Khẩu phần", "Trứng", "Sữa", "Bột mì", "Phô mai", "Sản phẩm cũ"}[i-RationItem]
}
func (i FarmItem) Price() int {
	if !i.valid() {
		return 0
	}
	if i >= produceBase && i < RationItem {
		return Crop(i - produceBase).HarvestCoins()
	}
	switch i {
	case EggItem:
		return 5
	case MilkItem:
		return 8
	case FlourItem:
		return 8
	case CheeseItem:
		return 11
	case LegacyItem:
		return 5
	}
	return 0
}
func SeedPrice(c Crop) int {
	if !c.Valid() {
		return 0
	}
	return max(2, (c.HarvestCoins()+2)/3)
}

type FarmEconomy struct {
	Version                  int
	Bag                      map[FarmItem]int
	Shipping                 map[FarmItem]int
	LastPaidDay, LastPayment int
	LastForageDay            int
}

func careDay(m int) int {
	if m < 360 {
		return -1
	}
	return (m - 360) / Day
}
func starterEconomy(m int) *FarmEconomy {
	return &FarmEconomy{Version: 1, Bag: map[FarmItem]int{SeedItem(CropWheat): 12, RationItem: 9}, Shipping: make(map[FarmItem]int), LastPaidDay: careDay(m), LastForageDay: -2}
}

// Only call after decoding a legacy state: old generic goods retained separately at their old sale value.
func (s *State) MigrateFarm() {
	if s.Economy != nil {
		return
	}
	s.LegacyEconomyLoaded = true
	s.Economy = starterEconomy(s.Minutes)
	for i := range s.Objects {
		o := &s.Objects[i]
		for j := range o.Herd {
			o.LegacyGoods += o.Herd[j].Goods
			o.Herd[j].Goods = 0
		}
	}
}
func (s *State) BagQty(i FarmItem) int {
	if s.Economy == nil || !i.valid() {
		return 0
	}
	return s.Economy.Bag[i]
}
func (s *State) ShipQty(i FarmItem) int {
	if s.Economy == nil || !i.valid() {
		return 0
	}
	return s.Economy.Shipping[i]
}
func slotCount(n int) int {
	if n <= 0 {
		return 0
	}
	return 1 + (n-1)/StackLimit
}
func usedSlots(m map[FarmItem]int) int {
	k := 0
	for _, n := range m {
		k += slotCount(n)
	}
	return k
}
func (s *State) CanCarry(i FarmItem, n int) bool {
	if s.Economy == nil || !i.valid() || n <= 0 || n > BagSlots*StackLimit {
		return false
	}
	b := s.Economy.Bag
	o := b[i]
	return usedSlots(b)-slotCount(o)+slotCount(o+n) <= BagSlots
}

// Trade items atomically. Releasing the last stack may free a needed output slot.
func (s *State) exchange(in FarmItem, take int, out FarmItem, give int) bool {
	if s.Economy == nil || take < 0 || give < 0 || give > BagSlots*StackLimit || take > 0 && !in.valid() || give > 0 && !out.valid() {
		return false
	}
	b := s.Economy.Bag
	if take > 0 {
		if b[in] < take {
			return false
		}
		b[in] -= take
	}
	if give > 0 && !s.CanCarry(out, give) {
		if take > 0 {
			b[in] += take
		}
		return false
	}
	if take > 0 && b[in] == 0 {
		delete(b, in)
	}
	if give > 0 {
		b[out] += give
	}
	return true
}
func (s *State) BuySeeds(c Crop, n int) bool { return s.buy(SeedItem(c), SeedPrice(c), n) }
func (s *State) BuyFeed(n int) bool          { return s.buy(RationItem, 3, n) }
func (s *State) buy(i FarmItem, price, n int) bool {
	if price <= 0 || n <= 0 || n > BagSlots*StackLimit || s.Coins/price < n || !s.exchange(0, 0, i, n) {
		return false
	}
	s.Coins -= price * n
	return true
}
func (s *State) CutFodder() bool {
	if s.Economy == nil {
		return false
	}
	day := careDay(s.Minutes)
	if s.Economy.LastForageDay == day || !s.exchange(0, 0, RationItem, 3) {
		return false
	}
	s.Economy.LastForageDay = day
	return true
}
func (s *State) ProcessFarm(recipe int) bool {
	switch recipe {
	case 0:
		return s.exchange(ProduceItem(CropWheat), 1, RationItem, 3)
	case 1:
		return s.exchange(ProduceItem(CropWheat), 1, FlourItem, 1)
	case 2:
		return s.exchange(MilkItem, 1, CheeseItem, 1)
	}
	return false
}
func (s *State) Ship(i FarmItem, n int) bool {
	if i.Price() <= 0 || n <= 0 || s.Economy == nil || s.ShipQty(i) > ledgerLimit-n || !s.exchange(i, n, 0, 0) {
		return false
	}
	s.Economy.Shipping[i] += n
	return true
}
func (s *State) WithdrawShip(i FarmItem, n int) bool {
	if i.Price() <= 0 || n <= 0 || s.ShipQty(i) < n || !s.exchange(0, 0, i, n) {
		return false
	}
	s.Economy.Shipping[i] -= n
	if s.ShipQty(i) == 0 {
		delete(s.Economy.Shipping, i)
	}
	return true
}
func (s *State) ShipmentValue() int {
	if s.Economy == nil {
		return 0
	}
	sum := 0
	for i, n := range s.Economy.Shipping {
		sum += i.Price() * n
	}
	return sum
}
func (s *State) pen(i int) *Object {
	if i < 0 || i >= len(s.Objects) || !s.Objects[i].Kind.Pen() {
		return nil
	}
	return &s.Objects[i]
}
func (s *State) FeedPen(i int) int {
	o := s.pen(i)
	if o == nil {
		return 0
	}
	n := min(3*len(o.Herd)-o.Feed, s.BagQty(RationItem))
	if n <= 0 || !s.exchange(RationItem, n, 0, 0) {
		return 0
	}
	o.Feed += n
	return n
}
func (s *State) BuyAnimal(i int) bool {
	o := s.pen(i)
	if o == nil || len(o.Herd) >= 4 {
		return false
	}
	cost := 36
	if o.Kind == Barn {
		cost = 84
	}
	if s.Coins < cost {
		return false
	}
	s.Coins -= cost
	s.NextAnimal++
	o.Herd = append(o.Herd, Animal{ID: s.NextAnimal})
	return true
}
func (s *State) CollectPen(i int) bool {
	o := s.pen(i)
	if o == nil || s.Economy == nil {
		return false
	}
	n := 0
	for _, a := range o.Herd {
		n += a.Goods
	}
	g := EggItem
	if o.Kind == Barn {
		g = MilkItem
	}
	legacy := o.LegacyGoods
	// Old saves may contain more legacy goods than fit in an empty bag. Collect those in safe batches.
	if legacy > 0 {
		available := (BagSlots - usedSlots(s.Economy.Bag)) * StackLimit
		if old := s.BagQty(LegacyItem); old%StackLimit != 0 {
			available += StackLimit - old%StackLimit
		}
		if n > 0 {
			available -= max(0, slotCount(s.BagQty(g)+n)-slotCount(s.BagQty(g))) * StackLimit
		}
		legacy = min(legacy, max(0, available))
	}
	if n+legacy <= 0 || n > 0 && !s.exchange(0, 0, g, n) {
		return false
	}
	if legacy > 0 && !s.exchange(0, 0, LegacyItem, legacy) {
		if n > 0 {
			s.exchange(g, n, 0, 0)
		}
		return false
	}
	for j := range o.Herd {
		o.Herd[j].Goods = 0
	}
	o.LegacyGoods -= legacy
	return true
}
func (s *State) settleFarm() {
	if s.Economy == nil {
		return
	}
	day := careDay(s.Minutes)
	if day <= s.Economy.LastPaidDay {
		return
	}
	s.Economy.LastPayment = s.ShipmentValue()
	s.Coins += s.Economy.LastPayment
	clear(s.Economy.Shipping)
	s.Economy.LastPaidDay = day
	for i := range s.Objects {
		o := &s.Objects[i]
		if !o.Kind.Pen() || len(o.Herd) == 0 {
			continue
		}
		// Rotate first eligible animal so shortages do not permanently favor one stall.
		for j := 0; j < len(o.Herd) && o.Feed > 0; j++ {
			a := &o.Herd[(day+j)%len(o.Herd)]
			if a.Goods >= 3 {
				continue
			}
			o.Feed--
			a.Goods++
		}
	}
}
func (s *State) ValidateEconomy() error {
	bad := fmt.Errorf("dữ liệu hàng hóa hoặc máng ăn không hợp lệ")
	e := s.Economy
	if e == nil || e.Version != 1 || e.Bag == nil || e.Shipping == nil || e.LastPaidDay > careDay(s.Minutes) || e.LastPaidDay < -1 || e.LastForageDay > careDay(s.Minutes) || e.LastForageDay < -2 || e.LastPayment < 0 {
		return bad
	}
	for i, n := range e.Bag {
		if !i.valid() || n < 0 || n > StackLimit*BagSlots {
			return bad
		}
	}
	if usedSlots(e.Bag) > BagSlots {
		return bad
	}
	for i, n := range e.Shipping {
		if i.Price() <= 0 || n < 0 || n > ledgerLimit {
			return bad
		}
	}
	for _, o := range s.Objects {
		if o.Feed < 0 || o.Feed > 12 || o.LegacyGoods < 0 || o.LegacyGoods > ledgerLimit || !o.Kind.Pen() && (o.Feed > 0 || o.LegacyGoods > 0) {
			return bad
		}
		for _, a := range o.Herd {
			if a.Goods < 0 || a.Goods > 3 {
				return bad
			}
		}
	}
	return nil
}

func (c Crop) WetDays() float64 { return c.rule().days }
