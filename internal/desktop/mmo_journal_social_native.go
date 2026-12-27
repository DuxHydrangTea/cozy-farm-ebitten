//go:build !js

package desktop

import (
	"fmt"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

func journalTownAction(kind protocol.CommandType) bool {
	switch kind {
	case protocol.CommandCollectionObserve, protocol.CommandResidentGreet, protocol.CommandResidentGift, protocol.CommandGardenDonate, protocol.CommandGardenClaim, protocol.CommandGardenInauguration:
		return true
	default:
		return false
	}
}
func journalSocialProjection(c mmoJournalContext) (*r.State, r.TownPoseTime, string, r.GardenView, bool) {
	if c.Mode != "town" || c.State == nil || c.State.Realtime == nil || !freshTownFrame(c.Now, c.TownFrame) || c.Lease.TownGeneration == 0 || c.Lease.FarmGeneration != 0 {
		return nil, r.TownPoseTime{}, "", r.GardenView{}, false
	}
	s, ok := mmoTownProjection(c.State, c.TownFrame)
	if !ok {
		return nil, r.TownPoseTime{}, "", r.GardenView{}, false
	}
	// Match the server's authoritative social clock from the installed cursor.
	// No wall clock extrapolation, NPC movement simulation, or local Advance.
	clock := r.RealtimeTownPoseTime(float64(time.Unix(s.Realtime.AppliedUnix, 0).UTC().Second()))
	return s, clock, s.NearbyAffinityResidentAt(clock), s.CommunityGardenView(), true
}
func journalGardenName(k r.GardenMaterial) string {
	switch k {
	case r.GardenWood:
		return "Gỗ"
	case r.GardenStone:
		return "Đá"
	case r.GardenWheat:
		return "Lúa mì"
	case r.GardenCoins:
		return "Xu"
	}
	return ""
}
func (j *mmoJournalUI) nearbyRows(c mmoJournalContext) []mmoJournalRow {
	s, clock, id, garden, ok := journalSocialProjection(c)
	if !ok {
		return nil
	}
	var rows []mmoJournalRow
	social := j.nearbyMode
	if social == "" {
		if id != "" {
			social = "resident"
		} else {
			social = "garden"
		}
	}
	rows = append(rows, journalRow("nearby:resident", "Cư dân ở gần", box{90, 176, 308, 42}, id != "", social == "resident"), journalRow("nearby:garden", "Vườn cộng đồng", box{410, 176, 308, 42}, garden.NearBoard, social == "garden"))
	if social == "resident" && id != "" {
		v := s.ResidentAffinityAt(id, clock)
		label := "Chào " + v.Name
		if v.TalkToday {
			label += " · Đã chào hôm nay"
		}
		rows = append(rows, j.action(c, "greet:"+id, label, box{90, 236, 628, 54}, !v.TalkToday || !v.Met, protocol.CommandResidentGreet, protocol.ResidentGreetPayload{ResidentID: id}))
		var items []r.FarmItem
		for i := r.FarmItem(0); i < r.FarmItemCount; i++ {
			if s.BagQty(i) > 0 && r.AffinityGiftValue(id, i) > 0 {
				items = append(items, i)
			}
		}
		page := min(max(j.page, 0), max(0, (len(items)-1)/6))
		for i, item := range items[min(page*6, len(items)):min((page+1)*6, len(items))] {
			gain := min(100-v.Score, r.AffinityGiftValue(id, item))
			row := j.action(c, fmt.Sprintf("gift:%s:%d", id, item), fmt.Sprintf("Tặng 1 %s · +%d", item.Name(), gain), box{90 + (i%2)*315, 306 + (i/2)*66, 303, 58}, v.Met && !v.GiftToday && v.Score < 100, protocol.CommandResidentGift, protocol.ResidentGiftPayload{ResidentID: id, ItemID: int(item)})
			row.detail = fmt.Sprintf("Trong túi %d · thiện cảm %d → %d", s.BagQty(item), v.Score, v.Score+gain)
			icon := item
			row.socialIcon = &icon
			rows = append(rows, row)
		}
		rows = append(rows, journalRow("prev", "< Trước", box{90, 520, 140, 40}, page > 0, false), journalRow("next", "Tiếp >", box{578, 520, 140, 40}, (page+1)*6 < len(items), false))
	} else if social == "garden" && garden.NearBoard {
		selected := j.gardenMaterial
		if selected == "" {
			selected = r.GardenWood
		}
		var line r.GardenLine
		for i, l := range garden.Lines {
			if l.Kind == selected {
				line = l
			}
			rows = append(rows, journalRow("material:"+string(l.Kind), fmt.Sprintf("%s · %d/%d · Có %d", journalGardenName(l.Kind), l.Donated, l.Required, l.Owned), box{90, 236 + i*62, 628, 54}, true, selected == l.Kind))
		}
		n := min(max(1, j.gardenQuantity), line.Max)
		if line.Max == 0 {
			n = 0
		}
		for i, z := range []struct{ id, label string }{{"qty:down", "-1"}, {"qty:up", "+1"}, {"qty:ten", "+10"}, {"qty:max", "Tối đa"}} {
			rows = append(rows, journalRow(z.id, z.label, box{90 + i*160, 490, 148, 42}, line.Max > 0, false))
		}
		rows = append(rows, j.action(c, "donate:"+string(selected), fmt.Sprintf("Góp %d %s", n, journalGardenName(selected)), box{90, 550, 300, 54}, line.Disabled == r.GardenOK && n > 0, protocol.CommandGardenDonate, protocol.GardenDonatePayload{Material: string(selected), Quantity: n}))
		rows = append(rows, j.action(c, "garden:claim", "Nhận hạt giống", box{410, 550, 308, 54}, garden.ClaimDisabled == r.GardenOK, protocol.CommandGardenClaim, protocol.GardenClaimPayload{}))
		rows = append(rows, j.action(c, "garden:ceremony", "Dự lễ khánh thành", box{780, 550, 390, 54}, garden.InaugurationPending && s.AtGardenCeremony(), protocol.CommandGardenInauguration, protocol.GardenInaugurationPayload{}))
	}
	return rows
}
func (j *mmoJournalUI) nearbySelect(id string, c mmoJournalContext) bool {
	switch id {
	case "nearby:resident":
		j.nearbyMode = "resident"
		j.page = 0
		return true
	case "nearby:garden":
		j.nearbyMode = "garden"
		j.page = 0
		return true
	case "qty:down", "qty:up", "qty:ten", "qty:max":
		_, _, _, garden, ok := journalSocialProjection(c)
		if !ok {
			return true
		}
		k := j.gardenMaterial
		if k == "" {
			k = r.GardenWood
		}
		for _, line := range garden.Lines {
			if line.Kind == k {
				n := max(1, j.gardenQuantity)
				switch id {
				case "qty:down":
					n--
				case "qty:up":
					n++
				case "qty:ten":
					n += 10
				case "qty:max":
					n = line.Max
				}
				j.gardenQuantity = max(1, min(n, line.Max))
				break
			}
		}
		return true
	}
	for _, k := range []r.GardenMaterial{r.GardenWood, r.GardenStone, r.GardenWheat, r.GardenCoins} {
		if id == "material:"+string(k) {
			j.gardenMaterial = k
			j.gardenQuantity = 1
			return true
		}
	}
	return false
}
func (j *mmoJournalUI) drawNearby(dst *e.Image, p *riverGame, c mmoJournalContext) {
	u := p.ui
	s, clock, id, garden, ok := journalSocialProjection(c)
	if !ok {
		u.fitLabel(dst, 790, 240, 380, "Chỉ tương tác khi ở phố và đã dừng.", 20, bark)
		return
	}
	social := j.nearbyMode
	if social == "" {
		if id != "" {
			social = "resident"
		} else {
			social = "garden"
		}
	}
	if social == "resident" && id != "" {
		v := s.ResidentAffinityAt(id, clock)
		p.residentIdleSprite(dst, id, 790, 235, 80, false)
		u.fitLabel(dst, 890, 245, 280, v.Name, 26, bark)
		u.fitLabel(dst, 890, 280, 280, fmt.Sprintf("Thiện cảm %d/100", v.Score), 21, farmGreen)
		if !v.Met {
			u.fitLabel(dst, 790, 340, 380, "Chào hỏi trước để làm quen.", 20, bark)
		} else if v.GiftToday {
			u.fitLabel(dst, 790, 340, 380, "Đã tặng hôm nay.", 20, bark)
		} else {
			u.fitLabel(dst, 790, 340, 380, "Mỗi ngày tặng tối đa 1 món.", 20, bark)
		}
		for _, row := range j.nearbyRows(c) {
			if row.control.id == j.focus && row.detail != "" {
				u.fitLabel(dst, 790, 390, 380, row.detail, 19, bark)
			}
		}
	} else if social == "garden" && garden.NearBoard {
		status := map[r.GardenPhase]string{r.GardenFunding: "Đang góp vật liệu", r.GardenConstruction: "Đang xây dựng", r.GardenCompleted: "Đã hoàn thành"}[garden.Phase]
		u.fitLabel(dst, 790, 242, 380, status, 26, bark)
		if garden.Phase == r.GardenConstruction {
			u.fitLabel(dst, 790, 290, 380, "Mở cửa vào bình minh kế tiếp.", 20, bark)
		}
		if garden.Phase == r.GardenCompleted {
			u.fitLabel(dst, 790, 290, 380, fmt.Sprintf("Quà: %d %s", garden.SeedReward.Quantity, garden.SeedReward.Item.Name()), 20, bark)
			if !garden.CanCarry {
				u.fitLabel(dst, 790, 320, 380, "Túi đầy. Giải phóng chỗ trước.", 19, bark)
			} else if !garden.ClaimReady {
				u.fitLabel(dst, 790, 320, 380, "Chưa đến lượt nhận quà.", 19, bark)
			}
		}
	} else {
		u.fitLabel(dst, 790, 240, 380, "Đến gần cư dân hoặc bảng vườn.", 20, bark)
	}
}
