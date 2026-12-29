package desktop

import (
	"math"

	"cozyfarm.local/golang/internal/actors"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Renderer-only snapshots survive removal of the struck object. Ages are
// simulation ticks, independent of Draw calls, camera motion and saved state.
type fieldEffect struct {
	cell            r.Cell
	tool            r.Tool
	kind            r.Kind
	typeID, leafArt string
	age, life       int
	wet             bool
	survivingTree   bool
	gesture         bool
	gestureCrop     r.Crop
	gestureActor    world.Vec
	gestureDir      r.Cell
}

func (g *riverGame) captureEffects(level int) {
	// Targets already resolves full cells and prioritizes the remaining water.
	for _, q := range g.toolTargets(level) {
		if q.Status != r.Ready {
			continue
		}
		fx := fieldEffect{cell: q.Cell, tool: g.tool, kind: r.Count, life: 16, wet: g.s.Fields[q.ID()].Moist > 0}
		switch g.tool {
		case r.Hoe, r.Pour:
			fx.life = riverContactTicks
		case r.Sow:
			fx.life = 24
		case r.Reap:
			fx.life = 25
		case r.Clear:
			if i := g.s.Index(q.Cell); i >= 0 {
				o := g.s.Objects[i]
				fx.kind, fx.cell, fx.typeID = o.Kind, o.Foot, o.TypeID
				if fx.tree() {
					fx.survivingTree = g.s.TreeStrikesRemaining(o) > 1
					fx.life = 35
					fx.leafArt = o.LeafSprite()
				}
			}
		}
		g.effects = append(g.effects, fx)
	}
}

func (fx fieldEffect) tree() bool {
	return (r.Object{Kind: fx.kind}).IsTree()
}
func (g *riverGame) advanceEffects() {
	live := g.effects[:0]
	for _, fx := range g.effects {
		fx.age++
		if fx.age < fx.life {
			live = append(live, fx)
		}
	}
	g.effects = live
}

func (g *riverGame) cropPose(p r.Cell) (float64, float64) {
	if a := g.swing; !g.mmoPoseOnly && a != nil && a.action == actors.Harvest && p == g.aim && a.tick < 2*poseTicks {
		return 1, .11 * math.Sin(float64(a.tick)*1.4)
	}
	for _, fx := range g.effects {
		if fx.cell != p || fx.tool != r.Sow {
			continue
		}
		if fx.age < 3 {
			return 0, 0
		}
		if fx.age < 15 {
			t := float64(fx.age-3) / 12
			return 1.12 * t * t * (3 - 2*t), 0
		}
		t := float64(fx.age-15) / 9
		return 1 + .12*(1-t)*(1-t), .20 * (1 - t) * math.Sin(2*math.Pi*t)
	}
	return 1, 0
}

func (g *riverGame) drawEffect(fx fieldEffect, ox, oy int) {
	center := fx.cell.Center()
	x, y := int(center.X)-ox, int(center.Y)-oy
	age := fx.age
	fx.drawMMOGesture(g, ox, oy)
	if fx.tool == r.Hoe || fx.tool == r.Pour {
		g.drawSoilContact(fx, x, y)
		return
	}
	if fx.tree() && !fx.survivingTree && age < 9 {
		// Gameplay has removed the tree. Briefly retain its recoiling silhouette.
		dx := [...]int{1, 2, 1, -1, -2, -1, 0, 1, 0}[age]
		g.riverObject(r.Object{Kind: fx.kind, Foot: fx.cell, TypeID: fx.typeID}, ox-dx, oy, float32(9-age)/12)
	}
	if fx.kind == r.Rock && age < 6 {
		d := age + 1
		for _, v := range [][2]int{{0, 1}, {1, 0}, {0, -1}, {-1, 0}} {
			blitRiver(g.view, g.art["glint"], x+d*v[0], y-3+d*v[1], 1)
		}
	}
	count := 5
	if fx.tool == r.Reap {
		count = 3
	}
	if fx.tree() {
		if fx.survivingTree {
			count = 3
		} else {
			count = 8
		}
	}
	for i := 0; i < count; i++ {
		seed := r.Hash(fx.cell.ID()*13 + i)
		dir := float64(2*(i%2) - 1)
		duration := 11 + int(seed%6)
		leaf := fx.tool == r.Reap || fx.kind == r.Weed || fx.tree() && i >= 4
		if leaf {
			duration = fx.life
		}
		if age >= duration {
			continue
		}
		t := float64(age) / float64(duration)
		dx := dir * (1 + t*float64(4+seed%7))
		dy := -4 * t * (1 - t) * float64(3+seed/7%6)
		scale := 1.
		var im *e.Image
		var op e.DrawImageOptions
		switch {
		case leaf:
			key := fx.leafArt
			if key == "" {
				key = "leaf.oak"
			}
			if fx.tool == r.Reap {
				key = "leaf.birch"
			}
			im = g.art[key]
			scale = .8
			height := 8.
			if fx.tree() {
				height = float64(16 + seed%16)
				scale = 1
			}
			if fx.tool == r.Reap {
				dx += dir * 5 * t
			}
			dx += 3 * math.Sin(6*t+float64(i))
			dy -= height * (1 - t)
		case fx.kind == r.Rock:
			im = g.art["chip"]
			scale = .4
		case fx.tree():
			im = g.art["splinter"]
			scale = .7
		default:
			key := "dry"
			if fx.wet {
				key = "wet"
			}
			im = cutRiver(g.art[key], 0, 0, 16, 16)
			scale = float64(3+seed%3) / 16
			shade := [...]float32{.58, 1.45, .65, 1.35, .55}[i]
			op.ColorScale.Scale(shade, shade, shade, 1)
			if fx.tool == r.Sow {
				scale *= .75
				dy *= .85
			}
		}
		op.Filter = e.FilterNearest
		op.GeoM.Translate(-float64(im.Bounds().Dx())/2, -float64(im.Bounds().Dy())/2)
		op.GeoM.Scale(scale, scale)
		op.GeoM.Rotate(dir * (float64(i) + t*3))
		op.GeoM.Translate(float64(x)+math.Round(dx), float64(y)+math.Round(dy))
		op.ColorScale.ScaleAlpha(float32(min(1, 3*(1-t))))
		g.view.DrawImage(im, &op)
	}
}

// ACK pose animation is anticipation only. For a committed Sow/Harvest
// the same authored flight is attached to the receipt visual at its exact
// original target; it never reads the current aim or a predicted position.
func (fx fieldEffect) drawMMOGesture(g *riverGame, ox, oy int) {
	if !fx.gesture {
		return
	}
	a := toolSwing{action: actors.Sow, crop: fx.gestureCrop, tick: fx.age + poseTicks}
	if fx.tool == r.Reap {
		a.action = actors.Harvest
		a.tick = fx.age + 2*poseTicks
		if a.tick >= 6*poseTicks {
			return
		}
	} else if a.tick >= seedLanding {
		return
	}
	x, y := int(fx.gestureActor.X)-ox, int(fx.gestureActor.Y)-oy
	g.cropGestureAt(x, y, ox, oy, &a, fx.cell, fx.gestureDir)
}
