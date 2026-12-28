//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"cozyfarm.local/golang/internal/collection"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/hajimehoshi/ebiten/v2"
)

// Context is a read-only, identity-checked owned GET + current mode witness.
// ReadSerial increases only when a validated owned GET has been installed.
// Fresh and Idle are supplied by shell admission; neither grants server rights.
type mmoJournalContext struct {
	State                                            *r.State
	Account, Farm                                    string
	Epoch, ReadSerial                                uint64
	Revision                                         int64
	Mode                                             string // "farm" or "town"; other modes cannot write.
	NatureReady, LocalNatureReady, Fresh, Idle, Busy bool
	TownFrame                                        client.TownFrame
	FarmPose                                         client.FarmPose
	Lease                                            client.FishingLease
	Now                                              time.Time
}
type mmoJournalIntent struct {
	Type     protocol.CommandType
	Payload  json.RawMessage
	Revision int64
	Lease    client.FishingLease
}
type mmoJournalInput struct {
	Focused, Neutral, Cancel, Activate, Down, Up bool
	X, Y, DX, DY                                 int
}
type mmoJournalKey struct {
	account, farm, mode string
	epoch, readSerial   uint64
	state               *r.State
	revision            int64
	minute              int
	nature              bool
	lease               client.FishingLease
	x, y                float64
	facing              protocol.Direction
}

func (c mmoJournalContext) key() mmoJournalKey {
	k := mmoJournalKey{account: c.Account, farm: c.Farm, mode: c.Mode, epoch: c.Epoch, readSerial: c.ReadSerial, state: c.State, revision: c.Revision, nature: c.NatureReady && c.LocalNatureReady, lease: c.Lease}
	if c.State != nil {
		k.minute = c.State.Minutes
	}
	if c.Mode == "town" {
		k.x, k.y, k.facing = c.TownFrame.Self.X, c.TownFrame.Self.Y, c.TownFrame.Self.Facing
	} else if c.Mode == "farm" {
		k.x, k.y, k.facing = c.FarmPose.X, c.FarmPose.Y, c.FarmPose.Facing
	}
	return k
}
func (c mmoJournalContext) validMode() bool {
	return c.State != nil && !c.State.InTown() && !c.State.InInterior() && c.Account != "" && c.Farm != "" && c.Revision >= 0 && (c.Mode == "farm" || c.Mode == "town")
}
func (c mmoJournalContext) writeReady() bool {
	if !c.validMode() || !c.Fresh || !c.Idle || c.Busy {
		return false
	}
	if c.Mode == "town" {
		return freshTownFrame(c.Now, c.TownFrame) && c.TownFrame.Self.PublicActorID != "" && c.TownFrame.Self.Motion == protocol.MotionIdle && c.Lease.TownGeneration != 0 && c.Lease.FarmGeneration == 0
	}
	return true
}

type mmoJournalUI struct {
	open                                                  bool
	account, farm, mode                                   string
	epoch, readFloor                                      uint64
	tab, group, selected, resident, offer, focus, pressed string
	page, filter                                          int
	nearbyMode                                            string
	gardenMaterial                                        r.GardenMaterial
	gardenQuantity                                        int
	confirm, confirmLabel, pressLabel                     string
	confirmIntent, pressIntent                            *mmoJournalIntent
	confirmKey, pressKey                                  mmoJournalKey
	neutral                                               bool
}

func (j *mmoJournalUI) Open(c mmoJournalContext) bool {
	if !c.validMode() {
		return false
	}
	*j = mmoJournalUI{open: true, account: c.Account, farm: c.Farm, mode: c.Mode, epoch: c.Epoch, readFloor: c.ReadSerial, tab: "collection", group: "crops", focus: "tab:collection"}
	return true
}
func (j *mmoJournalUI) Close() { *j = mmoJournalUI{} }
func (j *mmoJournalUI) Interrupt() {
	j.confirm, j.confirmLabel, j.pressLabel = "", "", ""
	j.confirmIntent, j.pressIntent = nil, nil
	j.confirmKey, j.pressKey = mmoJournalKey{}, mmoJournalKey{}
	j.pressed = ""
	j.neutral = false
	j.focus = "tab:" + j.tab
}
func (j *mmoJournalUI) same(c mmoJournalContext) bool {
	return c.validMode() && c.Account == j.account && c.Farm == j.farm && c.Mode == j.mode && c.Epoch == j.epoch
}
func (j *mmoJournalUI) ready(c mmoJournalContext) bool {
	return c.ReadSerial > j.readFloor && c.writeReady()
}

type mmoJournalRow struct {
	control    riverCollectionControl
	intent     *mmoJournalIntent
	detail     string
	entry      *r.CollectionEntryView
	socialIcon *r.FarmItem
}

func journalRow(id, label string, b box, enabled, selected bool) mmoJournalRow {
	return mmoJournalRow{control: riverCollectionControl{id: id, label: label, b: b, enabled: enabled, selected: selected}}
}
func (j *mmoJournalUI) action(c mmoJournalContext, id, label string, b box, valid bool, kind protocol.CommandType, payload any) mmoJournalRow {
	row := journalRow(id, label, b, valid && j.ready(c), false)
	if row.control.enabled {
		raw, err := json.Marshal(payload)
		if err == nil {
			row.intent = &mmoJournalIntent{Type: kind, Payload: raw, Revision: c.Revision}
			if journalTownAction(kind) {
				row.intent.Lease = c.Lease
			}
		}
	}
	return row
}
func journalNatureClaim(s *r.State, g r.CollectionGroupView, m r.CollectionMilestoneView) bool {
	if s.Collection == nil || s.Collection.Schema != collection.UnitSchemaVersion || !s.UnitEconomyActive() || g.Total != 4 {
		return false
	}
	n, ok := s.Collection.Milestones[m.ID]
	want := map[int]int{25: 300, 50: 500, 100: 1000}[m.Percent]
	return ok && !n.Claimed && want > 0 && n.Reward == (collection.Reward{Coins: want}) && n.TotalAtEarn == 4 && n.EarnedCount >= m.Required && n.EarnedCount <= 4 && g.Discovered >= m.Required && m.Coins == want
}
func (j *mmoJournalUI) rows(c mmoJournalContext) []mmoJournalRow {
	if !j.same(c) {
		return nil
	}
	out := []mmoJournalRow{journalRow("close", "Đóng", box{1050, 65, 140, 40}, true, false)}
	for i, t := range []string{"collection", "residents", "orders", "nearby"} {
		out = append(out, journalRow("tab:"+t, []string{"Bộ sưu tập", "Dân làng", "Đơn hàng", "Gần đây"}[i], box{90 + i*230, 122, 216, 42}, true, j.tab == t))
	}
	s := c.State
	switch j.tab {
	case "nearby":
		out = append(out, j.nearbyRows(c)...)
	case "collection":
		groups := s.CollectionGroups(c.NatureReady && c.LocalNatureReady)
		if len(groups) == 0 {
			return out
		}
		group := groups[0]
		for i, g := range groups {
			if g.ID == j.group {
				group = g
			}
			out = append(out, journalRow("group:"+g.ID, fmt.Sprintf("%s %d/%d", g.Name, g.Discovered, g.Total), box{90 + i*220, 176, 208, 42}, true, j.group == g.ID))
		}
		for i, n := range []string{"Tất cả", "Đã khám phá", "Chưa khám phá"} {
			out = append(out, journalRow(fmt.Sprintf("filter:%d", i), n, box{90 + i*220, 227, 208, 40}, true, j.filter == i))
		}
		var entries []r.CollectionEntryView
		for _, v := range group.Entries {
			if j.filter == 1 && !v.Discovered || j.filter == 2 && v.Discovered {
				continue
			}
			entries = append(entries, v)
		}
		page := min(max(j.page, 0), max(0, (len(entries)-1)/6))
		for i, v := range entries[min(page*6, len(entries)):min((page+1)*6, len(entries))] {
			label := "Chưa khám phá"
			if v.Discovered {
				label = fmt.Sprintf("%s ×%d", v.Name, v.Quantity)
			}
			row := journalRow("entry:"+v.ID, label, box{90 + (i%2)*335, 280 + (i/2)*65, 320, 58}, true, j.selected == v.ID)
			row.entry = &v
			row.detail = v.Hint
			out = append(out, row)
		}
		out = append(out, journalRow("prev", "< Trước", box{90, 480, 140, 40}, page > 0, false), journalRow("next", "Tiếp >", box{600, 480, 140, 40}, (page+1)*6 < len(entries), false))
		for i, m := range group.Milestones {
			valid := m.Earned && !m.Claimed
			if group.ID == "nature" {
				valid = valid && journalNatureClaim(s, group, m)
			}
			label := fmt.Sprintf("%d%% · %d xu", m.Percent, m.Coins)
			if m.Claimed {
				label = "Đã nhận · " + label
			}
			out = append(out, j.action(c, "claim:"+m.ID, label, box{90 + i*220, 550, 208, 55}, valid, protocol.CommandCollectionClaim, protocol.CollectionClaimPayload{MilestoneID: m.ID}))
		}
		if group.ID == "nature" && c.Mode == "town" && c.writeReady() {
			if cp, ok := mmoTownProjection(s, c.TownFrame); ok {
				for i, v := range cp.CollectionObservations(true) {
					label := "Quan sát · " + v.Name
					if v.AlreadyObserved {
						label = "Đã xem hôm nay · " + v.Name
					}
					out = append(out, j.action(c, "observe:"+v.ID, label, box{780, 350 + i*53, 395, 46}, !v.AlreadyObserved, protocol.CommandCollectionObserve, protocol.CollectionObservePayload{FixtureID: v.ID}))
				}
			}
		}
	case "residents":
		profiles := r.AffinityProfiles()
		selected := j.resident
		if selected == "" {
			selected = profiles[0].ID
		}
		for i, p := range profiles {
			out = append(out, journalRow("resident:"+p.ID, r.ResidentOrderName(p.ID), box{90, 184 + i*52, 270, 44}, true, selected == p.ID))
		}
		v := s.ResidentAffinityAt(selected, r.RealtimeTownPoseTime(0))
		for i, st := range v.Stories {
			label := fmt.Sprintf("Mẩu chuyện · mốc %d", st.Threshold)
			if st.Seen {
				label += " · Đã đọc"
			} else if !st.Unlocked {
				label += " · Chưa mở"
			}
			b := box{395, 310 + i*60, 780, 50}
			row := j.action(c, fmt.Sprintf("story:%d", i), label, b, v.Met && st.Unlocked && !st.Seen, protocol.CommandResidentStory, protocol.ResidentStoryPayload{ResidentID: selected, Milestone: i})
			if st.Seen {
				row.control.enabled = true
				row.control.selected = j.selected == row.control.id
			}
			row.detail = st.Text
			out = append(out, row)
		}
	case "orders":
		offers := s.ResidentOffers()
		page := min(max(j.page, 0), max(0, (len(offers)-1)/6))
		for i, v := range offers[min(page*6, len(offers)):min((page+1)*6, len(offers))] {
			y := 182 + i*65
			label := fmt.Sprintf("%s · %d xu", r.ResidentOrderName(v.ResidentID), v.RewardCoins)
			if v.Fulfilled {
				label += " · Đã hoàn thành"
			}
			out = append(out, journalRow("offer:"+v.ID, label, box{90, y, 585, 56}, true, j.offer == v.ID))
			pin := "Ghim"
			if v.Pinned {
				pin = "Bỏ ghim"
			}
			out = append(out, j.action(c, "pin:"+v.ID, pin, box{690, y, 150, 56}, !v.Fulfilled, protocol.CommandResidentPin, protocol.ResidentPinPayload{OfferID: v.ID, Pinned: !v.Pinned}))
		}
		out = append(out, journalRow("prev", "< Trước", box{90, 580, 140, 40}, page > 0, false), journalRow("next", "Tiếp >", box{690, 580, 150, 40}, (page+1)*6 < len(offers), false))
	}
	return out
}
func journalFind(rows []mmoJournalRow, id string) (mmoJournalRow, bool) {
	for _, v := range rows {
		if v.control.id == id && v.control.enabled {
			return v, true
		}
	}
	return mmoJournalRow{}, false
}
func cloneJournalIntent(v *mmoJournalIntent) *mmoJournalIntent {
	if v == nil {
		return nil
	}
	out := *v
	out.Payload = bytes.Clone(v.Payload)
	return &out
}
func sameJournalIntent(a, b *mmoJournalIntent) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Type == b.Type && a.Revision == b.Revision && a.Lease == b.Lease && bytes.Equal(a.Payload, b.Payload)
}
func (j *mmoJournalUI) controls(rows []mmoJournalRow) []riverCollectionControl {
	if j.confirm != "" {
		return []riverCollectionControl{{id: "back", label: "Hủy", b: box{360, 420, 260, 56}, enabled: true}, {id: "accept", label: "Xác nhận", b: box{660, 420, 260, 56}, enabled: true}}
	}
	out := make([]riverCollectionControl, 0, len(rows))
	for _, v := range rows {
		out = append(out, v.control)
	}
	return out
}

// Update consumes modal input; needRead stays true until caller installs a
// fresh validated read beyond Open's or last emission's floor. Caller must coalesce pending GET.
func (j *mmoJournalUI) Update(in mmoJournalInput, c mmoJournalContext) (*mmoJournalIntent, bool) {
	if !j.open {
		return nil, false
	}
	if !j.same(c) {
		j.Close()
		return nil, false
	}
	needRead := c.ReadSerial <= j.readFloor || !c.Fresh
	if !in.Focused || c.Busy {
		j.Interrupt()
		return nil, needRead && !c.Busy
	}
	if j.confirm != "" && (j.confirmKey != c.key() || !j.ready(c)) {
		j.Interrupt()
		return nil, needRead
	}
	if j.pressed != "" && j.pressKey != c.key() {
		j.Interrupt()
		return nil, needRead
	}
	if in.Cancel {
		if j.confirm != "" {
			j.Interrupt()
		} else {
			j.Close()
		}
		return nil, false
	}
	if !j.neutral {
		if in.Neutral {
			j.neutral = true
		}
		return nil, needRead
	}
	rows := j.rows(c)
	controls := j.controls(rows)
	if in.DX != 0 || in.DY != 0 {
		j.focus = collectionNeighbour(controls, j.focus, in.DX, in.DY)
	}
	hit := collectionHit(controls, in.X, in.Y)
	if in.Down {
		j.pressed = hit
		j.pressKey = c.key()
		j.focus = hit
		j.pressIntent = nil
		j.pressLabel = ""
		if row, ok := journalFind(rows, hit); ok && j.confirm == "" {
			j.pressIntent = cloneJournalIntent(row.intent)
			j.pressLabel = row.control.label
		}
	}
	id := ""
	if in.Up {
		if hit == j.pressed && j.pressKey == c.key() {
			if j.confirm != "" {
				id = hit
			} else if row, ok := journalFind(rows, hit); ok && row.control.label == j.pressLabel && sameJournalIntent(row.intent, j.pressIntent) {
				id = hit
			}
		}
		j.pressed, j.pressLabel = "", ""
		j.pressIntent = nil
		j.pressKey = mmoJournalKey{}
	}
	if in.Activate {
		id = j.focus
	}
	if id == "" {
		return nil, needRead
	}
	if j.confirm != "" {
		if id == "back" {
			j.Interrupt()
			return nil, needRead
		}
		if id == "accept" && j.confirmKey == c.key() && j.ready(c) {
			if row, ok := journalFind(rows, j.confirm); ok && row.intent != nil && row.control.label == j.confirmLabel && sameJournalIntent(row.intent, j.confirmIntent) {
				intent := cloneJournalIntent(j.confirmIntent)
				if strings.HasPrefix(j.confirm, "story:") {
					j.selected = j.confirm
				}
				j.readFloor = c.ReadSerial
				j.Interrupt()
				return intent, false
			}
			j.Interrupt()
		}
		return nil, needRead
	}
	row, ok := journalFind(rows, id)
	if !ok {
		return nil, needRead
	}
	if row.intent != nil {
		j.confirm = id
		j.confirmLabel = row.control.label
		j.confirmIntent = cloneJournalIntent(row.intent)
		j.confirmKey = c.key()
		j.focus = "back"
		j.pressed = ""
		j.neutral = false
		return nil, needRead
	}
	if j.tab == "nearby" && j.nearbySelect(id, c) {
		return nil, needRead
	}
	switch {
	case id == "close":
		j.Close()
		return nil, false
	case strings.HasPrefix(id, "tab:"):
		j.tab = strings.TrimPrefix(id, "tab:")
		j.page = 0
		j.selected = ""
	case strings.HasPrefix(id, "group:"):
		j.group = strings.TrimPrefix(id, "group:")
		j.page = 0
		j.selected = ""
		j.filter = 0
	case strings.HasPrefix(id, "filter:"):
		fmt.Sscanf(id, "filter:%d", &j.filter)
		j.page = 0
	case strings.HasPrefix(id, "entry:"):
		j.selected = strings.TrimPrefix(id, "entry:")
	case strings.HasPrefix(id, "resident:"):
		j.resident = strings.TrimPrefix(id, "resident:")
		j.selected = ""
	case strings.HasPrefix(id, "offer:"):
		j.offer = strings.TrimPrefix(id, "offer:")
	case strings.HasPrefix(id, "story:"):
		j.selected = id
	case id == "prev":
		j.page = max(0, j.page-1)
	case id == "next":
		j.page++
	}
	return nil, needRead
}
func (j *mmoJournalUI) Draw(dst *ebiten.Image, p *riverGame, c mmoJournalContext) {
	if !j.open || p == nil || !j.same(c) {
		return
	}
	u := p.ui
	rows := j.rows(c)
	fill(dst, 0, 0, 1280, 720, rgb{14, 31, 24, 181})
	bevel(dst, 65, 44, 1150, 632, farmCream)
	fill(dst, 79, 56, 1122, 58, farmGreen)
	p.drawOriginalUIIcon(dst, "collection_journal", 92, 68, 2)
	u.label(dst, 140, 69, "SỔ NHẬT KÝ ONLINE", 29, farmCream)
	u.fitLabel(dst, 680, 78, 345, fmt.Sprintf("%d xu · revision %d", c.State.Coins, c.Revision), 19, white)
	for _, row := range rows {
		a := row.control
		b := a.b
		bg, fg := invLight, bark
		if a.selected {
			bg, fg = farmGreen, white
		}
		if !a.enabled {
			bg, fg = invField, farmMuted
		}
		fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), bg)
		outline := invLine
		if j.focus == a.id {
			outline = gold
		}
		border(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), 2, outline)
		off := 10.
		if row.socialIcon != nil {
			p.farmIcon(dst, *row.socialIcon, float64(b.x+25), float64(b.y+b.h/2))
			off = 53
		}
		if row.entry != nil {
			p.drawCollectionIcon(dst, *row.entry, float64(b.x+25), float64(b.y+b.h/2))
			off = 53
		}
		u.fitLabel(dst, float64(b.x)+off, float64(b.y+12), float64(b.w)-off-7, a.label, 20, fg)
		if row.entry != nil && j.selected == row.entry.ID {
			u.fitLabel(dst, 780, 286, 395, row.detail, 18, bark)
		}
	}
	if j.tab == "nearby" {
		j.drawNearby(dst, p, c)
	} else if j.tab == "collection" {
		if !c.NatureReady || !c.LocalNatureReady {
			u.fitLabel(dst, 780, 320, 395, "Thiên nhiên chưa khả dụng: cần art và server.", 19, farmMuted)
		} else if j.group == "nature" {
			u.fitLabel(dst, 780, 290, 395, "Đến gần hoa/bướm để quan sát.", 19, bark)
			u.fitLabel(dst, 780, 317, 395, "Bướm: 07:00 đến trước 18:00.", 18, farmMuted)
		}
	} else if j.tab == "residents" {
		id := j.resident
		if id == "" {
			id = r.AffinityProfiles()[0].ID
		}
		v := c.State.ResidentAffinityAt(id, r.RealtimeTownPoseTime(0))
		p.residentIdleSprite(dst, id, 405, 182, 80, false)
		u.label(dst, 505, 188, v.Name, 26, bark)
		u.fitLabel(dst, 505, 220, 650, v.Role, 21, bark)
		u.label(dst, 505, 253, fmt.Sprintf("Thiện cảm %d/100", v.Score), 20, farmGreen)
		if j.selected != "" {
			for _, row := range rows {
				if row.control.id == j.selected && row.detail != "" {
					p.affinityText(dst, 400, 550, 770, 19, row.detail, bark, 3)
				}
			}
		}
	} else if j.tab == "orders" {
		for _, o := range c.State.ResidentOffers() {
			if o.ID == j.offer {
				u.fitLabel(dst, 875, 205, 290, r.ResidentOrderName(o.ResidentID), 22, bark)
				for i, n := range o.Needs {
					if i >= 5 {
						break
					}
					u.fitLabel(dst, 875, float64(248+i*44), 290, fmt.Sprintf("%s ×%d", n.Item.Name(), n.Quantity), 19, bark)
				}
			}
		}
	}
	msg := "Mũi tên/D-pad · Enter/A chọn · Esc/B đóng"
	if !j.ready(c) {
		msg = "Chờ đồng bộ dữ liệu / vị trí server. Chỉ xem, chưa thể gửi lệnh."
	}
	u.fitLabel(dst, 91, 638, 1090, msg, 20, bark)
	if j.confirm != "" {
		fill(dst, 0, 0, 1280, 720, rgb{16, 31, 25, 171})
		bevel(dst, 340, 223, 600, 286, farmCream)
		u.center(dst, 640, 245, "XÁC NHẬN ONLINE", 29, bark)
		u.fitLabel(dst, 373, 303, 534, j.confirmLabel, 23, bark)
		u.fitLabel(dst, 373, 350, 534, "Chỉ server mới ghi tiến trình sau xác nhận.", 20, bark)
		for _, a := range j.controls(rows) {
			b := a.b
			fill(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), invLight)
			col := invLine
			if j.focus == a.id {
				col = gold
			}
			border(dst, float64(b.x), float64(b.y), float64(b.w), float64(b.h), 2, col)
			u.center(dst, float64(b.x+b.w/2), float64(b.y+12), a.label, 22, bark)
		}
	}
}
