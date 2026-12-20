// Package journal implements Odin's bounded transient Farm Daybook.
// It never opens save data or reconstructs history from an inventory.
package journal

import (
	"math"

	f "cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/quests"
)

const Capacity = 36

type Source int

const (
	Farm Source = iota
	Trade
	Quest
	Travel
	nSources
)

type Kind int

const (
	Item Kind = iota
	Coins
	Level
	Sleep
	Gate
	Season
	Accepted
	Delivered
	Expired
	Courier
	Arrived
	Rehomed
	nKinds
)

type Filter int

const (
	All Filter = iota
	FarmOnly
	TradeOnly
	QuestOnly
	TravelOnly
	nFilters
)

type Neighbor int

const (
	EveryNeighbor Neighbor = iota
	MiraOnly
	TheoOnly
)

type Event struct {
	Kind                                      Kind
	Source                                    Source
	Item, Delta, Day, Minute, Neighbor, Beast int
}
type Book struct {
	rows        [Capacity]Event
	head, count int
	limited     bool
}

func (b *Book) Count() int {
	if b == nil {
		return 0
	}
	return b.count
}
func (b *Book) Limited() bool { return b != nil && b.limited }
func (b *Book) Add(e Event) {
	if b == nil || e.Kind < 0 || e.Kind >= nKinds || e.Day < 1 || e.Day > f.LastDay || e.Source < 0 || e.Source >= nSources {
		return
	}
	if b.count >= Capacity {
		b.limited = true
	}
	b.rows[b.head] = e
	b.head = (b.head + 1) % Capacity
	b.count = min(Capacity, b.count+1)
}
func (b *Book) Visible(which Filter, whose Neighbor) []Event {
	if b == nil {
		return nil
	}
	out := make([]Event, 0, b.count)
	for i := 0; i < b.count; i++ {
		e := b.rows[(b.head+Capacity-1-i)%Capacity]
		pass := which == All ||
			which == FarmOnly && (e.Source == Farm || e.Source == Travel) ||
			which == TradeOnly && e.Source == Trade ||
			which == QuestOnly && e.Source == Quest ||
			which == TravelOnly && e.Source == Travel && e.Kind == Gate
		if !pass {
			continue
		}
		if which == QuestOnly && whose != EveryNeighbor {
			if (e.Kind != Accepted && e.Kind != Delivered && e.Kind != Expired) || e.Neighbor != int(whose)-1 {
				continue
			}
		}
		out = append(out, e)
	}
	return out
}

type Stamp struct {
	Day, Area, Level, Coins, OrderClaimDay int
	Stock                                  [f.NumItems]int
	Animals                                [20]int
	Quests                                 quests.Book
}

func Probe(g *f.State) (p Stamp) {
	if g == nil {
		return
	}
	p.Day, p.Area, p.Level, p.Coins, p.OrderClaimDay = g.Day, g.Area, g.Level, g.Coins, g.OrderClaimDay
	p.Stock, p.Quests = g.Inv, g.Quests
	for i, a := range g.Animals {
		p.Animals[i] = a.Kind
	}
	return
}
func Minute(clock float64) int {
	if math.IsNaN(clock) || math.IsInf(clock, 0) {
		return 360
	}
	clock = max(0, min(f.DayLength, clock))
	if clock >= f.Dusk {
		return min(1439, 1200+int((clock-f.Dusk)*2))
	}
	return 360 + int(clock*1.75)
}

// Record captures committed state deltas only. Call once across a real action
// or world tick, never across opening/replacing a profile or a sandbox swap.
func (b *Book) Record(before Stamp, g *f.State, source Source) {
	if b == nil || g == nil || before.Day < 1 || before.Day > f.LastDay || g.Day < before.Day ||
		g.Day > f.LastDay || g.Day-before.Day > 1 || source < 0 || source >= nSources {
		return
	}
	base := Event{Source: source, Day: g.Day, Minute: Minute(g.Clock)}
	add := func(k Kind, delta, item, neighbor, beast int, origin Source) {
		e := base
		e.Kind, e.Delta, e.Item, e.Neighbor, e.Beast, e.Source = k, delta, item, neighbor, beast, origin
		b.Add(e)
	}
	if g.Day != before.Day {
		add(Sleep, g.Day-before.Day, 0, 0, 0, Farm)
		if f.Season(g.Day) != f.Season(before.Day) {
			add(Season, f.Season(g.Day), 0, 0, 0, Farm)
		}
	}
	if g.Area != before.Area {
		add(Gate, g.Area, 0, 0, 0, Travel)
	}
	if g.Level != before.Level {
		add(Level, g.Level, 0, 0, 0, source)
	}
	if d := g.Coins - before.Coins; d != 0 {
		add(Coins, d, 0, 0, 0, source)
	}
	for i := 1; i < f.NumItems; i++ {
		if d := g.Inv[i] - before.Stock[i]; d != 0 {
			add(Item, d, i, 0, 0, source)
		}
	}
	if g.Quests != before.Quests {
		for n, board := range g.Quests {
			for i, q := range board {
				old := before.Quests[n][i]
				if old.OfferDay != q.OfferDay || old.Item != q.Item || old.Qty != q.Qty || old.Reward != q.Reward || old.Status == q.Status {
					continue
				}
				switch {
				case old.Status == quests.Offered && q.Status == quests.Active:
					add(Accepted, q.Qty, q.Item, n, 0, Quest)
				case old.Status == quests.Active && q.Status == quests.Complete:
					add(Delivered, q.Qty, q.Item, n, 0, Quest)
				case old.Status == quests.Active && q.Status == quests.Expired:
					add(Expired, q.Qty, q.Item, n, 0, Quest)
				}
			}
		}
	}
	if source == Quest && before.OrderClaimDay < g.Day && g.OrderClaimDay == g.Day {
		i := f.Rule(f.DailyRequestCrop(g.Day)).Produce
		if i > 0 && i < f.NumItems {
			if d := before.Stock[i] - g.Inv[i]; d > 0 {
				add(Courier, d, i, 0, 0, Quest)
			}
		}
	}
	for i, k := range before.Animals {
		other := g.Animals[i].Kind
		if k == 0 && other >= f.Chicken && other <= f.Bee && source == Trade {
			add(Arrived, 0, 0, 0, other, Trade)
		}
		if other == 0 && k >= f.Chicken && k <= f.Bee && source == Farm {
			add(Rehomed, 0, 0, 0, k, Farm)
		}
	}
}
