//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"fmt"
	"reflect"
	"time"
)

func isMMOMarketCommand(k protocol.CommandType) bool {
	switch k {
	case protocol.CommandMarketDeposit, protocol.CommandMarketWithdraw, protocol.CommandMarketReprice, protocol.CommandMarketOpen, protocol.CommandMarketClose, protocol.CommandMarketCollect, protocol.CommandFairEntry, protocol.CommandFairReturn, protocol.CommandFairOrder, protocol.CommandFairClaim:
		return true
	}
	return false
}
func (g *mmoShell) marketAfterFailure(message string, retry bool) {
	p := &g.townMarket
	if !p.open {
		return
	}
	p.interrupt()
	p.readAt = time.Time{}
	p.message = message
	if retry {
		p.message = "Chưa xác nhận · Đang tự xác minh lệnh cũ / Esc: menu."
	}
}
func mmoMarketReceiptMessage(k protocol.CommandType, raw json.RawMessage) string {
	var v struct {
		Quantity int `json:"quantity"`
		Commerce struct {
			CoinDelta  int                        `json:"coin_delta"`
			UnitPrice  int                        `json:"unit_price"`
			Unclaimed  *int                       `json:"unclaimed_coins"`
			BuildStock *struct{ Kind, Delta int } `json:"build_stock"`
			Score      *int                       `json:"fair_score"`
		} `json:"commerce"`
	}
	if json.Unmarshal(raw, &v) != nil {
		return "Server đã xác nhận."
	}
	c := v.Commerce
	switch k {
	case protocol.CommandMarketDeposit:
		return fmt.Sprintf("Đã trưng bày %d đơn vị · %d xu/đv.", v.Quantity, c.UnitPrice)
	case protocol.CommandMarketWithdraw:
		return fmt.Sprintf("Đã rút %d đơn vị vào túi.", v.Quantity)
	case protocol.CommandMarketReprice:
		return fmt.Sprintf("Đã đổi giá %d xu/đv · biên nhận cũ giữ nguyên.", c.UnitPrice)
	case protocol.CommandMarketCollect:
		if c.Unclaimed != nil {
			return fmt.Sprintf("Đã nhận %d xu · còn giữ %d xu.", c.CoinDelta, *c.Unclaimed)
		}
	case protocol.CommandMarketOpen:
		return "Quầy đã mở · khách mua theo giờ thực."
	case protocol.CommandMarketClose:
		return "Quầy đã đóng · hàng và xu vẫn giữ."
	case protocol.CommandFairEntry:
		return fmt.Sprintf("Đã dành %d đơn vị trưng bày · +1 điểm.", v.Quantity)
	case protocol.CommandFairReturn:
		return fmt.Sprintf("Đã nhận lại %d đơn vị vào túi.", v.Quantity)
	case protocol.CommandFairOrder:
		return fmt.Sprintf("Đã giao đơn · +%d xu, +2 điểm.", c.CoinDelta)
	case protocol.CommandFairClaim:
		if c.BuildStock != nil {
			return "Đã nhận Ghế ×1 vào kho xây dựng."
		}
		return fmt.Sprintf("Đã nhận %d xu.", c.CoinDelta)
	}
	return "Server đã xác nhận."
}
func (g *mmoShell) marketAfterCommit(message string) {
	p := &g.townMarket
	if !p.open {
		return
	}
	p.interrupt()
	p.qty = 1
	p.readAt = time.Now()
	p.afterStopSeq = g.town.frame.Snapshot.Sequence
	p.message = message
}
func (g *mmoShell) marketReview(req r.MarketRequest) {
	p := &g.townMarket
	if g.marketLocked() || !g.marketFresh(time.Now()) || g.town.frame.Snapshot.Sequence <= p.afterStopSeq {
		p.message = "Cần đồng bộ và chờ server xác nhận đứng yên."
		return
	}
	scope, s, ok := g.marketProjection()
	if !ok {
		p.message = "Quầy hoặc phiên đã đổi."
		return
	}
	q, err := marketQuoteNative(s, req)
	if err != nil {
		p.message = marketError(err)
		return
	}
	p.review = &mmoMarketReview{q, scope, g.preview.s, g.loaded.Farm.Revision, p.readAt}
	p.focus = tmCancel
	p.pressed = 0
	p.message = ""
}
func (g *mmoShell) confirmMMOMarket() {
	p := &g.townMarket
	old := p.review
	if old == nil || g.marketLocked() || g.townDirection() != protocol.DirectionStop {
		return
	}
	scope, s, ok := g.marketProjection()
	if !ok || scope != old.scope || g.preview.s != old.state || g.loaded.Farm.Revision != old.revision || !p.readAt.Equal(old.readAt) || !g.marketFresh(time.Now()) || g.town.frame.Snapshot.Sequence <= p.afterStopSeq {
		p.interrupt()
		p.message = "Phiếu đã đổi. Xem lại."
		return
	}
	q, err := marketQuoteNative(s, old.quote.request)
	if err != nil || !reflect.DeepEqual(q, old.quote) {
		p.interrupt()
		p.message = "Phiếu đã đổi. Xem lại."
		return
	}
	cmd, err := client.NewNonToolCommand(old.revision, q.command, q.payload)
	if err != nil {
		p.interrupt()
		p.message = "Không tạo được lệnh."
		return
	}
	p.interrupt()
	g.sendTownCommand(cmd)
	if g.pending != nil {
		p.message = "Chờ server xác nhận…"
	} else {
		p.message = g.notice
	}
}
