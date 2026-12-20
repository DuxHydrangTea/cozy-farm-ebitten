package orders

import (
	f "cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/quests"
)

type Fit struct {
	Courier                            Offer
	CourierStock                       bool
	NPCStock, NPCReady, NPCWithCourier int
	BagGap, Space, Payout, CoinGap     int
}

// CoFit projects up to four active due-today neighbors and one optional
// Courier, across the same pouch and actual bag; Chest goods do not count.
func CoFit(g *f.State) (v Fit) {
	if g == nil || g.Coins < 0 || g.Coins > CoinMax {
		return
	}
	v.Space = CoinMax - g.Coins
	v.Courier = Quote(g, false)
	v.CourierStock = v.Courier.Status == Ready || v.Courier.Status == PouchFull
	var req [4]quests.Record
	n := 0
	for a, board := range g.Quests {
		for b, q := range board {
			if q.Status != quests.Active || q.PlayableDeadline() != g.Day || q.Item <= 0 || q.Item >= f.NumItems || q.Qty < 1 || q.Reward <= 0 {
				continue
			}
			s := g.Quests.DeliveryState(a, b, g.Day, g.Coins, g.Inv)
			if s != quests.Ready && s != quests.PouchFull {
				continue
			}
			req[n] = q
			n++
		}
	}
	best := -1
	for mask := 0; mask < 1<<n; mask++ {
		var bag [f.NumItems]int
		num, total := 0, 0
		fits := true
		for j, q := range req[:n] {
			if mask&(1<<j) == 0 {
				continue
			}
			bag[q.Item] += q.Qty
			if bag[q.Item] > g.Inv[q.Item] {
				fits = false
				break
			}
			num++
			total += q.Reward
		}
		if !fits {
			continue
		}
		v.NPCStock = max(v.NPCStock, num)
		if total <= v.Space {
			v.NPCReady = max(v.NPCReady, num)
		}
		if !v.CourierStock {
			continue
		}
		i := v.Courier.Item
		sum := total + v.Courier.Reward
		gap := max(0, bag[i]+v.Courier.Amount-g.Inv[i])
		if gap == 0 && sum <= v.Space {
			v.NPCWithCourier = max(v.NPCWithCourier, num)
		}
		if num > best || num == best && (gap < v.BagGap || gap == v.BagGap && sum < v.Payout) {
			best = num
			v.BagGap = gap
			v.Payout = sum
		}
	}
	if v.CourierStock {
		v.CoinGap = max(0, v.Payout-v.Space)
	}
	return
}

type Impact struct {
	NPCLost, JointLost int
	CourierLost        bool
}

func (v Impact) Risky() bool { return v.NPCLost > 0 || v.CourierLost || v.JointLost > 0 }

// DepositImpact reports ordinary loss first; a joint-only warning is used only
// if both the Courier and individually feasible neighbor count remain unchanged.
func DepositImpact(g *f.State, item, n int) (v Impact) {
	if g == nil || item <= 0 || item >= f.NumItems || n <= 0 || n > f.InventoryLimit || g.Inv[item] < n {
		return
	}
	a := CoFit(g)
	copy := *g
	copy.Inv[item] -= n
	b := CoFit(&copy)
	v.NPCLost = max(0, a.NPCReady-b.NPCReady)
	v.CourierLost = a.Courier.Status == Ready && b.Courier.Status != Ready
	if v.NPCLost == 0 && !v.CourierLost && a.Courier.Status == Ready && b.Courier.Status == Ready {
		v.JointLost = max(0, a.NPCWithCourier-b.NPCWithCourier)
	}
	return
}
