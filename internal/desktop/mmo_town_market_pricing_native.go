//go:build !js

package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"slices"
)

func mmoMarketItems(s *r.State, mode r.MarketMode) []r.FarmItem {
	var items []r.FarmItem
	for i := r.FarmItem(0); i < r.FarmItemCount; i++ {
		if s.BagQty(i) <= 0 {
			continue
		}
		if mode == r.MarketStallMode {
			if _, ok := s.StallUnitPrice(i, 100); !ok {
				continue
			}
		} else {
			if _, ok := r.FairEntryCategory(i); !ok {
				continue
			}
		}
		items = append(items, i)
	}
	return items
}
func mmoMarketDefaultDay(s *r.State) int {
	day := r.FairCalendarDay(s.Minutes)
	if r.IsFairDay(day) {
		return day
	}
	return r.FairNextDay(s.Minutes)
}
func mmoMarketDays(s *r.State) []int {
	day := mmoMarketDefaultDay(s)
	days := []int{day}
	if next := r.FairNextDay(s.Minutes); next != day {
		days = append(days, next)
	}
	for d := range s.FairMarketView().Instances {
		if !slices.Contains(days, d) {
			days = append(days, d)
		}
	}
	slices.Sort(days)
	return days
}
func (p *mmoTownMarketUI) req(action r.MarketAction) r.MarketRequest {
	return r.MarketRequest{Action: action, Slot: p.slot, Quantity: p.qty, Percent: p.percent, Item: p.item, Day: p.day}
}
func (p *mmoTownMarketUI) limits(s *r.State) (deposit, withdraw int) {
	if p.slot < 0 || p.slot >= r.StallSlotCount {
		return 0, 0
	}
	m := s.PlayerMarketView()
	x := m.Slots[p.slot]
	if m.IsOpen {
		return 0, 0
	}
	if _, ok := s.StallUnitPrice(p.item, p.percent); ok && (x.Quantity == 0 || x.Item == p.item) {
		deposit = max(0, min(s.BagQty(p.item), s.StallSlotLimit(p.item)-x.Quantity))
	}
	if x.Quantity > 0 {
		withdraw = min(x.Quantity, s.ItemRoom(x.Item))
	}
	return
}

const (
	tmClose = 2000 + iota
	tmRefresh
	tmStock
	tmHistory
	tmPrev
	tmNext
	tmMinus
	tmPlus
	tmOne
	tmLot
	tmDepositMax
	tmWithdrawMax
	tm90
	tm100
	tm110
	tmDeposit
	tmWithdraw
	tmPrice
	tmToggle
	tmCollect
	tmDayPrev
	tmDayNext
	tmEntry
	tmOrder
	tmClaim2
	tmClaim4
	tmCancel
	tmConfirm
	tmSlot   = 2100
	tmItem   = 2200
	tmReturn = 2300
)
const tmPageSize = 7
