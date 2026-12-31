//go:build !js

package desktop

import (
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"slices"
)

func mmoBuildKindBox(i int) box { return box{30 + (i%2)*204, 142 + (i/2)*29, 198, 27} }

func (g *mmoShell) closeMMOBuild() {
	g.farmModalClosed(g.building.open)
	g.building = mmoBuildUI{}
}
func (g *mmoShell) cancelMMOBuildReview() {
	g.building.review = nil
	g.building.reviewPage = 0
	g.building.reviewSeen = 0
	g.building.source = nil
	g.building.specialSource = nil
}
func (g *mmoShell) beginMMOBuild(action func(mmoFarmActionView) (mmoBuildReview, string)) {
	v, ok := g.plainFarmView()
	if !ok {
		g.notify(msgBuildStop)
		return
	}
	review, reason := action(v)
	if reason != "" {
		g.notifyText(noticeHint, reason)
		return
	}
	g.building.review = &review
	g.building.reviewPage = 0
	g.building.reviewSeen = 0
	g.notifyText(noticeHint, review.label)
}
func (g *mmoShell) confirmMMOBuild() {
	p := g.building.review
	if p == nil || g.building.reviewSeen < mmoImpactPages(p)-1 {
		return
	}
	// Exact view and the immutable typed payload are revalidated at
	// confirmation. A fresh preview is required on movement/change.
	if !g.sameFarmReviewContext(p.view) {
		g.cancelMMOBuildReview()
		g.notify(msgReviewChanged)
		return
	}
	if g.sendPlainFarmAction(p.view, p.action, p.payload) {
		g.cancelMMOBuildReview()
	} else if !g.sameFarmReviewContext(p.view) {
		g.cancelMMOBuildReview()
	} else {
		// A Stop keepalive in flight temporarily blocks sending, not the
		// read-only review. Never discard long multi-page consent for a
		// harmless heartbeat; explicit confirmation must be repeated.
		g.notify(msgConfirmStop)
	}
}
func (g *mmoShell) updateMMOBuild(x, y int, click, esc bool) bool {
	b := &g.building
	if g.townBlocksFarm() || !g.commandAvailable() || g.shipping.open {
		g.closeMMOBuild()
		return false
	}
	toggle := g.controls.tap(e.KeyB)
	if !b.open {
		if !toggle {
			return false
		}
		*b = mmoBuildUI{open: true, kind: r.Fence}
		g.notify(msgBuildHelp)
		return true
	}
	if toggle || esc || click && mmoBuildClose.contains(x, y) {
		g.closeMMOBuild()
		return true
	}
	if g.inputFocusBlocked {
		g.cancelMMOBuildReview()
		return true
	}
	if b.review != nil || b.source != nil || b.specialSource != nil {
		if g.mmoMovementInputDown() || b.review != nil && !g.sameFarmReviewContext(b.review.view) || (b.source != nil || b.specialSource != nil) && !g.sameFarmReviewContext(b.sourceView) {
			g.cancelMMOBuildReview()
			g.notify(msgReviewChanged)
		}
	}
	if g.commands.retry != nil {
		g.closeMMOBuild()
		return false // logout remain reachable
	}
	if b.review != nil {
		pages := mmoImpactPages(b.review)
		if pages > 1 {
			if click && mmoImpactNext.contains(x, y) || g.controls.tap(e.KeyPageDown) {
				b.reviewPage = min(pages-1, b.reviewPage+1)
				b.reviewSeen = max(b.reviewSeen, b.reviewPage)
				return true
			}
			if click && mmoImpactPrev.contains(x, y) || g.controls.tap(e.KeyPageUp) {
				b.reviewPage = max(0, b.reviewPage-1)
				return true
			}
		}
		if click && (mmoLogoutBox.contains(x, y)) {
			g.cancelMMOBuildReview()
			return false
		}
		if g.controls.tap(e.KeyEnter) || click && mmoBuildConfirm.contains(x, y) {
			g.confirmMMOBuild()
		}
		return true
	}
	if click && mmoBuildSpecial.contains(x, y) || g.controls.tap(e.KeyT) {
		b.special = !b.special
		b.kind = r.Fence
		if b.special {
			b.kind = r.Oak
		}
		b.mode = mmoBuildPlace
		b.custom = false
		g.cancelMMOBuildReview()
		return true
	}
	kinds := mmoBuildMenuKinds(b.special)
	if g.controls.tap(e.KeyPageUp) || g.controls.tap(e.KeyPageDown) {
		step := 1
		if g.controls.tap(e.KeyPageUp) {
			step = -1
		}
		i := slices.Index(kinds, b.kind)
		b.kind = kinds[(i+len(kinds)+step)%len(kinds)]
		b.mode = mmoBuildPlace
		b.custom = false
		g.cancelMMOBuildReview()
		return true
	}
	for i, k := range kinds {
		if click && mmoBuildKindBox(i).contains(x, y) {
			b.kind = k
			b.custom = false
			b.mode = mmoBuildPlace
			g.cancelMMOBuildReview()
			return true
		}
	}
	acquire := click && mmoBuildBuy.contains(x, y) || g.controls.tap(e.KeyP)
	craft := click && mmoBuildCraft.contains(x, y) || g.controls.tap(e.KeyC)
	if acquire || craft {
		g.cancelMMOBuildReview()
		if g.mmoMovementInputDown() {
			g.notify(msgCollectStop)
			return true
		}
		g.beginMMOBuild(func(v mmoFarmActionView) (mmoBuildReview, string) {
			if mmoSpecialKind(b.kind) {
				return mmoSpecialAcquire(v, b.kind, craft)
			}
			return mmoBuildAcquireReview(v, b.kind, craft)
		})
		return true
	}
	switch {
	case click && mmoBuildPlaceBox.contains(x, y) || g.controls.tap(e.KeyG):
		b.mode = mmoBuildPlace
		g.cancelMMOBuildReview()
		return true
	case click && mmoBuildMoveBox.contains(x, y) || g.controls.tap(e.KeyM):
		b.mode = mmoBuildMove
		g.cancelMMOBuildReview()
		return true
	case click && mmoBuildReturnBox.contains(x, y) || g.controls.tap(e.KeyR):
		b.mode = mmoBuildReturn
		g.cancelMMOBuildReview()
		return true
	case b.kind.Pen() && click && mmoBuildCustom.contains(x, y):
		b.custom = !b.custom
		g.cancelMMOBuildReview()
		return true
	}
	if click && !mmoBuildPanel.contains(x, y) {
		// Preserve logout control below the actual world.
		if x < 0 || x >= 1280 || y < 86 || y >= 626 {
			return !(mmoLogoutBox.contains(x, y))
		}
		if g.mmoMovementInputDown() {
			g.notify(msgPlacementStop)
			return true
		}
		p := g.mmoCamera().worldAt(x, y)
		cell := r.Locate(p)
		if !cell.Valid() {
			return true
		}
		if b.mode == mmoBuildMove && b.source == nil && b.specialSource == nil {
			v, ok := g.plainFarmView()
			if !ok {
				g.notify(msgSelectAfterSync)
				return true
			}
			if special, ok := mmoSpecialTarget(v, cell); ok {
				b.special = true
				b.kind = special.kind
				b.specialSource = &special
				b.sourceView = v
				g.notify(msgPickDestination)
				return true
			}
			_, o, ok := mmoBuildTarget(v, cell)
			if !ok || o.Kind == r.Path {
				g.notify(msgCannotMove)
				return true
			}
			q := mmoBuildRef(o)
			b.source = &q
			b.sourceView = v
			b.kind = o.Kind
			b.special = false
			b.custom = o.IsCustomPen()
			g.notify(msgPickDestination)
			return true
		}
		if b.mode == mmoBuildReturn {
			g.beginMMOBuild(func(v mmoFarmActionView) (mmoBuildReview, string) {
				if special, ok := mmoSpecialTarget(v, cell); ok {
					return mmoSpecialReview(v, special.kind, mmoBuildReturn, special.cell, nil)
				}
				return mmoBuildReturnReview(v, cell)
			})
		} else {
			dest := protocol.BuildingDestination{Row: cell.Row, Col: cell.Col}
			if b.kind.Decor() {
				dest.SubRow = uint8(int(p.Y) % r.Tile / 4)
				dest.SubCol = uint8(int(p.X) % r.Tile / 4)
			}
			g.beginMMOBuild(func(v mmoFarmActionView) (mmoBuildReview, string) {
				if mmoSpecialKind(b.kind) {
					return mmoSpecialReview(v, b.kind, b.mode, cell, b.specialSource)
				}
				return mmoBuildPlacementReview(v, b.kind, b.custom, dest, b.source)
			})
		}
		return true
	}
	return true
}
