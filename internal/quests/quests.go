// Package quests ports the two neighbor boards from Cozy Farm's npc.odin.
// It owns durable orders but never moves the player or performs any disk I/O.
package quests

const (
	Empty = iota
	Offered
	Active
	Complete
	Expired
)

type Availability int

const (
	Unavailable Availability = iota
	Late
	BagShort
	PouchFull
	Ready
)
const (
	lastDay  = 1000000
	maxPouch = 1000000000
)
const (
	wheat    = 5
	berry    = 6
	melon    = 7
	pumpkin  = 8
	egg      = 9
	milk     = 10
	wool     = 11
	duckEgg  = 12
	honey    = 13
	bread    = 15
	cheese   = 16
	woolCake = 17
)

type Record struct{ Status, Item, Qty, Reward, OfferDay, Deadline, ClosedDay int }
type Book [2][2]Record

func validDay(d int) bool       { return d >= 1 && d <= lastDay }
func slotOK(npc, slot int) bool { return npc >= 0 && npc < 2 && slot >= 0 && slot < 2 }
func value(item int) int {
	switch item {
	case wheat:
		return 15
	case berry:
		return 27
	case melon:
		return 36
	case pumpkin:
		return 44
	case egg:
		return 30
	case duckEgg:
		return 40
	case milk:
		return 55
	case wool:
		return 67
	case honey:
		return 76
	case bread:
		return 63
	case cheese:
		return 111
	case woolCake:
		return 172
	}
	return 0
}
func Offer(npc, slot, day, level int) Record {
	if !slotOK(npc, slot) || !validDay(day) || level < 0 || level > 4 {
		return Record{}
	}
	crops := [...]int{berry, melon, pumpkin, wheat}
	crop := crops[((day-1)/7)%4]
	if crop == pumpkin && level < 1 {
		crop = wheat
	}
	item := wheat
	qty := 3 + (day+npc+slot)%2
	if npc == 0 {
		switch {
		case slot == 0:
			item, qty = wheat, 2
		case level >= 2 && day%2 == 0:
			item, qty = bread, 2
		default:
			item = crop
		}
	} else {
		item, qty = egg, 3+day%2
		if slot == 1 {
			item, qty = egg, 5
			if level >= 1 {
				item, qty = duckEgg, 3
			}
			if level >= 2 && day%2 == 0 {
				item, qty = milk, 3
			}
			if level >= 3 && day%2 != 0 {
				item, qty = wool, 3
			}
		}
	}
	return Record{Status: Offered, Item: item, Qty: qty, Reward: qty * value(item), OfferDay: day}
}

// Refresh has the same single-transition-per-tick behavior as npc_update. In
// particular, an expired order remains visible until the next day.
func (b *Book) Refresh(day, level int) {
	if b == nil || !validDay(day) || level < 0 || level > 4 {
		return
	}
	for n := range b {
		for i := range b[n] {
			q := &b[n][i]
			switch q.Status {
			case Empty:
				*q = Offer(n, i, day, level)
			case Offered:
				if q.OfferDay < day {
					*q = Offer(n, i, day, level)
				}
			case Active:
				if day > q.Deadline {
					q.Status, q.ClosedDay = Expired, day
				}
			case Complete, Expired:
				if q.ClosedDay < day {
					*q = Offer(n, i, day, level)
				}
			}
		}
	}
}
func (q Record) Valid(day int) bool {
	if !validDay(day) {
		return false
	}
	if q.Status == Empty {
		return q == Record{}
	}
	if q.OfferDay < 1 || q.OfferDay > day || q.Qty < 1 || q.Qty > 10 || value(q.Item) == 0 || q.Reward < q.Qty || q.Reward > q.Qty*5000 {
		return false
	}
	if q.Status == Offered {
		return q.ClosedDay == 0 && q.Deadline == 0
	}
	if q.Deadline != q.OfferDay+1 {
		return false
	}
	switch q.Status {
	case Active:
		return q.ClosedDay == 0
	case Complete:
		return q.ClosedDay >= q.OfferDay && q.ClosedDay <= q.Deadline && q.ClosedDay <= day
	case Expired:
		return q.ClosedDay > q.Deadline && q.ClosedDay <= day
	}
	return false
}
func (q Record) PlayableDeadline() int { return min(lastDay, q.Deadline) }
func (q Record) allowAccept(day int) bool {
	return q.Status == Offered && q.OfferDay == day && day < lastDay && q.Valid(day)
}
func (b *Book) Accept(npc, slot, day int) bool {
	if b == nil || !slotOK(npc, slot) {
		return false
	}
	q := &b[npc][slot]
	if !q.allowAccept(day) {
		return false
	}
	q.Status, q.Deadline = Active, day+1
	return true
}
func (b *Book) DeliveryState(npc, slot, day, coins int, inv [27]int) Availability {
	if b == nil || !slotOK(npc, slot) {
		return Unavailable
	}
	q := b[npc][slot]
	if !q.Valid(day) {
		return Unavailable
	}
	if q.Status == Expired || (q.Status == Active && q.Deadline < day) {
		return Late
	}
	if q.Status != Active {
		return Unavailable
	}
	if inv[q.Item] < q.Qty {
		return BagShort
	}
	if coins < 0 || coins > maxPouch-q.Reward {
		return PouchFull
	}
	return Ready
}

// Deliver requires another deliberate action after Accept. No funds/items are changed if either side would not fit.
func (b *Book) Deliver(npc, slot, day int, coins *int, inv *[27]int) bool {
	if coins == nil || inv == nil || b.DeliveryState(npc, slot, day, *coins, *inv) != Ready {
		return false
	}
	q := &b[npc][slot]
	inv[q.Item] -= q.Qty
	*coins += q.Reward
	q.Status, q.ClosedDay = Complete, day
	return true
}
func (b *Book) DefaultSlot(npc, day, coins int, inv [27]int) int {
	if b == nil || npc < 0 || npc >= len(b) {
		return 0
	}
	ready, active, offered := -1, -1, -1
	for i, q := range b[npc] {
		if b.DeliveryState(npc, i, day, coins, inv) == Ready && (ready < 0 || q.Deadline < b[npc][ready].Deadline) {
			ready = i
		}
		if q.Status == Active && q.Deadline >= day && (active < 0 || q.Deadline < b[npc][active].Deadline) {
			active = i
		}
		if offered < 0 && q.allowAccept(day) {
			offered = i
		}
	}
	if ready >= 0 {
		return ready
	}
	if active >= 0 {
		return active
	}
	return max(0, offered)
}
