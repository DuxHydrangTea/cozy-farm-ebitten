//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	"fmt"
	e "github.com/hajimehoshi/ebiten/v2"
	"math"
)

func (g *mmoShell) drawNativeTown(screen *e.Image) bool {
	t := &g.town
	if t.mode == "" {
		return false
	}
	if t.mode == "choose" && g.preview != nil {
		g.drawMMOFarmScene(screen)
		g.preview.withRenderView(riverRenderView{town: t.panel}, func() { g.preview.drawMMOChannelPanel(screen) })
		return true
	}
	if t.mode == "town" && t.hasFrame && g.preview != nil {
		scratch := g.borrowScene()
		defer scratch.release()
		if cp, ok := projectTown(g.preview.s, t.frame, scratch); ok {
			p := g.preview
			p.frame = g.frame
			now := g.clock.visual.now()
			// Always isolate the online camera from stale farm follow, even
			// for idle or suppressed interpolation. The detached state stays
			// at the exact server pose. Accepted movement is essential spatial
			// presentation, not a cosmetic FX or reduced-motion clock.
			renderPos := cp.Player
			visualMoving := t.frame.Self.Motion == protocol.MotionWalk
			facing := t.frame.Self.Facing
			predicted := false
			if visual, ok := g.sampleTownPrediction(now); ok {
				renderPos = visual.Position
				visualMoving = visual.Moving
				facing = visual.Facing
				predicted = true
				// Do not reveal an earlier accepted interpolation segment when
				// the predictor expires or is suspended.
				t.presentation = mmoTownPresentation{}
			} else if !t.focusBlocked && !t.requireNeutral && !p.debugCollision && !g.fishingLocked() && t.presentation.matches(t.frame) {
				pos, _ := t.presentation.sample(t.frame, now, t.stride)
				renderPos = pos
			} else {
				// A suppressed visual segment must not reappear if a modal
				// or debug view closes inside the interpolation window.
				t.presentation = mmoTownPresentation{}
			}
			dist := 0.0
			if t.hasLastVisual {
				dist = math.Sqrt(world.Dist2(renderPos, t.lastVisual))
			}
			t.lastVisual, t.hasLastVisual = renderPos, true
			prevPredicted := t.lastPredicted
			t.lastPredicted = predicted
			walk, stride, stableFacing := t.anim.step(now, dist, visualMoving, facing, t.frame.Self.Motion == protocol.MotionWalk, predicted, prevPredicted)
			scratch.position = renderPos
			p.idle = float64(g.frame%120) / 60
			p.withRenderView(riverRenderView{state: cp, town: t.panel, townPosition: &scratch.position}, func() {
				p.walk, p.stride, p.dir = walk, stride, mmoDirectionCell(stableFacing)
				defer func() {
					p.stride = t.stride
					p.walk = t.frame.Self.Motion == protocol.MotionWalk
					p.dir = mmoDirectionCell(t.frame.Self.Facing)
				}()
				p.drawRiverFrame(screen)
			})
			if !t.panel.open {
				fill(screen, 0, 626, 1280, 94, dark)
				g.ui.fitLabel(screen, 25, 640, 1230, "Phố chung · WASD · F1 trợ giúp · F3 nhật ký/gần đây · F6 kênh · E quầy/hội/cửa hàng/cổng · Esc: menu", 22, white)

				status := g.townHUDNotice.status(g.loaded.Farm.ModeCommandsBound, g.commands.busy, g.commands.retry != nil)
				hint := g.mmoFishingHint()
				width := 1230.
				if hint != "" {
					width = 925
					g.ui.fitLabel(screen, 975, 675, 280, hint, 18, mint)
				}
				g.ui.fitLabel(screen, 25, 675, width, fmt.Sprintf("%s · %d xu · revision %d · %s", g.auth.Account.Username, g.preview.s.Coins, g.loaded.Farm.Revision, status), 18, mint)

			}
			g.drawMMOTownShop(screen)
			g.drawMMOTownMarket(screen)
			return true
		}
	}
	screen.Fill(dark)
	g.ui.center(screen, 640, 230, "Đang kiểm tra chế độ online", 31, cream)
	g.ui.center(screen, 640, 292, g.notice, 20, mint)
	if g.commands.retry != nil {
		g.ui.center(screen, 640, 350, "Đang xác minh lệnh cũ · Esc: menu", 20, cream)
	} else if t.mode == "recover_leave" || t.mode == "recover_join" {
		g.ui.center(screen, 640, 350, "Đang tự xác minh chế độ · Esc: menu", 20, cream)
	}
	return true
}
