//go:build !js

package desktop

import (
	"context"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

// No offline commit ticket is retained. Native preview creates a candidate
// against a detached presentation; only the typed request crosses the wire.
type mmoIndoorReview struct {
	base     *r.State
	owner    mmoCommandOwner
	lease    client.IndoorLease
	revision int64
	position world.Vec
	facing   protocol.Direction
	quote    r.InteriorQuote
	target   protocol.FurnitureRef
}
type mmoIndoorBuild struct {
	panel  riverInteriorPanel
	review *mmoIndoorReview
	accept bool
}

func (g *mmoShell) indoorUnresolved() (client.IndoorFurnitureIntent, bool) {
	v, ok := g.indoorIntents[g.commandOwner()]
	return v, ok
}
func (g *mmoShell) indoorBuildReady() (*r.State, protocol.IndoorPose, client.IndoorLease, bool) {
	if g.pending != nil || g.inputFocusBlocked || g.cadencePending() || g.commands.retry != nil || !g.indoor.build.panel.build {
		return nil, protocol.IndoorPose{}, client.IndoorLease{}, false
	}
	if _, pending := g.indoorUnresolved(); pending {
		return nil, protocol.IndoorPose{}, client.IndoorLease{}, false
	}
	s, p, l, ok := g.indoorProjection()
	if !ok {
		return nil, p, l, false
	}
	q, lease, stopped := g.indoor.socket.StoppedWitness()
	return s, p, l, stopped && lease == l && p.Revision == q.Revision && p.X == q.X && p.Y == q.Y && p.Facing == q.Facing
}
func furnitureRef(p r.InteriorPlacement) protocol.FurnitureRef {
	return protocol.FurnitureRef{PlacementID: p.ID, Decor: p.Decor, X: p.X, Y: p.Y}
}
func mmoIndoorQuote(s *r.State, req r.InteriorRequest) (r.InteriorQuote, protocol.FurnitureRef, error) {
	var ref protocol.FurnitureRef
	if req.PlacementID != 0 {
		for _, v := range s.InteriorPlacements() {
			if v.ID == req.PlacementID {
				ref = furnitureRef(v)
				break
			}
		}
	}
	ticket, err := s.PreviewInterior(req)
	if err != nil {
		return r.InteriorQuote{}, ref, err
	}
	q := ticket.Quote()
	ticket.Cancel()
	return q, ref, nil
}
func (g *mmoShell) reviewIndoorRequest(req r.InteriorRequest) bool {
	s, p, l, ok := g.indoorBuildReady()
	if !ok {
		return false
	}
	b := &g.indoor.build
	q, target, err := mmoIndoorQuote(s, req)
	if err != nil {
		b.panel.previewKnown = true
		b.panel.previewOK = false
		b.panel.previewReason = interiorError(err)
		return false
	}
	b.review = &mmoIndoorReview{base: g.preview.s, owner: g.commandOwner(), lease: l, revision: p.Revision, position: world.Vec{X: p.X, Y: p.Y}, facing: p.Facing, quote: q, target: target}
	b.accept = false
	b.panel.previewKnown = true
	b.panel.previewOK = true
	b.panel.previewReason = "Vị trí hợp lệ · xem lại giao dịch"
	return true
}
func (g *mmoShell) confirmIndoorRequest() bool {
	b := &g.indoor.build
	if b.review == nil {
		return false
	}
	v := *b.review
	s, p, l, ok := g.indoorBuildReady()
	if !ok || v.base != g.preview.s || v.owner != g.commandOwner() || v.lease != l || v.revision != p.Revision || v.position != (world.Vec{X: p.X, Y: p.Y}) || v.facing != p.Facing {
		b.review = nil
		b.accept = false
		b.panel.message = "Tiến trình hoặc vị trí đã đổi. Xem lại."
		return false
	}
	q, ref, err := mmoIndoorQuote(s, v.quote.Request)
	if err != nil || q != v.quote || ref != v.target {
		b.review = nil
		b.accept = false
		b.panel.message = "Phiếu đã đổi. Xem lại."
		return false
	}
	var kind protocol.CommandType
	var payload any
	req := q.Request
	switch req.Operation {
	case r.InteriorBuy:
		kind = protocol.CommandFurnitureBuy
		payload = protocol.FurnitureBuyPayload{Decor: req.Decor}
	case r.InteriorPlace:
		kind = protocol.CommandFurniturePlace
		payload = protocol.FurniturePlacePayload{Decor: req.Decor, X: req.X, Y: req.Y}
	case r.InteriorMove:
		kind = protocol.CommandFurnitureMove
		payload = protocol.FurnitureMovePayload{Target: ref, To: protocol.FurnitureDestination{X: req.X, Y: req.Y}}
	case r.InteriorReclaim:
		kind = protocol.CommandFurnitureReclaim
		payload = protocol.FurnitureReclaimPayload{Target: ref, Confirm: true}
	default:
		return false
	}
	request, err := client.NewNonToolCommand(v.revision, kind, payload)
	if err != nil {
		return false
	}
	intent, err := client.NewIndoorFurnitureIntent(g.auth, request, g.indoor.socket)
	if err != nil {
		return false
	}
	b.review = nil
	b.accept = false
	return g.sendMMOIndoorFurniture(intent, false)
}
func (g *mmoShell) sendMMOIndoorFurniture(intent client.IndoorFurnitureIntent, replay bool) bool {
	api, ok := g.api.(client.IndoorCommandAPI)
	if ((!replay || !g.recovery.dispatching) && (g.helpBlocksInput() || g.inputFocusBlocked)) || !ok || g.pending != nil || g.auth.AccessToken == "" || g.commands.retry != nil {
		return false
	}
	owner := g.commandOwner()
	prior, pending := g.indoorUnresolved()
	if pending != replay || pending && !sameMMORequest(prior.Request(), intent.Request()) {
		return false
	}
	if replay {
		intent = prior
	}
	socket := g.indoor.socket
	if !replay {
		if _, _, _, ok := g.indoorBuildReady(); !ok {
			return false
		}
	}
	if g.indoorIntents == nil {
		g.indoorIntents = map[mmoCommandOwner]client.IndoorFurnitureIntent{}
	}
	g.indoorIntents[owner] = intent
	if socket != nil {
		socket.SetDirection(protocol.DirectionStop)
	}
	g.indoor.neutral = true
	a := g.auth
	g.start(func(ctx context.Context) mmoResult {
		op, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		out := client.ExecuteIndoorFurniture(op, api, a, intent, socket, replay)
		v := &mmoIndoorResult{kind: "furniture", auth: a, furniture: &out}
		if out.ReadErr == nil && len(out.Loaded.Farm.Snapshot) > 0 {
			v.state, v.err = decodeMMOFarm(out.Loaded.Farm)
			if v.err == nil && socket != nil && out.Auth == a {
				// Receipt GET may precede the next 10 Hz pose confirmation.
				wait, stop := context.WithTimeout(op, time.Second)
				defer stop()
				ticker := time.NewTicker(15 * time.Millisecond)
				defer ticker.Stop()
				for {
					p, ok := socket.LatestPose()
					if !ok || p.Revision >= out.Loaded.Farm.Revision {
						break
					}
					select {
					case <-wait.Done():
						v.err = client.ErrTransport
						return mmoResult{indoor: v}
					case <-ticker.C:
					}
				}
			}
		}
		return mmoResult{indoor: v}
	})
	return true
}
func (g *mmoShell) finishMMOIndoorFurniture(v *mmoIndoorResult) {
	out := v.furniture
	if out == nil {
		return
	}
	owner := g.commandOwner()
	if _, ok := g.indoorUnresolved(); !ok {
		return
	}
	if !out.RetrySame {
		delete(g.indoorIntents, owner)
	}
	if out.Receipt != nil {
		if g.acknowledgedFloor == nil {
			g.acknowledgedFloor = map[mmoCommandOwner]int64{}
		}
		g.acknowledgedFloor[owner] = max(g.acknowledgedFloor[owner], out.Receipt.Revision)
		g.indoor.floor = max(g.indoor.floor, out.Receipt.Revision)
	}
	if out.Auth.AccessToken == "" {
		g.resetSession()
		g.notice = "Phiên đã hết. Đăng nhập lại để xác minh giao dịch."
		return
	}
	if out.Auth.Account != g.auth.Account || out.Auth.FarmID != g.auth.FarmID {
		g.resetSession()
		return
	}
	if out.Auth != g.auth {
		g.auth = out.Auth
		g.recoverIndoorView()
	}
	if out.RetrySame {
		g.recoverIndoorView()
		g.notice = "Chưa có xác nhận. Đang tự xác minh đúng giao dịch."
		return
	}
	if out.ReadErr != nil || v.err != nil || v.state == nil {
		g.recoverIndoorView()
		g.notice = "Đang tự xác minh tiến trình nội thất."
		return
	}
	loaded := out.Loaded
	if loaded.Profile.Account != g.auth.Account || loaded.Profile.FarmID != g.auth.FarmID || loaded.Farm.FarmID != g.auth.FarmID || !loaded.Farm.ModeCommandsBound || loaded.Farm.Revision < g.indoor.floor || v.state.InTown() || v.state.InInterior() {
		g.recoverIndoorView()
		return
	}
	if g.indoor.mode == "room" && g.indoor.socket != nil {
		p, ok := g.indoor.socket.LatestPose()
		if !ok || p.Revision != loaded.Farm.Revision {
			g.recoverIndoorView()
			return
		}
		if _, ok = mmoIndoorProjection(v.state, p); !ok {
			g.recoverIndoorView()
			return
		}
		if !g.installMMOSnapshot(loaded, v.state) {
			g.recoverIndoorView()
			return
		}
		g.indoor.build.panel.moving = 0
		g.indoor.build.panel.previewKnown = false
		g.indoor.build.panel.previewOK = false
		g.indoor.build.panel.previewReason = ""
		if out.Receipt != nil {
			g.notice = "Server đã cập nhật nội thất."
		} else {
			g.notice = "Giao dịch chưa thực hiện. Hãy xem lại."
		}
		return
	}
	// Receipt reconciled but current mode is still unknown. Do not open farm
	// or recreate an old room lease based on the committed snapshot alone.
	g.recoverIndoorView()
	g.notice = "Đã xác minh giao dịch. Đang tự kiểm tra chế độ nhà/sân."
}
func (g *mmoShell) toggleMMOIndoorBuild(s *r.State) {
	b := &g.indoor.build
	if b.panel.build {
		*b = mmoIndoorBuild{}
		g.indoor.neutral = true
		return
	}
	at := s.InteriorPosition()
	*b = mmoIndoorBuild{panel: riverInteriorPanel{build: true, selected: 0, focus: interiorPlaceButton, cursor: [2]int{int(at.X) / 4 * 4, int(at.Y) / 4 * 4}, message: "Chọn đồ và vị trí · xem trước, rồi xác nhận."}}
	g.indoor.neutral = true
}
func (g *mmoShell) indoorBuildAction(s *r.State, id int) {
	b := &g.indoor.build
	room := r.ActiveInteriorRoom()
	if room == nil || len(room.Decor) == 0 {
		return
	}
	if id == interiorBackButton {
		g.toggleMMOIndoorBuild(s)
		return
	}
	if id >= interiorItemBase && id < interiorItemBase+len(room.Decor) {
		b.panel.selected = id - interiorItemBase
		b.panel.moving = 0
		b.panel.previewKnown = false
		return
	}
	// Only these two fields are used by native placement/picking helpers.
	// Never copy the live renderer's synchronization primitives.
	preview := &riverGame{s: s, interiorUI: b.panel}
	switch id {
	case interiorBuyButton:
		g.reviewIndoorRequest(r.InteriorRequest{Operation: r.InteriorBuy, Decor: room.Decor[b.panel.selected].ID})
	case interiorPlaceButton:
		g.reviewIndoorRequest(preview.interiorPlacementRequest())
	case interiorMoveButton, interiorReclaimButton:
		o, ok := preview.interiorCursorPlacement()
		if !ok {
			b.panel.message = "Chọn đồ đã đặt trong phòng."
			return
		}
		if id == interiorMoveButton {
			b.panel.moving = o.ID
			b.panel.message = "Chọn điểm mới · Space xem trước."
			return
		}
		g.reviewIndoorRequest(r.InteriorRequest{Operation: r.InteriorReclaim, PlacementID: o.ID})
	}
}
func (g *mmoShell) updateMMOIndoorBuild(s *r.State, ready bool) bool {
	b := &g.indoor.build
	if !ready {
		b.review = nil
		b.accept = false
		return b.panel.build
	}
	key := inpututil.IsKeyJustPressed
	x, y := e.CursorPosition()
	click := inpututil.IsMouseButtonJustPressed(e.MouseButtonLeft)
	if !b.panel.build {
		if key(e.KeyB) || farmPadTap(e.StandardGamepadButtonRightTop) || click && interiorActionBoxes[interiorBuildButton].contains(x, y) {
			g.toggleMMOIndoorBuild(s)
			return true
		}
		return false
	}
	if b.review != nil {
		if key(e.KeyEscape) || farmPadTap(e.StandardGamepadButtonRightRight) || click && interiorActionBoxes[interiorCancelQuote].contains(x, y) {
			b.review = nil
			b.accept = false
			return true
		}
		if key(e.KeyArrowLeft) || farmPadTap(e.StandardGamepadButtonLeftLeft) {
			b.accept = false
		}
		if key(e.KeyArrowRight) || farmPadTap(e.StandardGamepadButtonLeftRight) {
			b.accept = true
		}
		if click && interiorActionBoxes[interiorAcceptQuote].contains(x, y) {
			g.confirmIndoorRequest()
			return true
		}
		if key(e.KeyEnter) || farmPadTap(e.StandardGamepadButtonRightBottom) {
			if b.accept {
				g.confirmIndoorRequest()
			} else {
				b.review = nil
			}
			return true
		}
		return true
	}
	if key(e.KeyB) || key(e.KeyEscape) || farmPadTap(e.StandardGamepadButtonRightRight) {
		g.toggleMMOIndoorBuild(s)
		return true
	}
	room := r.ActiveInteriorRoom()
	if room == nil {
		return true
	}
	if key(e.KeyZ) || farmPadTap(e.StandardGamepadButtonFrontTopLeft) {
		b.panel.selected = max(0, b.panel.selected-1)
		b.panel.moving = 0
	}
	if key(e.KeyX) || farmPadTap(e.StandardGamepadButtonFrontTopRight) {
		b.panel.selected = min(len(room.Decor)-1, b.panel.selected+1)
		b.panel.moving = 0
	}
	if interiorRoomBox.contains(x, y) && (!b.panel.mouseSeen || x != b.panel.mouseX || y != b.panel.mouseY) {
		b.panel.cursor = [2]int{(x - interiorScreenX) / interiorZoom / 4 * 4, (y - interiorScreenY) / interiorZoom / 4 * 4}
		b.panel.mouseSeen = true
		b.panel.mouseX = x
		b.panel.mouseY = y
		b.panel.previewKnown = false
	}
	if d := indoorDirection(); d != protocol.DirectionStop && g.frame%6 == 0 {
		switch d {
		case protocol.DirectionUp:
			b.panel.cursor[1] -= 4
		case protocol.DirectionDown:
			b.panel.cursor[1] += 4
		case protocol.DirectionLeft:
			b.panel.cursor[0] -= 4
		case protocol.DirectionRight:
			b.panel.cursor[0] += 4
		}
		b.panel.cursor[0] = max(0, min(room.Size[0]-4, b.panel.cursor[0]))
		b.panel.cursor[1] = max(0, min(room.Size[1]-4, b.panel.cursor[1]))
		b.panel.previewKnown = false
	}
	switch {
	case key(e.KeyP):
		g.indoorBuildAction(s, interiorBuyButton)
	case key(e.KeyM):
		g.indoorBuildAction(s, interiorMoveButton)
	case key(e.KeyR):
		g.indoorBuildAction(s, interiorReclaimButton)
	case key(e.KeySpace) || key(e.KeyEnter) || farmPadTap(e.StandardGamepadButtonRightBottom):
		g.indoorBuildAction(s, interiorPlaceButton)
	}
	if click {
		for _, id := range []int{interiorBuyButton, interiorPlaceButton, interiorMoveButton, interiorReclaimButton, interiorBackButton} {
			if interiorActionBoxes[id].contains(x, y) {
				g.indoorBuildAction(s, id)
				return true
			}
		}
		for i := range room.Decor {
			if interiorItemBox(i).contains(x, y) {
				g.indoorBuildAction(s, interiorItemBase+i)
				return true
			}
		}
	}
	return true
}
func (g *mmoShell) drawIndoorReview(dst *e.Image) {
	b := &g.indoor.build
	if b.review == nil {
		return
	}
	fill(dst, 0, 0, 1280, 720, rgb{15, 32, 25, 170})
	bevel(dst, 304, 220, 672, 300, farmCream)
	g.ui.label(dst, 338, 245, "Xem lại giao dịch nội thất online", 28, bark)
	g.ui.fitLabel(dst, 338, 300, 600, interiorQuoteSummary(b.review.quote), 23, bark)
	g.ui.fitLabel(dst, 338, 360, 600, "Chỉ cập nhật sau khi server xác nhận.", 18, farmMuted)
	for _, v := range []struct {
		id    int
		label string
		focus bool
	}{{interiorCancelQuote, "Quay lại", !b.accept}, {interiorAcceptQuote, "Xác nhận", b.accept}} {
		p := interiorActionBoxes[v.id]
		g.button(dst, p, v.label, v.focus)
	}
}
