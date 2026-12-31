//go:build !js

package desktop

import (
	"context"
	"fmt"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

type mmoFarmMapScope struct {
	owner  mmoCommandOwner
	socket *client.FarmSocket
	lease  client.CadenceLease
	floor  int64
}
type mmoMapPhase string

const (
	mapPhaseStopping mmoMapPhase = "stopping"
	mapPhaseReading  mmoMapPhase = "reading"
	mapPhaseMatching mmoMapPhase = "matching"
	mapPhaseOpen     mmoMapPhase = "open"
)

type mmoFarmMapUI struct {
	phase            mmoMapPhase
	scope            *mmoFarmMapScope
	deadline         time.Time
	abandoned        bool
	pose             client.FarmPose
	state            *r.State
	cursor, observed time.Time
}

func (g *mmoShell) mapContextAvailable() bool {
	return g.farmCapabilities().mapContext
}
func (g *mmoShell) beginMMOFarmMap(now time.Time) bool {
	if g.pending != nil && g.pending.backgroundView {
		g.interruptMMOFarmView()
	}
	if g.farmMap.phase != "" || g.pending != nil || !g.mapContextAvailable() {
		return false
	}
	socket := g.movement.socket
	l, ok := socket.CadenceLease()
	if !ok || l.AccountID != g.auth.Account.ID || l.FarmID != g.auth.FarmID || l.Connection == 0 || l.Generation == 0 {
		return false
	}
	if !socket.SetDirection(protocol.DirectionStop) {
		return false
	}
	g.clearMMOFarmView()
	g.farmNeutral = true
	g.farmMap = mmoFarmMapUI{phase: mapPhaseStopping, scope: &mmoFarmMapScope{owner: g.commandOwner(), socket: socket, lease: l, floor: max(g.loaded.Farm.Revision, g.lastRevision, g.acknowledgedFloor[g.commandOwner()])}, deadline: now.Add(4 * time.Second)}
	g.notify(msgClear)
	return true
}
func (g *mmoShell) currentFarmMapLease() (client.FarmPose, bool) {
	q := g.farmMap.scope
	if q == nil || q.owner != g.commandOwner() || q.socket != g.movement.socket || !g.mapContextAvailable() {
		return client.FarmPose{}, false
	}
	pose, lease, live := q.socket.StoppedWitness()
	if !live || lease != q.lease || pose.Generation != lease.Generation || pose.Revision < q.floor {
		return client.FarmPose{}, false
	}
	return pose, true
}
func (g *mmoShell) closeMMOFarmMap() {
	if g.preview != nil {
		g.preview.closeRiverMap()
	}
	if g.cachedPreview != nil && g.cachedPreview != g.preview {
		g.cachedPreview.closeRiverMap()
	}
	if g.farmMap.phase != "" {
		if g.movement.socket != nil {
			g.movement.socket.SetDirection(protocol.DirectionStop)
		}
		g.farmNeutral = true
	}
	g.farmMap = mmoFarmMapUI{}
}
func (g *mmoShell) startFarmMapRead(pose client.FarmPose, now time.Time) {
	if g.pending != nil {
		return
	}
	q := g.farmMap.scope
	q.floor = max(q.floor, pose.Revision)
	g.farmMap.phase = mapPhaseReading
	g.farmMap.deadline = now.Add(18 * time.Second)
	a, api := g.auth, g.api
	g.start(func(ctx context.Context) mmoResult {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return mmoMapRead{mmoSnapshotResult: loadMMO(ctx, api, a), mapRead: q}
	})
}
func (g *mmoShell) finishFarmMapRead(v mmoMapRead, now time.Time) {
	q := v.mapRead
	if q == nil || g.farmMap.scope != q || g.farmMap.phase != mapPhaseReading || g.commandOwner() != q.owner || g.movement.socket != q.socket {
		return
	}
	abandoned := g.farmMap.abandoned || g.inputFocusBlocked
	// Fetch can rotate its credentials while recovering the same owner.
	// Never continue a map bound to the old transport after that rotation.
	if v.auth.Account != g.auth.Account || v.auth.FarmID != g.auth.FarmID {
		g.closeMMOFarmMap()
		g.resetSession()
		g.notify(msgOwnerMismatch)
		return
	}
	rotated := v.auth.AccessToken != g.auth.AccessToken
	if rotated {
		g.closeMMOFarmMap()
		g.invalidateMMOModeAuth()
	}
	g.auth = v.auth
	if v.err != nil || v.state == nil || v.loaded.Profile.Account != g.auth.Account || v.loaded.Profile.FarmID != q.owner.farm || v.loaded.Farm.FarmID != q.owner.farm || v.loaded.Farm.Revision < q.floor || v.state.InTown() || v.state.InInterior() {
		g.closeMMOFarmMap()
		if v.err != nil {
			g.notifyText(noticeError, mmoNotice(v.err))
		} else {
			g.notify(msgMapInvalid)
		}
		if rotated {
			g.hideMMOPreview()
		}
		return
	}
	if !g.installMMOSnapshot(v.loaded, v.state) {
		g.closeMMOFarmMap()
		return
	}
	if rotated {
		g.openFarmMovement()
		g.farmNeutral = true
		g.notify(msgMapSession)
		return
	}
	if abandoned {
		g.closeMMOFarmMap()
		return
	}
	g.farmMap.phase = mapPhaseMatching
	g.farmMap.deadline = now.Add(4 * time.Second)
}
func sameMMOMapFeet(a, b client.FarmPose) bool {
	return a.Generation == b.Generation && a.Revision == b.Revision && a.X == b.X && a.Y == b.Y && a.Facing == b.Facing && !a.Moving && !b.Moving
}
func (g *mmoShell) currentMapPresentation() bool {
	m := &g.farmMap
	p := g.preview
	if m.phase != mapPhaseOpen || p == nil || p.s != m.state || !p.mapOpen || g.pending != nil || g.loaded.Farm.Revision != m.pose.Revision || !g.loaded.Farm.LastSimulatedAt.Equal(m.cursor) || !g.loaded.Farm.ServerTime.Equal(m.observed) {
		return false
	}
	// A STOP heartbeat can be briefly in flight while the actor stays
	// still. Read-only presentation can retain its already verified feet
	// across that gap. Actual export waits for a fresh atomic STOP ACK.
	if m.scope == nil || m.scope.owner != g.commandOwner() || m.scope.socket != g.movement.socket || !g.mapContextAvailable() {
		return false
	}
	pose, live := m.scope.socket.LatestPose()
	lease, bound := m.scope.socket.CadenceLease()
	return live && bound && lease == m.scope.lease && sameMMOMapFeet(pose, m.pose)
}
func mmoMapFacing(d protocol.Direction) r.Cell {
	return mmoDirectionCell(d)
}

// A shallow State copy changes only the render position; the renderer reads
// all settled economics/crops/weather from the immutable snapshot. Restore
// all temporary UI/animation fields even if a GPU call fails.
func (v *mmoWorldView) withMMOMapPose(p *riverGame, pose client.FarmPose, observed time.Time, draw func()) {
	scratch := v.borrowScene()
	defer scratch.release()
	scratch.state = *p.s
	scratch.state.Player = world.Vec{X: pose.X, Y: pose.Y}
	frame, dir, walk, stride, idle := p.frame, p.dir, p.walk, p.stride, p.idle
	clock := p.realtimeSession.view
	// JPEG rendering builds pen geometry keyed by the projected state.
	// Never retain that key when the same scratch can serve a later map.
	pens := p.penPathCache
	p.frame = max(0, int(observed.Unix()%86400)) * 60
	p.dir, p.walk, p.stride, p.idle = mmoMapFacing(pose.Facing), false, 0, float64(p.frame%120)/60
	p.realtimeSession.view.Active = true
	defer func() {
		p.frame, p.dir, p.walk, p.stride, p.idle = frame, dir, walk, stride, idle
		p.realtimeSession.view = clock
		p.penPathCache = pens
	}()
	p.withRenderView(riverRenderView{state: &scratch.state}, draw)
}
func (g *mmoShell) openMatchedFarmMap(now time.Time) bool {
	pose, ok := g.currentFarmMapLease()
	if !ok || pose.Revision != g.loaded.Farm.Revision {
		return false
	}
	p := g.preview
	cursor, observed := g.loaded.Farm.LastSimulatedAt, g.loaded.Farm.ServerTime
	if cursor.IsZero() || observed.Before(cursor) || p.s.Realtime == nil || p.s.Realtime.AppliedUnix != cursor.Unix() {
		return false
	}
	if !p.s.Fits(world.Vec{X: pose.X, Y: pose.Y}) {
		return false
	}
	g.farmMap.phase = mapPhaseOpen
	g.farmMap.pose, g.farmMap.state, g.farmMap.cursor, g.farmMap.observed = pose, p.s, cursor, observed
	g.withMMOMapPose(p, pose, observed, func() {
		p.mapOpen = true
		p.mapRain = p.renderState().ForecastRain()
		p.resetRiverMapPinInput()
	})
	return true
}
func (g *mmoShell) updateMMOFarmMap(inputReady bool, now time.Time) bool {
	m := &g.farmMap
	if m.phase == "" {
		return inputReady && g.controls.mapToggle() && g.beginMMOFarmMap(now)
	}
	if g.movement.socket != nil {
		g.movement.socket.SetDirection(protocol.DirectionStop)
	}
	g.farmNeutral = true
	closeRequested := !inputReady || !g.controls.focused || g.controls.mapToggle() || g.controls.cancel() || g.controls.padTap(e.StandardGamepadButtonRightRight)
	if m.phase == mapPhaseReading {
		// Don't drop an auth-refresh result. It may be the only valid rotated
		// refresh token; mark abandoned and finish the owned GET safely.
		m.abandoned = m.abandoned || closeRequested
		return true
	}
	if closeRequested {
		g.closeMMOFarmMap()
		return true
	}
	if m.phase != mapPhaseOpen && now.After(m.deadline) {
		g.closeMMOFarmMap()
		g.notify(msgMapStop)
		return true
	}
	switch m.phase {
	case mapPhaseStopping:
		pose, ok := g.currentFarmMapLease()
		if ok {
			g.startFarmMapRead(pose, now)
		}
	case mapPhaseMatching:
		if !g.openMatchedFarmMap(now) {
			if pose, ok := g.currentFarmMapLease(); ok && pose.Revision > g.loaded.Farm.Revision {
				g.closeMMOFarmMap()
				g.notify(msgMapChanged)
			}
		}
	case mapPhaseOpen:
		if !g.currentMapPresentation() {
			g.closeMMOFarmMap()
			g.notify(msgMapPosition)
			return true
		}
		p := g.preview
		g.withMMOMapPose(p, m.pose, m.observed, func() {
			p.stepRiverMapPin(g.controls.mapPin())
		})
		if !p.mapOpen {
			g.closeMMOFarmMap()
		}
	}
	return true
}
func (g *mmoShell) drawMMOFarmMap(dst *e.Image) bool {
	m := &g.farmMap
	if m.phase == "" {
		return false
	}
	if !g.currentMapPresentation() {
		// Modal owns the whole frame during the explicit read. Do not expose
		// a stale world if auth or lease changed before the next Update.
		fill(dst, 0, 0, 1280, 720, dark)
		g.ui.center(dst, 640, 260, "Bản đồ nông trại · server", 31, cream)
		label := "Đang xác nhận vị trí dừng…"
		if m.phase == mapPhaseReading {
			label = "Đang lấy ảnh chụp dữ liệu UTC từ server…"
		}
		if m.phase == mapPhaseMatching {
			label = "Đang đợi vị trí khớp revision…"
		}
		g.ui.center(dst, 640, 318, label, 22, mint)
		g.ui.center(dst, 640, 367, "Esc: quay lại", 18, cream)
		return true
	}
	p := g.preview
	dst.Fill(dark)
	g.withMMOMapPose(p, m.pose, m.observed, func() {
		// Existing native survey is a map, not the exported image. The J button
		// invokes the existing actual full-world renderer and exclusive delivery.
		p.drawRiverMap(dst)
		g.ui.fitLabel(dst, 956, 548, 188, fmt.Sprintf("UTC dữ liệu %s", m.cursor.UTC().Format("15:04")), 15, mint)
		if !g.controls.focused {
			p.cancelQueuedFarmJPEG()
		} else if pose, stopped := g.currentFarmMapLease(); stopped && sameMMOMapFeet(pose, m.pose) {
			p.drawRequestedFarmJPEG()
		}
	})
	return true
}
