//go:build !js

package desktop

import (
	"crypto/sha256"
	"encoding/json"
	"math"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// One bounded, process-local visual witness for the current cadence action.
// It retains no State pointer, history, payload copy, inventory or reward.
type mmoFeelWitness struct {
	id          string
	requestedAt time.Time
	payloadSHA  [32]byte
	kind        protocol.CommandType
	revision    int64
	owner       mmoCommandOwner
	epoch       uint64
	lease       client.CadenceLease
	target      r.Cell
	actor       world.Vec
	dir         r.Cell
	plot        r.Plot
	hasPlot     bool
	seed        r.Crop
	objectKind  r.Kind
	objectFoot  r.Cell
	objectType  string
	hasObject   bool
	tree        riverTreeFXSnapshot
	surface     r.SurfaceResource
	hasSurface  bool
}

type mmoFeelImpact struct {
	witness   mmoFeelWitness
	revision  int64
	start     time.Time
	fx        fieldEffect
	hasFX     bool
	treeAfter *riverTreeFXSnapshot
	treeOwned bool
}

type mmoCadenceFeel struct {
	pending mmoFeelWitness
	water   mmoWaterChargePreview
	impact  mmoFeelImpact
	scratch [1]fieldEffect
}

func mmoFeelDirection(actor world.Vec, target r.Cell) r.Cell {
	c := target.Center()
	dx, dy := c.X-actor.X, c.Y-actor.Y
	if math.Abs(dx) > math.Abs(dy) && dx != 0 {
		if dx > 0 {
			return r.At(0, 1)
		}
		return r.At(0, -1)
	}
	if dy < 0 {
		return r.At(-1, 0)
	}
	return r.At(1, 0)
}

// Capture only from the existing verified pose and loaded revision, at
// successful BeginWithSurface. Never use mouse/aim or predict a mutation.
func (g *mmoShell) captureCadenceFeel(q protocol.CommandRequest, l client.CadenceLease) {
	g.cadence.feel.pending = mmoFeelWitness{}
	g.cadence.feel.water = mmoWaterChargePreview{}
	if g.preview == nil || g.preview.s == nil || !g.movement.hasPose || g.movement.pose.Revision != q.ExpectedRevision || g.movement.pose.Generation != l.Generation || g.movement.pose.Moving ||
		g.loaded.Farm.Revision != q.ExpectedRevision || g.town.mode != "" || g.indoor.mode != "" || g.preview.s.InTown() || g.preview.s.InInterior() {
		return
	}
	p := g.preview
	var target protocol.TilePayload
	var seed r.Crop
	if q.Type == protocol.CommandSow {
		var sow protocol.SowPayload
		if json.Unmarshal(q.Payload, &sow) != nil {
			return
		}
		target = protocol.TilePayload{Row: sow.Row, Col: sow.Col}
		seed = r.Crop(sow.CropID)
		if !seed.Valid() {
			return
		}
	} else if json.Unmarshal(q.Payload, &target) != nil {
		return
	}
	cell := r.At(target.Row, target.Col)
	if !cell.Valid() {
		return
	}
	switch q.Type {
	case protocol.CommandSow, protocol.CommandHarvest, protocol.CommandHoe, protocol.CommandWater, protocol.CommandClear, protocol.CommandStrikeSurface:
	default:
		return
	}
	actor := world.Vec{X: g.movement.pose.X, Y: g.movement.pose.Y}
	w := mmoFeelWitness{id: q.RequestID, requestedAt: time.Now(), payloadSHA: sha256.Sum256(q.Payload), kind: q.Type, revision: q.ExpectedRevision, owner: g.commandOwner(), epoch: g.sessionEpoch, lease: l, target: cell, actor: actor, dir: mmoFeelDirection(actor, cell), seed: seed}
	w.plot, w.hasPlot = p.s.Fields[cell.ID()]
	if q.Type == protocol.CommandClear {
		if i := p.s.Index(cell); i >= 0 {
			o := p.s.Objects[i]
			w.objectKind, w.objectFoot, w.objectType, w.hasObject = o.Kind, o.Foot, o.TypeID, true
			if o.IsTree() {
				w.tree = p.treeFXSnapshot(o)
			}
		}
	}
	if q.Type == protocol.CommandStrikeSurface {
		w.surface, w.hasSurface = p.s.SurfaceResourceAt(cell)
		if !w.hasSurface {
			return
		}
	}
	g.cadence.feel.pending = w
}

func (g *mmoPlayerController) clearCadenceFeel() { g.cadence.feel = mmoCadenceFeel{} }

func (g *mmoShell) feelScope(w mmoFeelWitness) bool {
	if w.id == "" || g.preview == nil || g.preview.s == nil || g.auth.AccessToken == "" ||
		w.owner != g.commandOwner() || w.epoch != g.sessionEpoch || g.recovery.active ||
		g.town.mode != "" || g.indoor.mode != "" || g.preview.s.InTown() || g.preview.s.InInterior() ||
		g.inputFocusBlocked {
		return false
	}
	live, ok := g.cadenceLive()
	return ok && live == w.lease
}

// Compare the exact original target before/after a validated receipt. A
// multi-cell affected count never licenses particles on guessed neighbors.
func (g *mmoShell) commitCadenceFeel(intent protocol.CommandRequest, receipt *protocol.CommandResponse, revision int64, now time.Time) {
	w := g.cadence.feel.pending
	g.cadence.feel.pending = mmoFeelWitness{} // single consumption, also on fail
	g.cadence.feel.water = mmoWaterChargePreview{}
	if receipt == nil || w.id != intent.RequestID || w.kind != intent.Type || w.revision != intent.ExpectedRevision || w.payloadSHA != sha256.Sum256(intent.Payload) ||
		receipt.Revision != revision || revision != w.revision+1 || g.loaded.Farm.Revision != revision || !g.feelScope(w) {
		return
	}
	p := g.preview
	var res struct {
		Affected int  `json:"affected"`
		ItemID   *int `json:"item_id"`
		Quantity int  `json:"quantity"`
	}
	if json.Unmarshal(receipt.Result, &res) != nil || res.Affected <= 0 {
		return
	}
	post, postOK := p.s.Fields[w.target.ID()]
	v := mmoFeelImpact{witness: w, revision: revision, start: now, fx: fieldEffect{cell: w.target, kind: r.Count, life: 16, wet: w.plot.Moist > 0}}
	switch w.kind {
	case protocol.CommandSow:
		if !postOK || !post.Planted || post.Crop != w.seed || w.plot.Planted {
			return
		}
		v.fx.tool, v.fx.life = r.Sow, 24
		v.fx.gesture, v.fx.gestureCrop = true, w.seed
	case protocol.CommandHarvest:
		if !w.hasPlot || !w.plot.Planted || !w.plot.Crop.Valid() || res.ItemID == nil ||
			*res.ItemID != int(r.ProduceItem(w.plot.Crop)) || res.Quantity <= 0 {
			return
		}
		// Annual plants disappear; orchard grows back. Never guess a
		// different crop from the newly displayed target or reward count.
		if postOK && post.Planted && (post.Crop != w.plot.Crop || !w.plot.Crop.Orchard() || post.Growth >= 1) {
			return
		}
		v.fx.tool, v.fx.life = r.Reap, 25
		v.fx.gesture, v.fx.gestureCrop = true, w.plot.Crop
	case protocol.CommandHoe:
		if !postOK || post.Bare || post.Planted || (w.hasPlot && !w.plot.Bare) {
			return
		}
		v.fx.tool, v.fx.life = r.Hoe, riverContactTicks
	case protocol.CommandWater:
		if !w.hasPlot || !postOK || post.Moist <= w.plot.Moist {
			return
		}
		v.fx.tool, v.fx.life = r.Pour, riverContactTicks
	case protocol.CommandClear:
		v.fx.tool = r.Clear
		if w.hasObject {
			v.fx.kind, v.fx.cell, v.fx.typeID = w.objectKind, w.objectFoot, w.objectType
			if w.tree.valid {
				if i := p.s.Index(w.objectFoot); i >= 0 {
					o := p.s.Objects[i]
					after := p.treeFXSnapshot(o)
					if !after.valid || after.ref != w.tree.ref || after.damage <= w.tree.damage {
						return
					}
					v.treeAfter = &after
					v.fx.survivingTree = true
				}
				v.fx.life, v.fx.leafArt = 35, w.tree.leaf
				v.treeOwned = true
			} else if p.s.Index(w.objectFoot) >= 0 {
				// A still-present/replaced non-tree isn't a proven removal.
				return
			}
		} else if !w.hasPlot || w.plot == post && postOK {
			return
		}
	case protocol.CommandStrikeSurface:
		if !w.hasSurface {
			return
		}
		if node, ok := p.s.SurfaceResourceAt(w.target); ok && (node.ID != w.surface.ID || node.Remaining >= w.surface.Remaining) {
			return
		}
		v.fx.tool, v.fx.kind, v.fx.cell = r.Clear, r.Rock, w.surface.Anchor
	default:
		return
	}
	v.fx.gestureActor, v.fx.gestureDir = w.actor, w.dir
	v.hasFX = true
	// Original planted-tree subsystem owns its effect exclusively. Natural
	// trees keep the old fieldEffect chips and final silhouette.
	if v.treeOwned && w.tree.ref.plantedID != 0 {
		v.hasFX = false
	}
	g.cadence.feel.impact = v
}

// Draw-only install/restore. Age comes from monotonic local time, not Draw
// count or server simulation. No writes to State; no extra e.Image allocation.
func (g *mmoShell) withCadenceFeel(now time.Time, draw func()) {
	v := &g.cadence.feel.impact
	if v.witness.id == "" || now.Before(v.start) || now.Sub(v.start) >= time.Second ||
		g.loaded.Farm.Revision != v.revision || !g.feelScope(v.witness) || g.preview.treeReduced() {
		draw()
		return
	}
	p := g.preview
	age := int(now.Sub(v.start) * 60 / time.Second)
	oldFX, oldTree := p.effects, p.treeFX
	defer func() { p.effects, p.treeFX = oldFX, oldTree }()
	if v.hasFX && age < v.fx.life {
		fx := v.fx
		fx.age = age
		// One reusable detached visual; no append to existing slice.
		g.cadence.feel.scratch[0] = fx
		p.effects = g.cadence.feel.scratch[:1]
	} else {
		p.effects = nil
	}
	p.treeFX = riverTreeFX{}
	if v.treeOwned {
		p.treeFX.impact(p.renderState(), v.witness.tree, v.treeAfter, 1, v.witness.dir.Col < 0, false)
		for i := range p.treeFX.hits[:p.treeFX.n] {
			p.treeFX.hits[i].age = age
		}
		if p.treeFX.n > 0 && age >= p.treeFX.hits[0].life() {
			p.treeFX.settle()
		}
	}
	draw()
}
