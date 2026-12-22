package desktop

import r "cozyfarm.local/golang/internal/world/river"

// A removed legacy Path has no replacement, unlike a normal returned item.
type riverPathReclaim struct {
	aim   r.Cell
	until int
}

func (g *riverGame) reclaimRiverBuild() {
	armed := g.pathReclaim.aim == g.aim && g.pathReclaim.until > g.frame
	g.pathReclaim = riverPathReclaim{}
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
		g.say(g.riverHint("Không thu hồi công trình • Dùng M để di dời", "Không thu hồi công trình • D-pad ↑ để di dời"))
	case r.ReclaimStockFull:
		g.say("Kho đầy • Vật thể vẫn ở trên bản đồ")
	default:
		g.say("Nhắm vào vật đã đặt để thu hồi")
	}
}
