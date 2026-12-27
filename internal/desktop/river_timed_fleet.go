package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	fTimedFleet        = 98
	fTimedFleetPrev    = 99
	fTimedFleetNext    = 100
	timedFleetPageSize = 4
)

func timedFleetPageCount(n int) int { return max(1, (n+timedFleetPageSize-1)/timedFleetPageSize) }

func (g *riverGame) timedFleetButtons() []farmButton {
	n := len(g.s.ProcessingFleet().Stations)
	pageCount := timedFleetPageCount(n)
	page := max(0, min(g.farmPanel.timedFleetPage, pageCount-1))
	return []farmButton{
		{fTimedFleet, box{505, 244, 199, 35}, "Quay lại", true},
		{fTimedFleetPrev, box{166, 481, 135, 37}, "Trang trước", page > 0},
		{fTimedFleetNext, box{570, 481, 135, 37}, "Trang sau", page+1 < pageCount},
	}
}

func (g *riverGame) timedFleetChangePage(delta int) {
	p := &g.farmPanel
	if !p.timedFleetOpen {
		return
	}
	count := timedFleetPageCount(len(g.s.ProcessingFleet().Stations))
	p.disarmPointer()
	p.timedFleetPage = max(0, min(p.timedFleetPage+delta, count-1))
	p.focus = fTimedFleet
	if delta < 0 && p.timedFleetPage > 0 {
		p.focus = fTimedFleetPrev
	}
	if delta > 0 && p.timedFleetPage+1 < count {
		p.focus = fTimedFleetNext
	}
}

func (g *riverGame) timedFleetActivate(id int) {
	p := &g.farmPanel
	if id == fTimedFleet {
		p.cancelTimedPreview()
		p.legacyStartArmed = false
		p.disarmPointer()
		p.clearTimedEffects()
		p.timedFleetOpen = !p.timedFleetOpen
		p.timedFleetPage = 0
		p.focus = fTimedFleet
		p.message = ""
		return
	}
	if id == fTimedFleetPrev {
		g.timedFleetChangePage(-1)
	}
	if id == fTimedFleetNext {
		g.timedFleetChangePage(1)
	}
}

func fleetTotalsLine(v r.ProcessingFleetTotals) string {
	return fmt.Sprintf("%d máy · %d mẻ chạy / %d làn", v.Placed, v.Working, v.Placed)
}

func fleetStatusLine(working, waiting, ready, free int) string {
	return fmt.Sprintf("Chạy %d · Chờ %d · Xong %d · Trống %d", working, waiting, ready, free)
}

func (g *riverGame) drawTimedFleet(dst *e.Image) {
	p, s, u := &g.farmPanel, g.s, g.ui
	view := s.ProcessingFleet()
	pageCount := timedFleetPageCount(len(view.Stations))
	page := max(0, min(p.timedFleetPage, pageCount-1))
	u.fitLabel(dst, 166, 251, 330, "Công suất đã xây", 24, bark)
	start := page * timedFleetPageSize
	end := min(len(view.Stations), start+timedFleetPageSize)
	if start == end {
		u.fitLabel(dst, 166, 321, 535, "Chưa đặt xưởng hoặc cối xay.", 22, bark)
		u.fitLabel(dst, 166, 355, 535, "Công trình trong kho xây dựng chưa tính.", 18, farmMuted)
	}
	var current *r.Object
	if p.object >= 0 && p.object < len(s.Objects) {
		current = &s.Objects[p.object]
	}
	for i, station := range view.Stations[start:end] {
		y := 289. + float64(i*45)
		fill(dst, 166, y, 539, 41, farmCream)
		border(dst, 166, y, 539, 41, 1, farmLine)
		name := fmt.Sprintf("%s (%d,%d)", r.Catalog[station.Kind].Name, station.Foot.Row, station.Foot.Col)
		if current != nil && current.Kind == station.Kind && current.Foot == station.Foot {
			name += " · đây"
		}
		u.fitLabel(dst, 177, y+11, 199, name, 18, bark)
		u.fitLabel(dst, 382, y+11, 311, fleetStatusLine(station.Working, station.Waiting, station.Ready, station.Free), 17, farmGreen)
	}
	u.center(dst, 436, 488, fmt.Sprintf("Trang %d / %d", page+1, pageCount), 18, bark)
	u.label(dst, 763, 251, "Tổng theo loại", 23, bark)
	for i, item := range []struct {
		name   string
		totals r.ProcessingFleetTotals
	}{{"Xưởng", view.Mill}, {"Cối xay", view.Windmill}} {
		y := 291. + float64(i*81)
		fill(dst, 763, y, 351, 73, farmCream)
		border(dst, 763, y, 351, 73, 1, farmLine)
		u.label(dst, 775, y+5, item.name, 18, bark)
		u.fitLabel(dst, 775, y+25, 326, fleetTotalsLine(item.totals), 18, farmGreen)
		u.fitLabel(dst, 775, y+46, 326, fleetStatusLine(item.totals.Working, item.totals.Waiting, item.totals.Ready, item.totals.Free), 16, farmMuted)
	}
	u.fitLabel(dst, 763, 458, 351, "Mỗi máy: 1 mẻ chạy, 2 chỗ giữ mẻ.", 17, bark)
	u.fitLabel(dst, 763, 481, 351, "Đến cửa máy để nạp hoặc nhận mẻ.", 17, farmMuted)
	u.fitLabel(dst, 763, 505, 351, "Chỉ xem; không tự nạp hoặc chuyển hàng.", 16, farmMuted)
}
