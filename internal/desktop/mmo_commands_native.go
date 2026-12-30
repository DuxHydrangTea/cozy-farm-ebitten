//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

type mmoCommandUI struct {
	kind       protocol.CommandType
	crop       r.Crop
	cropChosen bool
	busy       bool
	// An uncertain POST must be retried with exactly the same request. The
	// player cannot select a different action while this intent is pending.
	retry *protocol.CommandRequest
}

// Retain only nonsecret intent, scoped to exact account/farm identity.
type mmoCommandOwner struct{ account, farm string }

func (g *mmoShell) commandOwner() mmoCommandOwner {
	return mmoCommandOwner{g.auth.Account.ID, g.auth.FarmID}
}
func (g *mmoShell) restoreUnresolvedCommand() {
	if q, ok := g.unresolved[g.commandOwner()]; ok {
		g.commands.retry = &q
		g.notice = "Còn lệnh chưa xác nhận. Đang tự xác minh đúng lệnh cũ."
	}
}

var mmoSowBox = box{30, 642, 124, 44}
var mmoWaterBox = box{166, 642, 124, 44}
var mmoHarvestBox = box{302, 642, 124, 44}
var mmoCropBox = box{438, 642, 350, 44}
var mmoCadenceBoxes = [6]box{{30, 642, 104, 44}, {144, 642, 104, 44}, {258, 642, 104, 44}, {372, 642, 104, 44}, {486, 642, 104, 44}, {600, 642, 188, 44}}

func (g *mmoShell) commandBoxes() [6]box {
	if _, ok := g.cadenceAdapter(); ok {
		return mmoCadenceBoxes
	}
	return [6]box{mmoSowBox, mmoWaterBox, mmoHarvestBox, {}, {}, mmoCropBox}
}

func (g *mmoShell) commandAvailable() bool {
	_, command := g.api.(client.CommandAPI)
	_, cadence := g.cadenceAdapter()
	return !g.townBlocksFarm() && (command || cadence) && g.preview != nil && !g.preview.s.InTown() && !g.preview.s.InInterior()
}
func (g *mmoShell) chooseCrop(step int) {
	if g.preview == nil {
		return
	}
	s := g.preview.s
	crops := r.Crops()
	start := 0
	for i, c := range crops {
		if c == g.commands.crop {
			start = i
			break
		}
	}
	for n := 1; n <= len(crops); n++ {
		c := crops[(start+n*step+len(crops))%len(crops)]
		if s.BagQty(r.SeedItem(c)) > 0 {
			g.commands.crop = c
			g.commands.cropChosen = true
			return
		}
	}
	g.commands.cropChosen = false
}
func (g *mmoShell) initCommandSelection() {
	if g.preview == nil {
		return
	}
	s := g.preview.s
	if !g.commands.cropChosen || !g.commands.crop.Valid() || s.BagQty(r.SeedItem(g.commands.crop)) <= 0 {
		g.commands.crop = s.PrimarySeed()
		g.commands.cropChosen = s.BagQty(r.SeedItem(g.commands.crop)) > 0
	}
}
func (g *mmoShell) targetMMOCell(x, y int) (r.Cell, bool) {
	if g.inputFocusBlocked || !g.commandAvailable() || !g.farmMovementReady() || !mmoFarmViewportContains(x, y) || !g.farmCameraInputReady() {
		return r.At(-1, -1), false
	}
	p := g.mmoCamera().worldAt(x, y)
	cell := r.Locate(p)
	return cell, cell.Valid()
}
func (g *mmoShell) newFarmCommand(cell r.Cell) {
	if g.inputFocusBlocked || !g.commandAvailable() || !cell.Valid() || g.pending != nil || g.commands.retry != nil || g.cadencePending() || g.cadenceVisualActive() || g.commands.kind == "" {
		return
	}
	if g.commands.kind == protocol.CommandSow && !g.commands.cropChosen {
		g.notice = "Không có hạt giống. Chọn hạt từ túi trước."
		return
	}
	if g.movement.enabled && (!g.farmMovementReady() || g.movement.pose.Moving) {
		g.notice = "Dừng lại và chờ đồng bộ vị trí trước khi thao tác."
		return
	}
	var q protocol.CommandRequest
	var err error
	if _, ok := g.cadenceAdapter(); ok {
		kind := g.commands.kind
		if kind == protocol.CommandClear {
			if _, ok := g.preview.s.SurfaceResourceAt(cell); ok {
				kind = protocol.CommandStrikeSurface
			}
		}
		if notice := g.farmToolPrecheck(kind, cell); notice != "" {
			g.notice = notice
			return
		}
		q, err = client.NewToolIntent(g.loaded.Farm.Revision, kind, cell.Row, cell.Col, uint8(g.commands.crop))
	} else {
		q, err = client.NewCommand(g.loaded.Farm.Revision, g.commands.kind, cell.Row, cell.Col, uint8(g.commands.crop))
	}
	if err != nil {
		g.notice = "Không tạo được yêu cầu."
		return
	}
	if g.beginCadence(q) {
		return
	}
	if g.movement.enabled {
		g.notice = "Chưa có transport cadence; công cụ đang khóa."
		return
	}
	g.sendFarmCommand(q)
}

// Farm callers keep their existing API; an exact retained Town intent is
// dispatched by its origin scope, never by the current visible mode.
func (g *mmoShell) sendFarmCommand(q protocol.CommandRequest) {
	scope := client.ModeFarm
	if prior, ok := g.unresolved[g.commandOwner()]; ok && sameMMORequest(prior, q) && g.unresolvedScopes[g.commandOwner()] == client.ModeTown {
		scope = client.ModeTown
	}
	g.sendMMOCommand(q, scope)
}
func (g *mmoShell) sendTownCommand(q protocol.CommandRequest) { g.sendMMOCommand(q, client.ModeTown) }
func sameMMORequest(a, b protocol.CommandRequest) bool {
	return a.RequestID == b.RequestID && a.Type == b.Type && a.ExpectedRevision == b.ExpectedRevision && bytes.Equal(a.Payload, b.Payload)
}
func (g *mmoShell) retryMMOCommand() {
	if g.commands.retry == nil {
		return
	}
	scope := g.unresolvedScopes[g.commandOwner()]
	if scope == 0 {
		scope = client.ModeFarm
	}
	g.sendMMOCommand(*g.commands.retry, scope)
}
func (g *mmoShell) sendMMOCommand(q protocol.CommandRequest, scope client.ModeCommandScope) {
	if (!g.recovery.dispatching && (g.helpBlocksInput() || g.inputFocusBlocked)) || g.farmMap.phase != "" || g.fishingLocked() || g.refillAnomalyLocked() || g.pending != nil || g.auth.AccessToken == "" || g.cadencePending() {
		return
	}
	owner := g.commandOwner()
	if owner.account == "" || owner.farm == "" {
		return
	}
	prior, recovering := g.unresolved[owner]
	if g.recovery.dispatching && !recovering {
		return
	}
	if recovering && !sameMMORequest(prior, q) {
		g.notice = "Còn lệnh chưa xác nhận. Đang tự xác minh đúng lệnh cũ."
		return
	}
	if recovering {
		if got := g.unresolvedScopes[owner]; got != 0 && got != scope {
			g.notice = "Lệnh cũ thuộc chế độ khác."
			return
		}
	}
	retained, retainedBound := g.unresolvedMode[owner]
	modeBound := retainedBound || g.movement.enabled || scope == client.ModeTown || g.loaded.Farm.ModeCommandsBound
	var modeAPI client.ModeCommandAPI
	var intent client.ModeCommandIntent
	var farm *client.FarmSocket
	var town *client.TownConnection
	var legacy client.CommandAPI
	if modeBound {
		api, ok := g.api.(client.ModeCommandAPI)
		if !ok || !retainedBound && !g.loaded.Farm.ModeCommandsBound {
			g.notice = "Server chưa xác nhận lệnh theo phiên di chuyển. Chờ tự xác minh quyền thao tác."
			return
		}
		modeAPI = api
		if !recovering {
			if g.cadenceVisualActive() || q.ExpectedRevision != g.loaded.Farm.Revision {
				g.notice = "Chờ đồng bộ tiến trình trước khi thao tác."
				return
			}
			if scope == client.ModeFarm {
				if !g.farmMovementReady() || g.townBlocksFarm() || g.movement.pose.Moving {
					g.notice = "Dừng lại và chờ vị trí server."
					return
				}
				farm = g.movement.socket
				if farm == nil {
					return
				}
				pose, lease, stopped := farm.StoppedWitness()
				if !stopped || lease.AccountID != owner.account || lease.FarmID != owner.farm || pose.Revision != q.ExpectedRevision {
					g.notice = "Chờ server xác nhận đã dừng và đúng tiến trình."
					return
				}
			} else {
				if _, ok := g.townCommandProjection(); !ok {
					g.notice = "Dừng lại ở đúng quầy và chờ phố cập nhật."
					return
				}
				town = g.town.conn
			}
		}
		if retainedBound {
			if !recovering || !sameMMORequest(retained.Request(), q) {
				g.notice = "Lệnh trước đó không khớp."
				return
			}
			intent = retained // immutable provenance survives a capability downgrade
		} else {
			var e error
			if recovering {
				// Older legacy request can only query its exact historical
				// receipt after upgrade; never attach fresh movement authority.
				intent, e = client.NewModeReceiptIntent(g.auth, g.loaded, scope, q)
			} else {
				intent, e = client.NewModeCommandIntent(g.auth, g.loaded, scope, q, farm, town)
			}
			if e != nil {
				g.notice = "Lệnh hoặc phiên không hợp lệ."
				return
			}
		}
	} else {
		api, ok := g.api.(client.CommandAPI)
		if !ok || scope != client.ModeFarm {
			return
		}
		if _, cadence := g.cadenceAdapter(); cadence && isMMOTool(q.Type) {
			g.notice = "Công cụ cần phiên thao tác M2."
			return
		}
		legacy = api
	}
	if g.unresolved == nil {
		g.unresolved = make(map[mmoCommandOwner]protocol.CommandRequest)
	}
	if g.unresolvedScopes == nil {
		g.unresolvedScopes = make(map[mmoCommandOwner]client.ModeCommandScope)
	}
	q.Payload = bytes.Clone(q.Payload)
	g.unresolved[owner] = q
	g.unresolvedScopes[owner] = scope
	if modeBound {
		if g.unresolvedMode == nil {
			g.unresolvedMode = make(map[mmoCommandOwner]client.ModeCommandIntent)
		}
		g.unresolvedMode[owner] = intent
	}
	g.commands.busy = true
	a := g.auth
	g.start(func(ctx context.Context) mmoResult {
		var out client.CommandOutcome
		if modeBound {
			out = client.ExecuteModeCommand(ctx, modeAPI, a, intent, farm, town, recovering)
		} else {
			out = client.ExecuteCommand(ctx, legacy, a, q)
		}
		result := mmoResult{command: &out, request: &q}
		if len(out.Loaded.Farm.Snapshot) > 0 {
			s, err := decodeMMOFarm(out.Loaded.Farm)
			if err != nil {
				out.ReadErr = err
				out.Loaded = client.Loaded{}
			} else {
				result.state = s
			}
		}
		return result
	})
}

// Token rotation breaks both live mode leases. Retain the current channel and
// receipt floor, never silently return to farm or rearm old mode authority.
func (g *mmoShell) invalidateMMOModeAuth() {
	if g.indoor.mode != "" {
		g.recoverIndoorView()
	}
	if g.movement.socket != nil {
		g.closeFarmMovement()
	}
	if g.town.mode != "" && g.town.joined.ChannelID != "" {
		g.recoverTownCommandView()
	}
}
func (g *mmoShell) recoverTownCommandView() {
	t := &g.town
	if t.joined.ChannelID == "" {
		return
	}
	t.revisionFloor = max(t.revisionFloor, g.loaded.Farm.Revision, g.lastRevision, g.acknowledgedFloor[g.commandOwner()])
	g.closeTownStream()
	g.townShop = mmoTownShop{}
	t.mode = "recover_join"
	t.target = t.joined.ChannelID
	t.uncertain = true
}
func (g *mmoShell) hideMMOPreview() {
	g.movement.camera = mmoFarmCameraRuntime{}
	g.clearCadenceFeel()
	if g.preview != nil {
		g.cachedPreview = g.preview
	}
	g.preview = nil
	g.loaded = client.Loaded{}
}
func (g *mmoShell) finishFarmCommand(result mmoResult) {
	out := result.command
	g.commands.busy = false
	if out == nil || result.request == nil {
		return
	}
	if isMMOMarketCommand(result.request.Type) {
		defer func() {
			if out.RetrySame || out.CommandErr != nil || out.ReadErr != nil || result.state == nil || out.Receipt == nil || (g.townMarket.open && g.loaded.Farm.Revision < out.Receipt.Revision) {
				g.marketAfterFailure(g.notice, out.RetrySame)
			}
		}()
	}
	owner := g.commandOwner()
	refillMismatch := g.verifyMMORefillResult(owner, result.request, out, result.state) != nil
	if refillMismatch {
		out.ReadErr = client.ErrResponse
		g.closeFarmMovement()
	}
	scope := g.unresolvedScopes[owner]
	_, retainedBound := g.unresolvedMode[owner]
	bound := retainedBound || g.loaded.Farm.ModeCommandsBound || scope == client.ModeTown
	if !out.RetrySame {
		delete(g.unresolved, owner)
		delete(g.unresolvedScopes, owner)
		delete(g.unresolvedMode, owner)
	}
	// A valid receipt is not an unresolved POST even if refresh/read
	// expires the session. Keep its minimum revision across re-login.
	if out.Receipt != nil {
		if g.acknowledgedFloor == nil {
			g.acknowledgedFloor = make(map[mmoCommandOwner]int64)
		}
		g.acknowledgedFloor[owner] = max(g.acknowledgedFloor[owner], out.Receipt.Revision)
	}
	if g.auth.AccessToken != "" && g.auth.AccessToken != out.Auth.AccessToken {
		g.invalidateMMOModeAuth()
	}
	g.auth = out.Auth
	if g.auth.AccessToken == "" {
		g.resetSession()
		if refillMismatch {
			g.notice = "Kết quả châm bình chưa khớp. Đăng nhập lại để đồng bộ."
		} else if out.Receipt != nil {
			g.notice = "Server đã xử lý. Đăng nhập lại để đồng bộ tiến trình."
		} else if out.RetrySame {
			g.notice = "Phiên đã hết. Đăng nhập lại để tiếp tục lệnh chưa xác nhận."
		} else {
			g.notice = "Phiên đã hết. Đăng nhập lại để đọc tiến trình server."
		}
		return
	}
	if out.RetrySame {
		// No optimistic changes: hold the old preview solely for context.
		q := *result.request
		if out.ReadErr != nil {
			// An uncertain POST still owns its immutable UUID, not a live
			// movement lease after an invalid owned read. Replay remains
			// receipt-only even when the visible farm is hidden.
			g.invalidateMMOModeAuth()
			g.hideMMOPreview()
		} else if result.state != nil {
			g.installMMOSnapshot(out.Loaded, result.state)
		}
		g.commands.retry = &q
		g.notice = "Chưa nhận xác nhận. Đang tự xác minh đúng lệnh cũ."
		return
	}
	g.commands.retry = nil
	// Acknowledged server revision is the new lower bound even if GET
	// failed. A later GET must not show an older farm as current.
	if out.Receipt != nil {
		g.hasRevision = true
		g.lastRevision = max(g.lastRevision, out.Receipt.Revision)
	}
	if out.ReadErr != nil {
		// The owned read is the authority for the current gameplay view.
		// A valid receipt proves its mutation and floor, not that the old
		// mode lease can be retained when the read fails, even when the
		// access token did not rotate. Explicit R recovery is GET-only.
		g.invalidateMMOModeAuth()
		g.hideMMOPreview()
		if refillMismatch {
			g.notice = "Kết quả châm bình không khớp. Đang tự xác minh lại."
		} else if out.Receipt != nil {
			g.notice = "Server đã xử lý. Đang tự xác minh kết quả."
		} else {
			g.notice = "Không đồng bộ được dữ liệu mới. Hãy thử lại."
		}
		return
	}
	if result.state != nil {
		if !g.installMMOSnapshot(out.Loaded, result.state) {
			return
		}
		g.openFarmMovement()
	}
	if out.CommandErr != nil {
		var apiErr *client.Error
		if errors.As(out.CommandErr, &apiErr) && apiErr.Code == string(protocol.CodeForbidden) {
			if bound {
				g.notice = "Phiên/quầy đã đổi. Chọn lại lệnh sau khi đồng bộ."
				return
			}
			g.resetSession()
			g.notice = "Không có quyền thao tác. Hãy đăng nhập lại."
			return
		}
		var label = "Server từ chối thao tác. Kiểm tra ô đất và tầm với."
		if apiErr != nil {
			switch apiErr.Code {
			case string(protocol.CodeStaleRevision), string(protocol.CodeRequestConflict):
				label = "Nông trại đã đổi. Hãy chọn lại ô đất."
			case string(protocol.CodeBagFull):
				label = "Túi đầy. Hãy giải phóng chỗ trước."
			}
		}
		g.notice = label
		return
	}
	if out.Receipt != nil {
		switch result.request.Type {
		case protocol.CommandSow:
			g.notice = "Server đã gieo hạt."
		case protocol.CommandWater:
			g.notice = "Server đã tưới cây."
		case protocol.CommandRefill:
			g.notice = "Server đã châm đầy bình."
		case protocol.CommandResidentGreet:
			g.notice = "Server đã ghi nhận chào hỏi."
		case protocol.CommandResidentGift:
			g.notice = "Server đã ghi nhận tặng quà."
		case protocol.CommandGardenDonate:
			g.notice = "Server đã ghi nhận đóng góp."
		case protocol.CommandGardenClaim:
			g.notice = "Server đã trao hạt giống."
		case protocol.CommandGardenInauguration:
			g.notice = "Server đã ghi nhận dự lễ."
		case protocol.CommandResidentStory:
			g.notice = "Server đã đánh dấu mẩu chuyện đã đọc."
		case protocol.CommandResidentPin:
			var v protocol.ResidentPinPayload
			if json.Unmarshal(result.request.Payload, &v) == nil {
				if v.Pinned {
					g.notice = "Server đã ghim đơn hàng."
				} else {
					g.notice = "Server đã bỏ ghim đơn hàng."
				}
			}
		case protocol.CommandCollectionClaim:
			g.notice = "Server đã nhận phần thưởng bộ sưu tập."
		case protocol.CommandCollectionObserve:
			g.notice = "Server đã ghi nhận quan sát."
		case protocol.CommandShip, protocol.CommandWithdrawShip:
			var payload protocol.ItemQuantityPayload
			if json.Unmarshal(result.request.Payload, &payload) == nil {
				g.notice = fmt.Sprintf("Server đã gửi %d vào giỏ giao hàng.", payload.Quantity)
				if result.request.Type == protocol.CommandWithdrawShip {
					g.notice = fmt.Sprintf("Server đã lấy %d về túi.", payload.Quantity)
				}
			}
		case protocol.CommandBuildAcquire, protocol.CommandBuildPlace, protocol.CommandBuildMove, protocol.CommandBuildReclaim, protocol.CommandHiveBuy, protocol.CommandHivePlace, protocol.CommandHiveMove, protocol.CommandHiveReturn, protocol.CommandTreePlace, protocol.CommandTreeMove, protocol.CommandTreeReturn:
			g.notice = "Server đã cập nhật công trình."
		case protocol.CommandResidentDelivery, protocol.CommandKitchenStart, protocol.CommandKitchenCollect:
			g.notice = "Server đã xác nhận đơn/mẻ bếp."
			g.townShop.afterCommit(g.notice)
		case protocol.CommandMarketDeposit, protocol.CommandMarketWithdraw, protocol.CommandMarketReprice, protocol.CommandMarketOpen, protocol.CommandMarketClose, protocol.CommandMarketCollect, protocol.CommandFairEntry, protocol.CommandFairReturn, protocol.CommandFairOrder, protocol.CommandFairClaim:
			g.notice = mmoMarketReceiptMessage(result.request.Type, out.Receipt.Result)
			if result.state != nil && g.loaded.Farm.Revision >= out.Receipt.Revision {
				g.marketAfterCommit(g.notice)
			}

		case protocol.CommandTreeBuy, protocol.CommandForgeUpgrade:
			g.notice = "Server đã cập nhật kho giống/công cụ."
			g.townShop.afterCommit(g.notice)
		case protocol.CommandTownTrade:
			var v protocol.TownTradePayload
			if json.Unmarshal(result.request.Payload, &v) == nil {
				verb := "mua"
				if v.Mode == "sell" {
					verb = "bán"
				}
				g.notice = fmt.Sprintf("Server đã %s %d × %s.", verb, v.Quantity, r.FarmItem(v.ItemID).Name())
				g.townShop.afterCommit(g.notice)
			}

		case protocol.CommandHarvest:
			g.notice = "Server đã thu hoạch vào túi."
			var result struct {
				Quantity int `json:"quantity"`
			}
			if json.Unmarshal(out.Receipt.Result, &result) == nil && result.Quantity > 0 {
				g.notice = fmt.Sprintf("Server đã thu +%d nông sản vào túi.", result.Quantity)
			}
		}
	}
}

// Return true if the input belonged to the command toolbar/world, preventing
// the same physical click from invoking a second frontend action.
func (g *mmoShell) updateFarmCommands(x, y int, click, esc bool) bool {
	if g.inputFocusBlocked || !g.commandAvailable() || g.commands.retry != nil || g.cadencePending() {
		return false
	}
	if esc && g.commands.kind != "" {
		g.commands.kind = ""
		g.notice = ""
		return true
	}
	boxes := g.commandBoxes()
	_, cadence := g.cadenceAdapter()
	switch {
	case inpututil.IsKeyJustPressed(e.Key1) || click && boxes[0].contains(x, y):
		g.commands.kind = protocol.CommandSow
		g.notice = ""
		return true
	case inpututil.IsKeyJustPressed(e.Key2) || click && boxes[1].contains(x, y):
		g.commands.kind = protocol.CommandWater
		g.notice = ""
		return true
	case inpututil.IsKeyJustPressed(e.Key3) || click && boxes[2].contains(x, y):
		g.commands.kind = protocol.CommandHarvest
		g.notice = ""
		return true
	case cadence && (inpututil.IsKeyJustPressed(e.Key4) || click && boxes[3].contains(x, y)):
		g.commands.kind = protocol.CommandHoe
		g.notice = ""
		return true
	case cadence && (inpututil.IsKeyJustPressed(e.Key5) || click && boxes[4].contains(x, y)):
		g.commands.kind = protocol.CommandClear
		g.notice = ""
		return true
	case inpututil.IsKeyJustPressed(e.KeyC) || click && boxes[5].contains(x, y):
		g.chooseCrop(1)
		g.commands.kind = protocol.CommandSow
		g.notice = ""
		return true
	}
	if click {
		if cell, ok := g.targetMMOCell(x, y); ok && g.commands.kind != "" {
			g.newFarmCommand(cell)
			return true
		}
	}
	return false
}
func (g *mmoShell) drawMMOTool(dst *e.Image, b box, label string, active bool, icon func(float64, float64) bool) {
	c := track
	if active {
		c = maize
	}
	_, cadence := g.cadenceAdapter()
	if g.commands.busy || g.commands.retry != nil || g.cadencePending() || g.movement.enabled && (!cadence || !g.farmMovementReady()) {
		c = rgb{138, 131, 111, 255}
	}
	mmoRect(dst, b, c)
	mmoBorder(dst, b, ink)
	x := float64(b.x + b.w/2)
	available := b.w - 12
	if icon != nil && icon(float64(b.x+20), float64(b.y+b.h/2)) {
		x += 15
		available -= 30
	}
	size := 20.
	if w := g.ui.measure(label, size); w > float64(available) {
		size *= float64(available) / w
	}
	g.ui.center(dst, x, float64(b.y+8), label, size, ink)
}
func (g *mmoShell) drawFarmCommandBar(dst *e.Image) {
	if !g.commandAvailable() {
		g.ui.label(dst, 30, 638, "Nông trại · Chỉ xem", 28, maize)
		g.ui.label(dst, 30, 674, "Chưa có lệnh cho khu vực này.", 18, cream)
		return
	}
	seedIcon := func(x, y float64) bool {
		return g.commands.cropChosen && g.preview.drawSeedIcon(dst, g.commands.crop, x, y, 1.5)
	}
	waterIcon := func(x, y float64) bool {
		im := g.preview.art["wateringCan"]
		if im == nil {
			return false
		}
		op := &e.DrawImageOptions{Filter: e.FilterNearest}
		op.GeoM.Scale(1.5, 1.5)
		op.GeoM.Translate(x-12, y-12)
		dst.DrawImage(im, op)
		return true
	}
	harvestIcon := func(x, y float64) bool {
		// A wheat icon represents harvesting; never change the authoritative
		// selected crop or aim just to draw the toolbar.
		if sheet := g.preview.art["hotbarFood"]; sheet != nil {
			k := hotbarProduce[r.CropWheat]
			im := cutRiver(sheet, k%8*16, k/8*16, 16, 16)
			if im != nil {
				op := &e.DrawImageOptions{Filter: e.FilterNearest}
				op.GeoM.Scale(1.5, 1.5)
				op.GeoM.Translate(x-12, y-12)
				dst.DrawImage(im, op)
				return true
			}
		}
		return false
	}
	boxes := g.commandBoxes()
	_, cadence := g.cadenceAdapter()
	g.drawMMOTool(dst, boxes[0], "1 · Gieo", g.commands.kind == protocol.CommandSow, seedIcon)
	g.drawMMOTool(dst, boxes[1], "2 · Tưới", g.commands.kind == protocol.CommandWater, waterIcon)
	g.drawMMOTool(dst, boxes[2], "3 · Thu", g.commands.kind == protocol.CommandHarvest, harvestIcon)
	if cadence {
		toolIcon := func(key string) func(float64, float64) bool {
			return func(x, y float64) bool {
				im := g.preview.art[key]
				if im == nil {
					return false
				}
				op := &e.DrawImageOptions{Filter: e.FilterNearest}
				op.GeoM.Scale(1.5, 1.5)
				op.GeoM.Translate(x-12, y-12)
				dst.DrawImage(im, op)
				return true
			}
		}
		g.drawMMOTool(dst, boxes[3], "4 · Cuốc", g.commands.kind == protocol.CommandHoe, toolIcon("hoe"))
		key := "axe"
		mx, my := e.CursorPosition()
		if cell, ok := g.targetMMOCell(mx, my); ok {
			if _, surface := g.preview.s.SurfaceResourceAt(cell); surface {
				key = "pickaxe"
			}
		}
		g.drawMMOTool(dst, boxes[4], "5 · Dọn", g.commands.kind == protocol.CommandClear, toolIcon(key))
	}
	cropLabel := "C · Chưa có hạt"
	if g.commands.cropChosen {
		cropLabel = fmt.Sprintf("C · %s (%d)", g.commands.crop.Name(), g.preview.s.BagQty(r.SeedItem(g.commands.crop)))
	}
	g.drawMMOTool(dst, boxes[5], cropLabel, g.commands.kind == protocol.CommandSow, seedIcon)
	msg := g.notice
	if g.commands.busy {
		msg = "Đang gửi thao tác tới server…"
		if t := g.cadenceTracker(); t != nil && t.Phase() == client.CadenceReading {
			msg = "Đang đồng bộ kết quả server…"
		}
	}
	if level, _, ok := g.mmoWaterPreview(time.Now(), e.IsMouseButtonPressed(e.MouseButtonLeft)); ok {
		msg = fmt.Sprintf("Tưới · bậc %d (dự kiến) · thả để server xác nhận", level+1)
	}
	if msg == "" {
		msg = "Chọn thao tác, bấm ô đất gần nhân vật. Server kiểm tra."
	}
	g.ui.fitLabel(dst, 30, 689, 780, msg, 19, cream)
	if g.commands.busy || g.commands.retry != nil || g.cadencePending() || g.commands.kind == "" {
		return
	}
	x, y := e.CursorPosition()
	cell, ok := g.targetMMOCell(x, y)
	if !ok {
		return
	}
	cam := g.mmoCamera()
	sx, sy := float64(cell.Col*r.Tile*2-cam.x), float64(cell.Row*r.Tile*2-cam.y)
	if sy >= mmoFarmHUDHeight && sy+32 <= mmoFarmWorldBottom && sx >= 0 && sx+32 <= 1280 {
		border(dst, sx, sy, 32, 32, 2, maize)
	}
}
