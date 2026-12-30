package river

import (
	"fmt"
	"math"
	"slices"

	"cozyfarm.local/golang/internal/collection"
	"cozyfarm.local/golang/internal/world"
)

type Plot struct {
	OrchardPicked             bool `json:"orchardPicked,omitempty"`
	FirstRealtimeGrowthMinute int  `json:"firstRealtimeGrowthMinute,omitempty"`
	Moist, Growth             float64
	Planted                   bool
	Crop                      Crop `json:"crop,omitempty"`
	Bare                      bool // Missing in older saves, whose plots are already tilled.
}

// CanUproot is the shared Clear check for annual crops, never orchard trees.
// A ripe annual is harvest-only. An unripe plant has no harvest or refund.
func (p Plot) CanUproot() bool {
	return p.Planted && !p.Bare && p.Crop.Valid() && !p.Crop.Orchard() && p.Growth >= 0 && p.Growth < 1
}

const Day = 1440

var Weather = [...]string{"Nắng", "Mây", "Mưa nhẹ", "Mưa lớn", "Mưa thưa", "Mây tan"}

func (s *State) Capacity() int     { return 20 * (1 + s.Level) }
func (s *State) Hour() float64     { return float64(s.Minutes%Day) / 60 }
func (s *State) Rain() float64     { return s.weather().rain() }
func (s *State) Clouds() float64   { return s.weather().clouds() }
func GrowthRate(m float64) float64 { return .25 + .75*min(1, max(0, m/60)) }
func (s *State) Advance(minutes int) {
	if s.RealtimeRules != nil {
		minutes = min(minutes, max(0, s.RealtimeRules.MaxLogicalMinute()-s.Minutes))
	}
	if minutes > 0 && s.Hives != nil {
		// Portable absolute timer limit. Stop only at the last representable
		// active-hive minute, rather than wrapping a future due time on WASM.
		if s.hasPlacedHive() {
			minutes = min(minutes, max(0, math.MaxInt32-1-s.Minutes))
		}
		defer s.advanceHives()
	}
	if minutes > 0 && s.CommunityGarden != nil {
		defer s.settleCommunityGarden()
	}
	// Keep the original map loop for ordinary playing ticks and small farms.
	if minutes >= 60 && len(s.Fields) >= 64 {
		s.advanceDenseFields(minutes)
		return
	}
	w := s.weather()
	for range minutes {
		partial := s.consumeRealtimeFirstPartialMinute()
		if !partial {
			// A dry, clear 24-hour cycle averages exactly 40 points of evaporation.
			loss := 40.0 / Day * (1 - .35*math.Cos(2*math.Pi*s.Hour()/24)) * (1 - .45*w.clouds())
			rain := w.rain()
			for id, p := range s.Fields {
				if p.Bare {
					continue
				}
				if p.Planted && p.Growth < 1 && s.realtimeGrowthAllowed(&p) {
					for range max(1, min(120, s.DebugGrowth)) {
						s.GrowCropMinute(&p)
						if p.Growth >= 1 {
							break
						}
					}
				}
				p.Moist = min(100, max(0, p.Moist+rain*.8-loss))
				s.setField(id, p)
			}
		}
		s.Minutes++
		if s.RealtimeRules != nil {
			s.settleRealtimePensMinute()
			s.settleRealtimeLegacyWork()
		}
		if !partial {
			w.advance()
			s.Phase, s.Remaining, s.Seed = w.phase, w.remaining, w.seed
		}
		if s.Minutes%Day == 360 {
			s.settleRiverDawn()
		}
		if s.Minutes%60 == 0 {
			s.advanceWorkshopHour()
		}
		s.advanceTownMarkets()
	}
}

type riverAdvancePlot struct {
	id int
	p  Plot
}

func (s *State) advanceDenseFields(minutes int) {
	// The same per-minute operations as Advance, but visit a dense slice
	// rather than rewriting the plot map every minute. Dawn and hourly
	// workshop work don't read plot values.
	var local [256]riverAdvancePlot
	dense := local[:0]
	if len(s.Fields) > len(local) {
		dense = make([]riverAdvancePlot, 0, len(s.Fields))
	}
	for id, p := range s.Fields {
		if !p.Bare {
			dense = append(dense, riverAdvancePlot{id: id, p: p})
		}
	}
	w := s.weather()
	growth := max(1, min(120, s.DebugGrowth))
	for range minutes {
		partial := s.consumeRealtimeFirstPartialMinute()
		if !partial {
			loss := 40.0 / Day * (1 - .35*math.Cos(2*math.Pi*s.Hour()/24)) * (1 - .45*w.clouds())
			rain := w.rain()
			for i := range dense {
				p := &dense[i].p
				if p.Planted && p.Growth < 1 && s.realtimeGrowthAllowed(p) {
					for range growth {
						s.GrowCropMinute(p)
						if p.Growth >= 1 {
							break
						}
					}
				}
				p.Moist = min(100, max(0, p.Moist+rain*.8-loss))
			}
		}
		s.Minutes++
		if s.RealtimeRules != nil {
			s.settleRealtimePensMinute()
			s.settleRealtimeLegacyWork()
		}
		if !partial {
			w.advance()
			s.Phase, s.Remaining, s.Seed = w.phase, w.remaining, w.seed
		}
		if s.Minutes%Day == 360 {
			s.settleRiverDawn()
		}
		if s.Minutes%60 == 0 {
			s.advanceWorkshopHour()
		}
		s.advanceTownMarkets()
	}
	for _, e := range dense {
		s.setField(e.id, e.p)
	}
}

func (s *State) advanceWorkshopHour() {
	if s.RealtimeRules != nil {
		return
	}
	for i := range s.Objects {
		o := &s.Objects[i]
		if o.Work > 0 {
			o.Work--
			if o.Work == 0 {
				o.Stored += legacyBatchOutput
			}
			s.markObjectDirty(i)
		}
	}
}

// Local pen coordinates keep animal identities, movement and supplies intact on moves.
func (s *State) AnimalPos(o Object, j int, frac float64) world.Vec {
	p := o.Foot.Add(-1-j/2*2, -2+j%2*3)
	a := o.Herd[j]
	t := (float64(s.Minutes)+frac)/4 + float64(a.ID)
	blend := .5 - .5*math.Cos(math.Pi*t)
	shelter := max(s.Rain(), max(min(1, (s.Hour()-18)/2), min(1, (6-s.Hour())/2)))
	return p.Center().Add(world.Vec{X: 16 * blend * (1 - shelter), Y: -16 * shelter})
}

type Tool int

const (
	Hoe Tool = iota
	Sow
	Pour
	Reap
	Clear
)

var Tools = [...]string{"Cuốc", "Gieo hạt", "Tưới", "Thu hoạch", "Dọn"}

type Status int

const (
	Invalid Status = iota
	Ready
	DryCan
	Full
	BagFull
)

type Target struct {
	Cell
	Status
}

func (s *State) Targets(t Tool, p, dir Cell, level int) []Target {
	if s.InTown() || s.InInterior() {
		return nil
	}
	w, h := 1, 1
	if t == Pour {
		w = [5]int{1, 3, 3, 3, 5}[min(level, s.Level)]
		h = [5]int{1, 1, 3, 5, 5}[min(level, s.Level)]
	}
	var list []Target
	for r := 0; r < h; r++ {
		for c := -w / 2; c <= w/2; c++ {
			q := p.Add(r*dir.Row+c*dir.Col, r*dir.Col-c*dir.Row)
			status := Invalid
			if q.Valid() {
				f, ok := s.Fields[q.ID()]
				switch t {
				case Hoe:
					if (f.Bare || !ok) && s.CanCultivate(q) {
						status = Ready
					}
				case Sow:
					if ok && !f.Bare && !f.Planted && s.SelectedCrop.Valid() && s.BagQty(SeedItem(s.SelectedCrop)) > 0 && s.CanCultivate(q) {
						status = Ready
					}
				case Pour:
					if ok && !f.Bare {
						status = Ready
						if f.Moist >= 100 {
							status = Full
						}
					}
				case Reap:
					if ok && f.Planted && f.Growth >= 1 {
						status = Ready
						item := ProduceItem(f.Crop)
						if !s.CanCarry(item, s.ItemYield(item)) {
							status = BagFull
						}
					}
				case Clear:
					if node, ok := s.SurfaceResourceAt(q); ok {
						status = s.SurfaceTarget(node)
						break
					}
					if f.Planted {
						if f.Crop.Orchard() || f.CanUproot() {
							status = Ready
						}
						break
					}
					i := s.Index(q)
					if i >= 0 && s.Objects[i].IsTree() && !s.canStrikeTree(i) {
						break
					}
					if ok || i >= 0 && s.Objects[i].Kind.Natural() {
						status = Ready
						if i >= 0 && s.Objects[i].Kind == Weed && !s.CanCarry(RationItem, 1) {
							status = BagFull
						}
					}
				}
			}
			list = append(list, Target{q, status})
		}
	}
	if t == Pour {
		slices.SortStableFunc(list, func(a, b Target) int {
			d := world.Dist2(s.Player, a.Center()) - world.Dist2(s.Player, b.Center())
			if d < 0 {
				return -1
			}
			if d > 0 {
				return 1
			}
			return a.ID() - b.ID()
		})
		left := s.Can
		for i, v := range list {
			if v.Status == Ready {
				if left == 0 {
					list[i].Status = DryCan
				} else {
					left--
				}
			}
		}
	}
	return list
}
func (s *State) Use(t Tool, p, dir Cell, level int) int {
	if s.InInterior() {
		return 0
	}
	if t == Clear {
		if node, ok := s.SurfaceResourceAt(p); ok {
			if hit, _ := s.StrikeSurface(node); hit == ResourceHitDamaged || hit == ResourceHitDepleted {
				return 1
			}
			return 0
		}
	}
	n := 0
	fieldTopologyChanged := false
	defer func() {
		if fieldTopologyChanged {
			s.InvalidatePenLayout()
		}
	}()
	for _, q := range s.Targets(t, p, dir, level) {
		if q.Status != Ready {
			continue
		}
		n++
		id := q.ID()
		f, hadField := s.Fields[id]
		switch t {
		case Clear:
			if f.CanUproot() {
				f.Planted, f.Crop, f.Growth = false, CropWheat, 0
				f.OrchardPicked = false
				f.FirstRealtimeGrowthMinute = 0
				s.setField(id, f) // Preserve moisture and the prepared soil for a new seed.
				continue
			}
			idx := s.Index(q.Cell)
			if idx >= 0 && s.Objects[idx].IsTree() {
				if !s.strikeTree(idx) {
					n--
				}
				continue
			}
			if idx >= 0 && s.Objects[idx].Kind == Weed {
				if !s.exchange(0, 0, RationItem, 1) {
					n--
					continue
				}
			}
			s.deleteField(id)
			if hadField {
				fieldTopologyChanged = true
			}
			s.Remove(idx)
			continue
		case Hoe:
			if !hadField {
				fieldTopologyChanged = true
			}
			f.Bare = false
		case Sow:
			if !s.exchange(SeedItem(s.SelectedCrop), 1, 0, 0) {
				n--
				continue
			}
			f.Planted, f.Crop, f.Growth = true, s.SelectedCrop, 0
			f.OrchardPicked = false
			if s.RealtimeRules != nil {
				f.FirstRealtimeGrowthMinute = s.Minutes + 2
			}
		case Pour:
			f.Moist = 100
			s.Can--
		case Reap:
			xp := cropHarvestXP(f)      // capture the completed cycle before changing the plot
			item := ProduceItem(f.Crop) // original crop before annual reset
			qty := s.ItemYield(item)
			next, err := s.planCollectionAcquisition(collection.Harvest, []ItemAmount{{item, qty}})
			if err != nil || !s.exchange(0, 0, item, qty) {
				n--
				continue
			}
			if f.Crop.Orchard() {
				f.Growth = orchardFruitingStart
				if s.RealtimeRules != nil {
					f.OrchardPicked = true
					f.FirstRealtimeGrowthMinute = s.Minutes + 2
				}
			} else {
				f.Planted, f.Crop, f.Growth = false, CropWheat, 0
				f.OrchardPicked = false
				f.FirstRealtimeGrowthMinute = 0
			}
			s.Harvest++
			if s.Harvest == 3 {
				s.Stock[Lamp]++
			}
			s.setField(id, f)
			s.installCollection(next) // successful actual yield and plot change
			s.AwardXP(xp)
			continue
		}
		s.setField(id, f)
	}
	return n
}
func (s *State) Acquire(k Kind, craft bool) string {
	if k == Hive {
		return "Dùng thao tác tổ ong"
	}
	if s.InInterior() {
		return "Dùng kho nội thất trong nhà"
	}
	if (k < Barn && k != Shed) || k >= Count || k == Path || k.Natural() {
		return "Không có mẫu"
	}
	if k == Lamp && s.Harvest < 3 {
		return "Gặt 3 ô để mở mẫu đèn"
	}
	if (k == Silo || k == Shed) && (s.Stock[k] < 0 || s.Stock[k] == int(^uint(0)>>1)) {
		return "Kho xây dựng đã đầy"
	}
	cost := s.BuildCost(k, craft)
	if craft {
		if s.Wood < cost {
			return "Thiếu vật liệu • Dùng 5 để dọn cây, đá"
		}
		s.Wood -= cost
	} else {
		if s.Coins < cost {
			return "Thiếu xu"
		}
		s.Coins -= cost
	}
	s.Stock[k]++
	if k == Shed {
		s.MarkWarehouseAcquired()
	}
	if k == Silo && s.Silo == nil {
		s.Silo = &SiloReserve{}
		s.setZoneVersion()
	}
	return "Đã thêm vào kho xây dựng"
}
func (s *State) Upgrade() string {
	if s.InInterior() {
		return "Ra ngoài để nâng bình tưới"
	}
	if s.Level == 4 {
		return "Bình đã đạt cấp tối đa"
	}
	price := s.CoinScale(25)
	if s.Coins < price {
		return fmt.Sprintf("Cần %d xu", price)
	}
	s.Coins -= price
	s.Level++
	s.Can = s.Capacity()
	return "Đã nâng cấp bình"
}

// Nearby uses the closest usable entrance, preferring an explicitly aimed building.
func (s *State) Nearby(target Cell) int {
	if s.InTown() || s.InInterior() {
		return -1
	}
	best, distance := -1, 25.0*25
	for i, o := range s.Objects {
		if !o.Kind.Interactive() {
			continue
		}
		d := world.Dist2(o.Door().Center(), s.Player)
		if d <= 25*25 && o.Covers(target) {
			return i
		}
		if d <= distance {
			best, distance = i, d
		}
	}
	return best
}

// CanRefillAt reports whether an explicit water target is within refill reach.
func (s *State) CanRefillAt(p Cell) bool {
	return s.CanRefillFrom(p, s.Player)
}

// CanRefillFrom observes the same water reach rule at explicit feet without
// copying an entire State. Callers still establish the pose independently.
func (s *State) CanRefillFrom(p Cell, feet world.Vec) bool {
	return !s.InTown() && !s.InInterior() && p.Valid() && Land(p) == Water && world.Dist2(p.Center(), feet) <= 76*76
}

func (s *State) Interact(p Cell) string {
	if s.InTown() || s.InInterior() {
		return ""
	}
	if s.CanRefillAt(p) {
		s.Can = s.Capacity()
		return "Đã châm đầy bình"
	}
	if i := s.Nearby(p); i >= 0 {
		o := &s.Objects[i]
		switch o.Kind {
		case House:
			if s.Realtime != nil {
				return "Giờ thực · Nghỉ ngơi không tua thời gian"
			}
			// Compute the delay from the same calendar day the input and
			// shipping preview promise, without multiplying an absolute day.
			wait := (s.NextDawnDay()-s.Minutes/Day)*Day + 360 - s.Minutes%Day
			s.Advance(wait)
			s.Player = o.Door().Center()
			return "Chào buổi sáng"
		case Well:
			s.Can = s.Capacity()
			return "Đã châm đầy bình"
		case Shed:
			if s.Wood > 0 {
				o.Stored += s.Wood
				s.Wood = 0
				s.markObjectDirty(i)
				return "Đã cất vật liệu"
			}
			if o.Stored > 0 {
				s.Wood = o.Stored
				o.Stored = 0
				s.markObjectDirty(i)
			}
			return "Đã lấy vật liệu"
		case Barn, Coop:
			return "Mở bảng chuồng để nạp máng, thu sản phẩm hoặc mua con"
		case Mill, Glass, Windmill:
			// Retain the world interaction used by older callers; the
			// desktop uses explicit start and sell commands instead.
			p := s.PlanLegacyBatch(i)
			switch p.State {
			case LegacyBatchReady:
				if s.SellLegacyBatch(i) > 0 {
					return "Đã bán sản phẩm"
				}
				return "Không thể bán mẻ này"
			case LegacyBatchRunning:
				return "Đang sản xuất"
			}
			if s.StartLegacyBatch(i) {
				return "Đã bắt đầu mẻ vật liệu"
			}
			return "Cần 2 vật liệu"
		case Stall:
			if s.Wood == 0 {
				return "Không có vật liệu"
			}
			if !s.SellStallMaterials(i, s.Wood) {
				return "Không thể bán vật liệu"
			}
			return "Đã bán vật liệu"
		}
	}
	return "Đứng gần cửa hoặc hướng về mặt nước"
}

func (p Plot) valid() bool {
	return p.Crop.Valid() &&
		(p.Planted || p.Crop == CropWheat) &&
		(!p.Bare || !p.Planted && p.Growth == 0 && p.Moist == 0) &&
		p.Moist >= 0 && p.Moist <= 100 &&
		p.Growth >= 0 && p.Growth <= 1
}

// Do not invent a full biological/weather minute from the initial partial
// minute after explicit migration. Calendar deadlines still advance at the
// real minute boundary. This durable guard is consumed once, not per reload.
func (s *State) consumeRealtimeFirstPartialMinute() bool {
	if s.RealtimeRules == nil || !s.RealtimeFirstPartialMinute {
		return false
	}
	s.RealtimeFirstPartialMinute = false
	return true
}
