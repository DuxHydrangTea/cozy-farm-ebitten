package desktop

import (
	"math"

	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	riverTreeFXRecoilTicks   = 12
	riverTreeFXSurvivorTicks = 20
	riverTreeFXFallenTicks   = 35
	riverTreeFXFadeTicks     = 9
	riverTreeFXMaxHits       = 4
)

// A planted ID alone would let a moved tree replay a strike at its new
// location. A natural tree has no ID, so retain its entire old spatial ref.
type riverTreeFXRef struct {
	plantedID      uint64
	foot           r.Cell
	kind           r.Kind
	subRow, subCol int
	typeID         string
}

type riverTreeFXSnapshot struct {
	ref          riverTreeFXRef
	art, leaf    string
	x, y, depth  int // sprite origin and sort depth, in native world pixels
	top, pin     int // source-relative rows; everything at/below pin stays fixed
	rootX, rootY int
	damage       int
	valid        bool
}

// The caller resolves the visual while the actual object still exists.
// Rendering a final hit can therefore keep the young/mid sprite, offset and
// depth even though the domain has already removed the object.
func riverTreeFXSnapshotFor(o r.Object, plantedID uint64, artKey, leafKey string, x, y, depth, top, pin int) riverTreeFXSnapshot {
	v := o.Anchor()
	if leafKey == "" && o.IsTree() {
		leafKey = o.LeafSprite()
	}
	return riverTreeFXSnapshot{
		ref:    riverTreeFXRef{plantedID, o.Foot, o.Kind, o.SubRow, o.SubCol, o.TypeID},
		art:    artKey,
		leaf:   leafKey,
		x:      x,
		y:      y,
		depth:  depth,
		top:    top,
		pin:    pin,
		rootX:  int(v.X),
		rootY:  int(v.Y),
		damage: o.ChopDamage,
		valid:  o.IsTree() && o.Foot.Valid() && artKey != "",
	}
}

type riverTreeFXHit struct {
	before      riverTreeFXSnapshot
	damage, age int
	sign        int
	fallen      bool
}

func (hit riverTreeFXHit) sameImpact(other riverTreeFXHit) bool {
	return hit.before.ref == other.before.ref && hit.before.damage == other.before.damage &&
		hit.before.art == other.before.art && hit.before.x == other.before.x && hit.before.y == other.before.y &&
		hit.damage == other.damage && hit.fallen == other.fallen
}

func (hit riverTreeFXHit) life() int {
	if hit.fallen {
		return riverTreeFXFallenTicks
	}
	return riverTreeFXSurvivorTicks
}

// This belongs to riverGame, not the save or the authoritative tree state.
// Only accepted tool impacts enqueue and only active gameplay ticks age it.
type riverTreeFX struct {
	owner *r.State
	hits  [riverTreeFXMaxHits]riverTreeFXHit
	n     int
}

func (f *riverTreeFX) settle() { *f = riverTreeFX{} }

func (f *riverTreeFX) active(owner *r.State) bool {
	return owner != nil && f.owner == owner && !owner.InTown() && !owner.InInterior()
}

func (f *riverTreeFX) advance(owner *r.State) {
	if !f.active(owner) {
		f.settle()
		return
	}
	n := 0
	for _, hit := range f.hits[:f.n] {
		hit.age++
		if hit.age < hit.life() {
			f.hits[n] = hit
			n++
		}
	}
	clear(f.hits[n:f.n])
	f.n = n
	if n == 0 {
		f.settle()
	}
}

// impact returns true when this subsystem owns the accepted hit, including
// when Reduced Motion intentionally renders no transient. The caller passes
// after=nil only when a post-Use lookup proves that the exact tree was removed;
// a non-tree replacement is not evidence of removal. A rejected hit does not
// replace or age any previously accepted effect.
func (f *riverTreeFX) impact(owner *r.State, before riverTreeFXSnapshot, after *riverTreeFXSnapshot, useResult int, west, reduced bool) bool {
	if owner == nil || owner.InTown() || owner.InInterior() || useResult <= 0 || !before.valid {
		return false
	}
	hit := riverTreeFXHit{before: before, sign: 1, fallen: after == nil}
	if after != nil {
		if !after.valid || before.ref != after.ref || after.damage <= before.damage {
			return false
		}
		hit.damage = after.damage
	}
	if reduced {
		f.settle()
		return true
	}
	if hit.fallen && before.ref.plantedID == 0 {
		// The original natural-tree fieldEffect already owns the whole final
		// burst and its nine-tick fade. Never add a second burst.
		return true
	}
	if west {
		hit.sign = -1
	}
	if f.owner != owner {
		f.settle()
		f.owner = owner
	}
	// Rendering/projecting the same observed result twice must not restart
	// a shake or add another burst. The caller still proves a real mutation.
	for _, prior := range f.hits[:f.n] {
		if prior.sameImpact(hit) {
			return false
		}
	}
	if f.n == len(f.hits) {
		copy(f.hits[:], f.hits[1:])
		f.n--
	}
	f.hits[f.n] = hit
	f.n++
	return true
}

var riverTreeFXRecoil = [riverTreeFXRecoilTicks]int{2, 3, 2, 1, -1, -2, -2, -1, 1, 1, 0, 0}

func (f *riverTreeFX) tip(owner *r.State, live riverTreeFXSnapshot, reduced, export bool) int {
	if reduced || export || !live.valid || !f.active(owner) {
		return 0
	}
	for i := f.n - 1; i >= 0; i-- {
		hit := f.hits[i]
		if hit.fallen || hit.before.ref != live.ref || hit.damage != live.damage ||
			hit.before.art != live.art || hit.before.x != live.x || hit.before.y != live.y {
			continue
		}
		if hit.age < riverTreeFXRecoilTicks {
			return hit.sign * riverTreeFXRecoil[hit.age]
		}
		return 0
	}
	return 0
}

// Suppress only the duplicate legacy snapshot for this just-accepted axe hit.
// Other field effects and older entries continue aging as before.
func riverTreeFXDropCaptured(effects []fieldEffect, from int, before riverTreeFXSnapshot) []fieldEffect {
	if !before.valid || before.ref.plantedID == 0 {
		return effects
	}
	from = max(0, min(from, len(effects)))
	dst := effects[:from]
	for _, fx := range effects[from:] {
		if fx.tool == r.Clear && fx.tree() && fx.cell == before.ref.foot {
			continue
		}
		dst = append(dst, fx)
	}
	clear(effects[len(dst):])
	return dst
}

// The caller's ordinary world compositor can blend the returned tip with wind
// via the same integer bands; this fallback also works when wind is disabled.
func riverTreeFXDrawBands(dst, src *e.Image, x, y, top, pin int, dx float64, alpha float32) {
	if src == nil {
		return
	}
	h := src.Bounds().Dy()
	// Even malformed visual metadata must not move the root or sample outside
	// the sprite. Fall back to an unshifted draw rather than translate it.
	if top < 0 || pin <= top || pin >= h {
		blitRiver(dst, src, x, y, alpha)
		return
	}
	bendBands(dst, src, x, y, top, pin, dx, alpha)
}

type riverTreeFXParticle struct {
	key                string
	x, y, angle, scale float64
	alpha              float32
}

func riverTreeFXParticles(hit riverTreeFXHit, visit func(riverTreeFXParticle)) {
	first, n, chips := 0, 4, 3 // partial chop: three splinters and one species leaf
	if hit.before.ref.plantedID == 0 {
		first = chips // natural trees already draw the same three old splinters
	}
	if hit.fallen {
		n, chips = 8, 4 // preserve the established final-hit burst
	}
	for i := first; i < n; i++ {
		// A cell-seeded local pattern, never game/weather randomness.
		seed := r.Hash(hit.before.ref.foot.ID()*13 + i)
		dir := float64(2*(i%2) - 1)
		life := 11 + int(seed%6)
		leaf := i >= chips
		if leaf {
			life = hit.life()
		}
		if hit.age >= life {
			continue
		}
		t := float64(hit.age) / float64(life)
		dx := dir * (1 + t*float64(4+seed%7))
		dy := -4 * t * (1 - t) * float64(3+seed/7%6)
		key, scale := "splinter", .7
		if leaf {
			key, scale = hit.before.leaf, 1
			dx += 3 * math.Sin(6*t+float64(i))
			// Keep small/mid-stage leaves visibly attached to their own canopy;
			// mature or natural leaves still use the old 16–31px height.
			crown := max(4, hit.before.rootY-(hit.before.y+hit.before.top))
			height := min(float64(crown), float64(16+seed%16))
			dy -= height * (1 - t)
		}
		visit(riverTreeFXParticle{
			key:   key,
			x:     float64(hit.before.rootX) + math.Round(dx),
			y:     float64(hit.before.rootY) + math.Round(dy),
			angle: dir * (float64(i) + t*3),
			scale: scale,
			alpha: float32(min(1, 3*(1-t))),
		})
	}
}

var riverTreeFXFinalRecoil = [riverTreeFXFadeTicks]int{1, 2, 1, -1, -2, -1, 0, 1, 0}

func (f *riverTreeFX) queue(owner *r.State, dst *e.Image, art map[string]*e.Image, ox, oy int, reduced, export bool, add func(int, func())) {
	f.queueOn(owner, func() *e.Image { return dst }, art, ox, oy, reduced, export, add)
}

func (f *riverTreeFX) queueOn(owner *r.State, target func() *e.Image, art map[string]*e.Image, ox, oy int, reduced, export bool, add func(int, func())) {
	if target == nil || add == nil || reduced || export || !f.active(owner) {
		return
	}
	dst := target()
	if dst == nil {
		return
	}
	width, height := dst.Bounds().Dx(), dst.Bounds().Dy()
	for _, hit := range f.hits[:f.n] {
		b := hit.before
		if b.rootX < ox-100 || b.rootX > ox+width+100 || b.rootY < oy-20 || b.rootY > oy+height+210 {
			continue
		}
		if hit.fallen && hit.age < riverTreeFXFadeTicks && art[b.art] != nil {
			add(b.depth, func() {
				dx := float64(hit.sign * riverTreeFXFinalRecoil[hit.age])
				riverTreeFXDrawBands(target(), art[b.art], b.x-ox, b.y-oy, b.top, b.pin, dx, float32(riverTreeFXFadeTicks-hit.age)/12)
			})
		}
		add(b.depth+r.Tile/2, func() {
			riverTreeFXParticles(hit, func(p riverTreeFXParticle) {
				im := art[p.key]
				if im == nil {
					return
				}
				var op e.DrawImageOptions
				op.Filter = e.FilterNearest
				op.GeoM.Translate(-float64(im.Bounds().Dx())/2, -float64(im.Bounds().Dy())/2)
				op.GeoM.Scale(p.scale, p.scale)
				op.GeoM.Rotate(p.angle)
				op.GeoM.Translate(p.x-float64(ox), p.y-float64(oy))
				op.ColorScale.ScaleAlpha(p.alpha)
				target().DrawImage(im, &op)
			})
		})
	}
}
