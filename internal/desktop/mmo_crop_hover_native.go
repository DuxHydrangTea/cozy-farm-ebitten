//go:build !js

package desktop

import (
	"crypto/sha256"
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// The anonymous presentation layer is never an admission or input witness.
// Keep hover behind all interactive panels, and do not cross owner/recovery.
func (g *mmoShell) mmoFarmHoverBlocked() bool {
	p := g.preview
	return p == nil || p.s == nil || p.s.InTown() || p.s.InInterior() ||
		g.auth.AccessToken == "" || g.recovery.active || g.inputFocusBlocked ||
		g.townBlocksFarm() || g.indoor.mode != "" || g.helpBlocksInput() ||
		g.farmMap.phase != "" || g.fishingLocked() || g.shipping.open || g.shipping.armed ||
		g.journal.ui.open || g.journal.read != nil || g.townShop.open ||
		g.townMarket.open || g.townMarket.read != nil || g.productive.open ||
		g.building.open || g.building.review != nil || g.building.source != nil ||
		g.building.specialSource != nil || g.refillAnomalyLocked() ||
		p.fishingModal() || p.fishingOtherModal()
}

func (g *mmoShell) mmoHoverSnapshotValid() bool {
	owner := g.commandOwner()
	rev := g.loaded.Farm.Revision
	if owner.account == "" || owner.farm == "" || !g.hasRevision ||
		g.loaded.Farm.FarmID != owner.farm || g.loaded.Profile.Account != g.auth.Account ||
		g.loaded.Profile.FarmID != owner.farm || g.loaded.Profile.AppearanceID != protocol.DefaultAppearanceKey ||
		rev != g.lastRevision || rev < g.acknowledgedFloor[owner] || rev < g.observedFloor[owner] {
		return false
	}
	if _, unresolved := g.unresolved[owner]; unresolved || g.commands.retry != nil {
		return false
	}
	if g.movement.enabled && !g.farmMovementReady() {
		return false
	}
	return true
}

func (g *mmoShell) mmoCropHoverPlot(cam riverCamera, x, y int) (r.Cell, r.Plot, bool) {
	if g.mmoFarmHoverBlocked() || !g.mmoHoverSnapshotValid() || g.cadencePending() ||
		g.cadenceVisualActive() || g.commands.busy || (g.pending != nil && !g.pending.backgroundView) ||
		!g.farmCameraInputReady() || !mmoFarmViewportContains(x, y) {
		return r.At(-1, -1), r.Plot{}, false
	}
	if g.preview.mapPin.hasPin && (box{1050, 250, 155, 48}).contains(x, y) {
		return r.At(-1, -1), r.Plot{}, false
	}
	// Exclude the world contextual controls conservatively, even when hidden.
	if (box{816, 570, 214, 30}).contains(x, y) || (box{1046, 570, 214, 30}).contains(x, y) {
		return r.At(-1, -1), r.Plot{}, false
	}
	q := r.Locate(cam.worldAt(x, y))
	if !q.Valid() {
		return q, r.Plot{}, false
	}
	f := g.preview.s.Fields[q.ID()]
	return q, f, f.Planted && !f.Bare && f.Crop.Valid()
}

// Growth/ETA comes exclusively from the verified server snapshot. There is
// no elapsed-time extrapolation or readiness claim based on the local clock.
func mmoCropHoverText(s *r.State, f r.Plot) (string, string, float64) {
	timing := s.CropTiming(f)
	status := "Đã chín · lần đồng bộ"
	if f.Growth < 1 {
		status = "~" + realtimeWetDuration(timing.WetDaysLeft) + " nếu đủ ẩm · lúc đồng bộ"
		if s.RealtimeRules == nil {
			status = farmRemaining(timing.WetDaysLeft, 1)
		}
	}
	return f.Crop.Name(), status, timing.Fraction
}

const mmoCropHoverH = 82

func (g *mmoShell) mmoCropHoverBounds(q r.Cell, f r.Plot, width int, cam riverCamera) box {
	blocks := [...]box{{816, 570, 214, 30}, {1046, 570, 214, 30}, {}}
	if g.preview.mapPin.hasPin {
		blocks[2] = box{1050, 250, 155, 48}
	}
	actor := box{cam.px - cam.x - 18, cam.py - cam.y - 45, 36, 48}
	return g.preview.placeCropHoverBounds(q, f, width, mmoCropHoverH, cam.x, cam.y, mmoFarmHUDHeight, mmoFarmWorldBottom, actor, true, blocks[:])
}

func (g *mmoShell) drawMMOCropHover(dst *e.Image, cam riverCamera, q r.Cell, f r.Plot) {
	name, status, fraction := mmoCropHoverText(g.preview.s, f)
	width := max(166, int(math.Ceil(max(g.ui.measure(name, 19), g.ui.measure(status, 17))))+16)
	b := g.mmoCropHoverBounds(q, f, width, cam)
	if b.w == 0 {
		return
	}
	x, y, w := float64(b.x), float64(b.y), float64(b.w)
	fill(dst, x, y, w, mmoCropHoverH, rgb{22, 40, 32, 245})
	border(dst, x, y, w, mmoCropHoverH, 2, mocLaGold)
	g.ui.center(dst, x+w/2, y+2, name, 19, farmCream)
	g.ui.center(dst, x+w/2, y+23, status, 17, farmCream)
	bar := func(dy float64, caption string, frac float64, tint rgb) {
		g.ui.label(dst, x+7, y+dy-4, caption, 16, farmCream)
		trackWidth := width - 48
		fill(dst, x+40, y+dy, float64(trackWidth), 8, rgb{77, 88, 78, 255})
		if n := cropBarPixels(frac, trackWidth); n > 0 {
			fill(dst, x+40, y+dy, float64(n), 8, tint)
		}
	}
	bar(47, "Lớn", fraction, rgb{134, 222, 99, 255})
	bar(65, "Ẩm", f.Moist/100, rgb{82, 190, 241, 255})
}

// Exact ARM ACK only. Bounded visual matrix of the existing domain Targets
// computed once per gesture; no full-state copy or lookup on each Draw.
type mmoWaterChargePreview struct {
	id             string
	start, expires time.Time
	level          int
	state          *r.State
	targets        [5][25]r.Target
	count          [5]int
}

// Never substitute the last displayed/predicted feet for the arm witness.
func (g *mmoShell) waterPreviewPoseMatches(w mmoFeelWitness) bool {
	if !g.movement.enabled {
		return g.movement.hasPose && g.movement.pose.Generation == w.lease.Generation &&
			g.movement.pose.Revision == w.revision && !g.movement.pose.Moving &&
			g.movement.pose.X == w.actor.X && g.movement.pose.Y == w.actor.Y
	}
	if g.movement.socket == nil {
		return false
	}
	p, ok := g.movement.socket.LatestPose()
	return ok && p.Generation == w.lease.Generation && p.Revision == w.revision &&
		!p.Moving && p.X == w.actor.X && p.Y == w.actor.Y
}

func (g *mmoShell) captureWaterChargePreview(t *client.CadenceTracker, ticket client.CadenceTicket, now time.Time) {
	if ticket.Operation != client.CadenceArm || t.Phase() != client.CadenceArmed {
		return
	}
	w := g.cadence.feel.pending
	q, ok := t.Intent()
	ack, ackOK := t.LastAck()
	if !ok || !ackOK || q.Type != protocol.CommandWater || w.id != q.RequestID || w.kind != q.Type ||
		w.payloadSHA != sha256.Sum256(q.Payload) || w.revision != q.ExpectedRevision ||
		ticket.Lease != w.lease || ack.RequestID != w.id || ack.Phase != protocol.ActionArmed ||
		ack.Generation != w.lease.Generation || ack.Revision != w.revision || ack.ExpiresAt == nil ||
		!g.feelScope(w) || !g.mmoHoverSnapshotValid() || !g.waterPreviewPoseMatches(w) || !w.target.Valid() ||
		g.loaded.Farm.Revision != w.revision || g.preview.s.Level < 0 || g.preview.s.Level > 4 {
		return
	}
	if g.cadence.feel.water.id == w.id {
		return
	}
	s := g.preview.s
	v := mmoWaterChargePreview{id: w.id, start: now, expires: w.requestedAt.Add(ack.ExpiresAt.Sub(ack.ServerTime)), state: s, level: s.Level}
	// Targets sorts ready cells by distance to Player. This single detached
	// value projection uses the same server-lock feet (not camera/aim), just
	// like domain.LockTool. Targets(Pour) only reads state, including Can.
	projected := *s
	projected.Player = w.actor
	for level := 0; level <= v.level; level++ {
		list := projected.Targets(r.Pour, w.target, w.dir, level)
		v.count[level] = copy(v.targets[level][:], list)
	}
	g.cadence.feel.water = v
}

func (g *mmoShell) mmoWaterPreview(now time.Time, held bool) (int, []r.Target, bool) {
	v := &g.cadence.feel.water
	if !held || v.id == "" || g.mmoFarmHoverBlocked() || !g.mmoHoverSnapshotValid() ||
		g.commands.kind != protocol.CommandWater || g.pending != nil || g.commands.busy {
		return 0, nil, false
	}
	w := g.cadence.feel.pending
	t := g.cadenceTracker()
	if w.id != v.id || w.kind != protocol.CommandWater || t == nil ||
		t.Phase() != client.CadenceArmed || !g.feelScope(w) || v.state != g.preview.s ||
		g.loaded.Farm.Revision != w.revision || w.lease != g.cadence.live || !g.waterPreviewPoseMatches(w) ||
		now.Before(v.start) || !now.Before(v.expires) {
		return 0, nil, false
	}
	// Start at receipt rather than guessing transit time. This is a lower
	// estimate only; release timing and final charge stay server-controlled.
	level := min(v.level, int(now.Sub(v.start)/domain.ToolChargeStep))
	return level, v.targets[level][:v.count[level]], true
}

func (g *mmoShell) drawMMOWaterPreview(dst *e.Image, cam riverCamera, targets []r.Target) {
	for _, t := range targets {
		if !t.Cell.Valid() {
			continue
		}
		x, y := t.Col*32-cam.x, t.Row*32-cam.y
		if x < 0 || x+32 > 1280 || y < mmoFarmHUDHeight || y+32 > mmoFarmWorldBottom {
			continue
		}
		cue := riverCueFor(t.Status)
		border(dst, float64(x), float64(y), 32, 32, 2, cue.tint)
		drawRiverTargetMark(dst, float64(x), float64(y), cue)
	}
}

// Farm-only, same last actual Draw pose used by mmoCamera, without copying
// the renderer's large snapshot to substitute a single Player coordinate.
func (g *mmoShell) mmoHoverCamera() riverCamera {
	if cam, ok := g.farmCameraDrawn(); ok {
		return cam
	}
	p, m := g.preview, &g.movement
	pos := p.s.Player
	if m.enabled && m.hasPose {
		pos = m.lastVisual
	}
	return p.cameraPixelsAt(pos)
}

func (g *mmoShell) drawMMOFarmHoverAndWater(dst *e.Image) {
	if g.mmoFarmHoverBlocked() || !g.mmoHoverSnapshotValid() || !g.farmCameraInputReady() || g.ui == nil || !e.IsFocused() {
		return
	}
	cam := g.mmoHoverCamera() // last actual Draw, not reach or server authority
	if _, cells, ok := g.mmoWaterPreview(time.Now(), e.IsMouseButtonPressed(e.MouseButtonLeft)); ok {
		g.drawMMOWaterPreview(dst, cam, cells)
		return
	}
	x, y := e.CursorPosition()
	if q, f, ok := g.mmoCropHoverPlot(cam, x, y); ok {
		g.drawMMOCropHover(dst, cam, q, f)
	}
}
