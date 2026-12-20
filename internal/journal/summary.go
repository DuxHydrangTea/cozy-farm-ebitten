package journal

import f "cozyfarm.local/golang/internal/farm"

type Summary struct {
	Day, Events                                              int
	CoinIn, CoinOut                                          int64
	Gates, Rests, Levels, Seasons                            int
	Accepted, Delivered, Expired, Courier, Arrivals, Rehomes int
	UnitIn, UnitOut, Top, TopDelta                           int
	BySource                                                 [nSources]int
	Limited                                                  bool
}

// Summary is based on all retained rows for this exact day, not a currently
// selected filter and not the profile's wallet or inventory balance.
func (b *Book) Summary(day int) (s Summary) {
	s.Day = day
	if b == nil {
		return
	}
	s.Limited = b.limited
	if day < 1 || day > f.LastDay {
		return
	}
	var net [f.NumItems]int
	for i := 0; i < b.count; i++ {
		e := b.rows[(b.head+Capacity-1-i)%Capacity]
		if e.Day != day {
			continue
		}
		s.Events++
		s.BySource[e.Source]++
		switch e.Kind {
		case Item:
			if e.Item <= 0 || e.Item >= f.NumItems || e.Delta < -f.InventoryLimit || e.Delta > f.InventoryLimit {
				continue
			}
			net[e.Item] += e.Delta
			if e.Delta > 0 {
				s.UnitIn += e.Delta
			} else {
				s.UnitOut -= e.Delta
			}
		case Coins:
			if e.Delta > 0 {
				s.CoinIn += int64(e.Delta)
			} else {
				s.CoinOut -= int64(e.Delta)
			}
		case Gate:
			s.Gates++
		case Sleep:
			s.Rests++
		case Level:
			s.Levels++
		case Season:
			s.Seasons++
		case Accepted:
			s.Accepted++
		case Delivered:
			s.Delivered++
		case Expired:
			s.Expired++
		case Courier:
			s.Courier++
		case Arrived:
			s.Arrivals++
		case Rehomed:
			s.Rehomes++
		}
	}
	magnitude := func(n int) int {
		if n < 0 {
			return -n
		}
		return n
	}
	for i := 1; i < len(net); i++ {
		if magnitude(net[i]) > magnitude(s.TopDelta) {
			s.Top, s.TopDelta = i, net[i]
		}
	}
	return
}
