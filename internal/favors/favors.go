// Package favors binds one accepted neighbor offer to session-only guidance.
package favors

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/quests"
	"cozyfarm.local/golang/internal/town"
	"cozyfarm.local/golang/internal/world"
)

const coinCapacity = 1000000000

// Ref retains the complete accepted record, not just its reusable board row.
// It may be comparable and copied, but it is never serialized by a profile.
type Ref struct {
	Set       bool
	NPC, Slot int
	Accepted  quests.Record
}
type View struct {
	NPC, Slot                        int
	Record                           quests.Record
	Delivery                         quests.Availability
	Due, Missing, InChest, CoinSpace int
	Farm                             bool
	Destination                      world.Vec
}

func available(g *farm.State, npc, slot int) (quests.Record, quests.Availability, bool) {
	if g == nil || npc < 0 || npc >= len(g.Quests) || slot < 0 || slot >= len(g.Quests[npc]) {
		return quests.Record{}, quests.Unavailable, false
	}
	q := g.Quests[npc][slot]
	status := g.Quests.DeliveryState(npc, slot, g.Day, g.Coins, g.Inv)
	return q, status, status == quests.Ready || status == quests.PouchFull || status == quests.BagShort
}
func Track(g *farm.State, npc, slot int) (Ref, bool) {
	q, _, ok := available(g, npc, slot)
	if !ok {
		return Ref{}, false
	}
	return Ref{true, npc, slot, q}, true
}
func (r Ref) Resolve(g *farm.State) (v View, ok bool) {
	if !r.Set {
		return
	}
	q, s, live := available(g, r.NPC, r.Slot)
	if !live || q != r.Accepted {
		return
	}
	if g.Area != farm.Farm && g.Area != farm.Town {
		return
	}
	v = View{NPC: r.NPC, Slot: r.Slot, Record: q, Delivery: s, Due: q.PlayableDeadline(), Farm: g.Area == farm.Farm}
	if v.Farm {
		v.Destination = world.GateFarm
	} else {
		v.Destination = town.Positions(g.Day, g.Clock)[r.NPC]
	}
	switch s {
	case quests.PouchFull:
		v.CoinSpace = max(0, q.Reward-(coinCapacity-g.Coins))
	case quests.BagShort:
		v.Missing = max(0, q.Qty-g.Inv[q.Item])
		v.InChest = min(v.Missing, max(0, g.Stash[q.Item]))
	}
	return v, true
}
func (r Ref) PhotoSubject(g *farm.State) int {
	if g == nil || g.Area != farm.Town {
		return -1
	}
	if _, ok := r.Resolve(g); !ok {
		return -1
	}
	return r.NPC
}

type Story struct{ Title, Body [2]string }

func (s Story) Copy(vi bool) (string, string) {
	i := 0
	if vi {
		i = 1
	}
	return s.Title[i], s.Body[i]
}

var stories = [2][2]Story{
	{
		{Title: [2]string{"The fountain bench", "Ghế bên đài phun nước"}, Body: [2]string{"I plan tomorrow's garden by the fountain after lunch.", "Sau bữa trưa, mình ngồi bên đài phun nước tính việc vườn."}},
		{Title: [2]string{"Kitchen windows", "Ánh đèn bếp"}, Body: [2]string{"On my way home, I look for warm lights in the windows.", "Trên đường về, mình thích nhìn ánh đèn qua cửa sổ."}},
	},
	{
		{Title: [2]string{"Workshop trail", "Đường đến xưởng"}, Body: [2]string{"The farmhouse and workshop are on the Farm side of town.", "Nhà và xưởng đều ở phía nông trại, bên kia cổng."}},
		{Title: [2]string{"Quiet pens", "Chuồng nhỏ yên tĩnh"}, Body: [2]string{"Before I head home, I pause to listen by the pens.", "Trước khi về, mình dừng lại nghe tiếng động bên chuồng."}},
	},
}

func Stories(npc int) ([2]Story, bool) {
	if npc < 0 || npc >= len(stories) {
		return [2]Story{}, false
	}
	return stories[npc], true
}
