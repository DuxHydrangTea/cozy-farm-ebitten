package river

import (
	"fmt"
	"math"
)

// HiveSaveVersion gates durable beekeeping state independently of forestry.
// The marker survives the last reclaimed empty hive or sold honey.
const HiveSaveVersion = 9
const MaxHiveStock = 9999

// HiveCapacity is the canonical V1 capacity by upgrade tier. A zero
// result means invalid level; domain and UI share this exact table.
func HiveCapacity(level int) int {
	switch level {
	case 1:
		return 8
	case 2:
		return 12
	case 3:
		return 18
	default:
		return 0
	}
}

type HiveState struct {
	NextHiveID uint64 `json:"nextHiveId,omitempty"`
}

type HiveMeta struct {
	ID              uint64 `json:"id"`
	Level           int    `json:"level"`
	Honey           int    `json:"honey"`
	NextReadyMinute int    `json:"nextReadyMinute"`
}

// honeyInSaleLedgers includes explicit zero-valued keys: an older snapshot
// cannot introduce the new item's ID even if it says no units are held.
func (s *State) honeyInSaleLedgers() bool {
	if s.Economy != nil {
		e := s.Economy
		if _, ok := e.Bag[HoneyItem]; ok {
			return true
		}
		if _, ok := e.Shipping[HoneyItem]; ok {
			return true
		}
		if e.LatestReceipt != nil {
			for _, row := range e.LatestReceipt.Lines {
				if row.Item == HoneyItem {
					return true
				}
			}
		}
	}
	if s.Warehouse != nil {
		if _, ok := s.Warehouse.Goods[HoneyItem]; ok {
			return true
		}
	}
	return false
}

func hiveQueueHasHoney(q *ProcessingQueue) bool {
	if q == nil {
		return false
	}
	for _, job := range q.Jobs {
		for _, part := range job.Inputs {
			if part.Item == HoneyItem {
				return true
			}
		}
		for _, part := range job.Outputs {
			if part.Item == HoneyItem {
				return true
			}
		}
	}
	return false
}

// HIVE V1 honey is a sale item, not a recipe, gift, order, fair entry, or
// autonomous-stall product. Historical pinned terms and escrow are also
// checked; catalog eligibility alone cannot validate a fabricated snapshot.
func (s *State) honeyInUnsupportedLedgers() bool {
	if s.Economy != nil {
		e := s.Economy
		if e.PlayerStall != nil {
			for _, slot := range e.PlayerStall.Slots {
				if slot.Item == HoneyItem {
					return true
				}
			}
			for _, sale := range e.PlayerStall.Sales {
				if sale.Item == HoneyItem {
					return true
				}
			}
		}
		if e.ProduceFair != nil {
			for _, instance := range e.ProduceFair.Instances {
				for _, entry := range instance.Entries {
					if entry.Item == HoneyItem {
						return true
					}
				}
			}
		}
		if e.ResidentOrders != nil {
			for _, offer := range e.ResidentOrders.Book.Offers {
				if offer.RewardItem != nil && offer.RewardItem.Item == HoneyItem {
					return true
				}
				for _, need := range offer.Needs {
					if need.Item == HoneyItem {
						return true
					}
				}
			}
		}
		if hiveQueueHasHoney(e.Kitchen) {
			return true
		}
	}
	for i := range s.Objects {
		if hiveQueueHasHoney(s.Objects[i].Processing) {
			return true
		}
	}
	return false
}

// ValidateHives is a pure durable-state check shared by native and browser
// readers/writers. Production is settled by Advance, never by this method.
func (s *State) ValidateHives() error {
	bad := fmt.Errorf("dữ liệu nuôi ong không hợp lệ")
	if s == nil {
		return bad
	}
	stock := s.Stock[Hive]
	if stock < 0 || stock > MaxHiveStock || s.honeyInUnsupportedLedgers() {
		return bad
	}
	if s.Hives == nil {
		if stock != 0 || s.Version == HiveSaveVersion || s.honeyInSaleLedgers() {
			return bad
		}
	} else if s.Version < HiveSaveVersion {
		return bad
	}
	var seen map[uint64]bool
	for i := range s.Objects {
		o := &s.Objects[i]
		h := o.Hive
		if o.Kind != Hive {
			if h != nil {
				return fmt.Errorf("%w: metadata tổ trên vật khác tại %v", bad, o.Foot)
			}
			continue
		}
		if h == nil || s.Hives == nil || h.ID == 0 || h.ID > s.Hives.NextHiveID {
			return fmt.Errorf("%w: ID tổ tại %v", bad, o.Foot)
		}
		capacity := s.HiveCapacity(h.Level)
		if capacity <= 0 || h.Honey < 0 || h.Honey > capacity {
			return fmt.Errorf("%w: cấp hoặc lượng mật tại %v", bad, o.Foot)
		}
		// Absolute due time is always in the following cycle after Advance,
		// including when the hive is full. Never bank overdue production.
		// Widen before subtraction to make malicious int values harmless.
		if s.Minutes < 0 || h.NextReadyMinute <= s.Minutes || h.NextReadyMinute > math.MaxInt32 ||
			int64(h.NextReadyMinute)-int64(s.Minutes) > int64(s.hiveFirstCycleMinutes()) {
			return fmt.Errorf("%w: mốc mật tại %v", bad, o.Foot)
		}
		if o.Pen != nil || o.Processing != nil || o.PlantedTree != nil || o.WarehouseID != 0 ||
			o.WarehouseLevel != 0 || len(o.Herd) != 0 || o.Stored != 0 || o.Work != 0 ||
			o.Level != 0 || o.Feed != 0 || o.LegacyGoods != 0 || o.TypeID != "" || o.ChopDamage != 0 {
			return fmt.Errorf("%w: payload không thuộc tổ tại %v", bad, o.Foot)
		}
		if seen == nil {
			seen = make(map[uint64]bool)
		}
		if seen[h.ID] {
			return fmt.Errorf("%w: trùng ID tổ %d", bad, h.ID)
		}
		seen[h.ID] = true
	}
	return nil
}
