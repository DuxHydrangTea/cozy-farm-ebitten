package desktop

import (
	"fmt"

	r "cozyfarm.local/golang/internal/world/river"
)

// A removed legacy Path has no replacement, unlike a normal returned item.
type riverPathReclaim struct {
	aim   r.Cell
	until int
}

func (g *riverGame) reclaimRiverBuild() {
	armed := g.pathReclaim.aim == g.aim && g.pathReclaim.until > g.frame
	g.pathReclaim = riverPathReclaim{}
	previous := g.buildingReturn
	g.buildingReturn = riverBuildingReturn{}
	switch g.s.ReclaimBuilt(g.aim, armed) {
	case r.ReclaimReturned:
		g.route = g.s.VisitorRoute()
		g.say("Đã thu hồi về kho xây dựng")
	case r.ReclaimConfirmPath:
		g.say(g.riverHint("Không thể đặt lại lối đi cũ • Thu hồi (R) lần nữa trên đúng ô", "Không thể đặt lại lối đi cũ • D-pad ↓ lần nữa để dỡ"))
		g.pathReclaim = riverPathReclaim{aim: g.aim, until: g.frame + g.notice}
	case r.ReclaimRetiredPath:
		g.say("Đã dỡ lối đi cũ • Mẫu này không còn đặt lại được")
	case r.ReclaimNatural:
		g.say("Thoát chế độ xây và dùng Dọn để lấy tài nguyên")
	case r.ReclaimBuilding:
		g.confirmRiverBuildingReturn(previous)
	case r.ReclaimBlockedHinge:
		g.say("Không thể thu hồi: bản lề cổng sẽ chặn lối đi")
	case r.ReclaimStockFull:
		g.say("Kho đầy • Vật thể vẫn ở trên bản đồ")
	default:
		g.say("Nhắm vào vật đã đặt để thu hồi")
	}
}

const riverBuildingReturnFrames = 300

type riverBuildingReturn struct {
	quote        r.BuildingReturnQuote
	aim          r.Cell
	start, until int
}

func (g *riverGame) riverBuildingReturnInBuildMode() bool {
	return g.build && g.moving < 0 && !g.help && !g.saveExit.open && !g.mapOpen &&
		!g.inv.open && !g.cropPicker && !g.farmPanel.open && g.cropReview == nil
}

func (g *riverGame) riverBuildingReturnPending() bool {
	return g.buildingReturn.until > g.frame && g.riverBuildingReturnInBuildMode() &&
		g.s.BuildingReturnStillTarget(g.buildingReturn.quote)
}

func (g *riverGame) riverBuildingReturnPrompt() string {
	if !g.riverBuildingReturnPending() {
		return ""
	}
	name := r.Catalog[g.buildingReturn.quote.Kind()].Name
	return g.riverHint(
		name+" trống · +1 về kho · Bấm R hoặc Thu hồi lại đúng ô",
		name+" trống · +1 về kho · D-pad ↓ lần nữa đúng ô",
	)
}

func (g *riverGame) clearRiverBuildingReturnOutsideMode() {
	if g.buildingReturn.until != 0 &&
		(g.buildingReturn.until <= g.frame || !g.riverBuildingReturnInBuildMode()) {
		g.buildingReturn = riverBuildingReturn{}
	}
}

// The simulation can initialize payload independently of user input. Refresh
// a pending quote only after an actual simulation minute, never in Draw.
func (g *riverGame) revalidateRiverBuildingReturnAfterTime() {
	v := g.buildingReturn
	if v.until == 0 {
		return
	}
	q, status := g.s.PreviewBuildingReturn(v.aim)
	if status != r.BuildingReturnReady || q != v.quote {
		g.buildingReturn = riverBuildingReturn{}
	}
}

func (g *riverGame) confirmRiverBuildingReturn(previous riverBuildingReturn) {
	if !g.riverBuildingReturnInBuildMode() {
		return
	}
	if previous.aim == g.aim && previous.until > g.frame {
		if g.frame <= previous.start {
			// Two dispatches in the same frame are not two deliberate presses.
			g.buildingReturn = previous
			return
		}
		switch g.s.CommitBuildingReturn(previous.quote) {
		case r.BuildingReturnDone:
			g.route = g.s.VisitorRoute()
			g.say(fmt.Sprintf("Đã trả 1 %s về kho xây dựng · Không hoàn xu", r.Catalog[previous.quote.Kind()].Name))
		case r.BuildingReturnHasPayload:
			if reason := g.warehouseReturnReason(g.s.Index(g.aim)); reason != "" {
				g.say(reason)
			} else {
				g.say("Công trình không còn trống · Giữ nguyên")
			}
		case r.BuildingReturnStockFull:
			g.say("Kho xây dựng không nhận thêm · Giữ nguyên công trình")
		default:
			g.say("Công trình hoặc kho đã thay đổi · Thu hồi lại từ đầu")
		}
		return
	}
	quote, status := g.s.PreviewBuildingReturn(g.aim)
	switch status {
	case r.BuildingReturnReady:
		g.notice = 0
		g.buildingReturn = riverBuildingReturn{
			quote: quote, aim: g.aim, start: g.frame, until: g.frame + riverBuildingReturnFrames,
		}
	case r.BuildingReturnHasPayload:
		if reason := g.warehouseReturnReason(g.s.Index(g.aim)); reason != "" {
			g.say(reason)
		} else {
			g.say("Công trình còn đồ, vật nuôi, mẻ đang làm hoặc nâng cấp · Giữ nguyên")
		}
	case r.BuildingReturnStockFull:
		g.say("Kho xây dựng không nhận thêm · Giữ nguyên công trình")
	default:
		if reason := g.warehouseReturnReason(g.s.Index(g.aim)); reason != "" {
			g.say(reason)
			return
		}
		g.say(g.riverHint("Không thu hồi công trình này · Dùng M để di dời", "Không thu hồi công trình này · D-pad ↑ để di dời"))
	}
}
