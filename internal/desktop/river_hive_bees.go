package desktop

import (
	"cmp"
	"math"
	"slices"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

const (
	riverHiveBeeCap  = 140
	hiveBeeChunk     = 8
	hiveBeeChunkCols = (r.Cols + hiveBeeChunk - 1) / hiveBeeChunk
	hiveBeeChunkRows = (r.Rows + hiveBeeChunk - 1) / hiveBeeChunk
	hiveBeeRefresh   = 30
	hiveBeeRadius    = 12 * r.Tile
)

// Only committed hives belong in this adapter. All positions are native world
// pixels, and the provided count is the projected level's cosmetic 3/5/7.
type riverHiveBeeSource struct {
	id           uint64
	anchor, door world.Vec
	count        int
}

type riverHiveBeePose struct {
	x, y              float64
	depth, row, frame int
	west              bool
}

type hiveBeeSlot struct {
	hive                          uint64
	index                         int
	home, anchor, dest, from, pos world.Vec
	target                        int // -1: no planted destination
	seed                          uint64
	serial                        uint64
	phase, age, duration          int // rest=0 outbound=1 hover=2 return=3
	carry, west                   bool
}

type riverHiveBees struct {
	owner             *r.State
	tick, indexedTick int
	indexed, reduced  bool
	mmoProjection     bool // accept only the readonly render copy of the current MMO snapshot
	chunks            [hiveBeeChunkCols * hiveBeeChunkRows][]int
	sources           []riverHiveBeeSource
	bees, spare       [riverHiveBeeCap]hiveBeeSlot
	n                 int
}

// Discard snapshots, keeping reusable allocations for the next farm.
func (b *riverHiveBees) settle() {
	b.owner = nil
	b.n = 0
	b.indexed = false
	b.mmoProjection = false
}

func hiveBeeHash(x uint64) uint64 {
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	return x ^ (x >> 31)
}

func hiveBeePlot(fields map[int]r.Plot, id int) bool {
	if id < 0 || id >= r.Size {
		return false
	}
	p, ok := fields[id]
	return ok && p.Planted && !p.Bare && p.Crop.Valid()
}

func (b *riverHiveBees) reindex(fields map[int]r.Plot, tick int) {
	for i := range b.chunks {
		b.chunks[i] = b.chunks[i][:0]
	}
	for id, p := range fields {
		if id < 0 || id >= r.Size || !p.Planted || p.Bare || !p.Crop.Valid() {
			continue
		}
		c := r.From(id)
		i := c.Row/hiveBeeChunk*hiveBeeChunkCols + c.Col/hiveBeeChunk
		b.chunks[i] = append(b.chunks[i], id)
	}
	// Map order must not change which actual plot a given bee chooses.
	for i := range b.chunks {
		slices.Sort(b.chunks[i])
	}
	b.indexed, b.indexedTick = true, tick
}

func hiveBeeFinite(v world.Vec) bool {
	return !math.IsNaN(v.X) && !math.IsNaN(v.Y) && !math.IsInf(v.X, 0) && !math.IsInf(v.Y, 0)
}

func hiveBeeNear(home, v world.Vec) bool {
	dx, dy := home.X-v.X, home.Y-v.Y
	return dx*dx+dy*dy <= hiveBeeRadius*hiveBeeRadius
}

func (b *riverHiveBees) choose(slot *hiveBeeSlot, fields map[int]r.Plot) {
	seed := hiveBeeHash(slot.seed + slot.serial*0x9e3779b97f4a7c15)
	cell := r.Locate(slot.anchor)
	if cell.Valid() && b.indexed {
		cx, cy := cell.Col/hiveBeeChunk, cell.Row/hiveBeeChunk
		// Iterate only bounded nearby chunks, never every farm plot per bee.
		for j := 0; j < 25; j++ {
			k := (int(seed%25) + j) % 25
			x, y := cx+k%5-2, cy+k/5-2
			if x < 0 || x >= hiveBeeChunkCols || y < 0 || y >= hiveBeeChunkRows {
				continue
			}
			list := b.chunks[y*hiveBeeChunkCols+x]
			if len(list) == 0 {
				continue
			}
			for n := 0; n < min(4, len(list)); n++ {
				id := list[(int(hiveBeeHash(seed+uint64(j))%uint64(len(list)))+n)%len(list)]
				if !hiveBeePlot(fields, id) {
					continue
				}
				center := r.From(id).Center()
				if !hiveBeeNear(slot.anchor, center) {
					continue
				}
				slot.target = id
				slot.dest = world.Vec{X: center.X + float64(int(seed%7)-3), Y: center.Y - 8}
				return
			}
		}
	}
	// Even with no planted plot the bee lazily explores near its own hive.
	slot.target = -1
	angle := 2 * math.Pi * float64(seed%256) / 256
	dist := float64(12 + seed%15)
	slot.dest = world.Vec{
		X: max(4, min(float64(r.Cols*r.Tile-4), slot.home.X+dist*math.Cos(angle))),
		Y: max(4, min(float64(r.Rows*r.Tile-4), slot.home.Y+dist*math.Sin(angle))),
	}
}

func hiveBeeLerp(a, b world.Vec, t float64) world.Vec {
	t = max(0, min(1, t))
	t = t * t * (3 - 2*t)
	return world.Vec{X: a.X + (b.X-a.X)*t, Y: a.Y + (b.Y-a.Y)*t}
}

func hiveBeeFlight(a, b world.Vec) int {
	return max(24, int(math.Ceil(math.Hypot(a.X-b.X, a.Y-b.Y)/1.8)))
}

func hiveBeeNew(h riverHiveBeeSource, i int) hiveBeeSlot {
	seed := hiveBeeHash(h.id ^ uint64(i+1)*0x9e3779b97f4a7c15)
	home := world.Vec{X: h.door.X + float64((i%4)*3-4), Y: h.door.Y - 10 + float64((i/4)*3)}
	return hiveBeeSlot{hive: h.id, index: i, home: home, anchor: h.anchor, pos: home, from: home, target: -1, seed: seed, duration: int(seed%35) + 1, west: seed&1 != 0}
}

func (b *riverHiveBees) advance(slot *hiveBeeSlot, fields map[int]r.Plot) {
	if slot.target >= 0 && !hiveBeePlot(fields, slot.target) {
		// A harvested/cleared crop is no longer a valid destination, even
		// between cache rebuilds. Return from the current pose, never jump.
		slot.target = -1
		slot.carry = false
		if slot.phase == 1 || slot.phase == 2 {
			slot.from = slot.pos
			slot.phase = 3
			slot.age = 0
			slot.duration = hiveBeeFlight(slot.pos, slot.home)
		}
	}
	before := slot.pos
	slot.age++
	u := min(1, float64(slot.age)/float64(max(1, slot.duration)))
	switch slot.phase {
	case 0:
		if u >= 1 {
			b.choose(slot, fields)
			slot.phase = 1
			slot.age = 0
			slot.from = slot.home
			slot.duration = hiveBeeFlight(slot.home, slot.dest)
		}
	case 1:
		slot.pos = hiveBeeLerp(slot.from, slot.dest, u)
		if u >= 1 {
			slot.phase = 2
			slot.age = 0
			slot.duration = 24 + int(slot.seed%17)
		}
	case 2:
		a := math.Sin(math.Pi * u)
		angle := 2*math.Pi*u + float64(slot.seed%64)/10
		slot.pos = world.Vec{X: slot.dest.X + 4*math.Cos(angle)*a, Y: slot.dest.Y + 2*math.Sin(angle)*a}
		if u >= 1 {
			slot.pos = slot.dest
			slot.phase = 3
			slot.age = 0
			slot.from = slot.dest
			slot.duration = hiveBeeFlight(slot.dest, slot.home)
			slot.carry = slot.target >= 0 && hiveBeePlot(fields, slot.target)
		}
	case 3:
		slot.pos = hiveBeeLerp(slot.from, slot.home, u)
		if u >= 1 {
			slot.pos = slot.home
			slot.phase = 0
			slot.age = 0
			slot.serial++
			slot.target = -1
			slot.carry = false
			slot.duration = 8 + int(hiveBeeHash(slot.seed+slot.serial)%17)
		}
	}
	if math.Abs(slot.pos.X-before.X) > .01 {
		slot.west = slot.pos.X < before.X
	}
}

func hiveBeeBefore(a hiveBeeSlot, h uint64, i int) bool {
	return a.hive < h || a.hive == h && a.index < i
}

// Called once per active world update, not from Draw. Owner identity is a
// transient guard; all fields/positions remain strictly read-only.
func (b *riverHiveBees) update(owner *r.State, tick int, sources []riverHiveBeeSource, reduced bool) {
	var focus world.Vec
	if owner != nil {
		focus = owner.Player
	}
	b.updateAt(owner, tick, sources, reduced, focus)
}

// Only the placement of the bounded cosmetic draw budget depends on focus.
// Online can use the latest accepted player pose without editing State.Player.
func (b *riverHiveBees) updateAt(owner *r.State, tick int, sources []riverHiveBeeSource, reduced bool, focus world.Vec) {
	if owner == nil || owner.InTown() || owner.InInterior() {
		b.settle()
		return
	}
	if b.owner != owner || tick < b.tick || reduced != b.reduced {
		b.settle()
		b.owner = owner
		b.tick = tick - 1
		b.reduced = reduced
	}
	if tick == b.tick {
		return
	}
	b.tick = tick
	b.sources = append(b.sources[:0], sources...)
	slices.SortFunc(b.sources, func(a, z riverHiveBeeSource) int { return cmp.Compare(a.id, z.id) })
	valid, total := b.sources[:0], 0
	var previous uint64
	for _, h := range b.sources {
		if h.id == 0 || h.id == previous || (h.count != 3 && h.count != 5 && h.count != 7) || !hiveBeeFinite(h.anchor) || !hiveBeeFinite(h.door) {
			continue
		}
		previous = h.id
		valid = append(valid, h)
		total += h.count
	}
	b.sources = valid
	if total > riverHiveBeeCap {
		// Keep all bees of an admitted nearby hive rather than spending
		// the entire budget on old IDs far from the player.
		player := focus
		distance := func(h riverHiveBeeSource) float64 {
			dx, dy := h.anchor.X-player.X, h.anchor.Y-player.Y
			return dx*dx + dy*dy
		}
		slices.SortFunc(b.sources, func(a, z riverHiveBeeSource) int {
			if c := cmp.Compare(distance(a), distance(z)); c != 0 {
				return c
			}
			return cmp.Compare(a.id, z.id)
		})
		admit, remaining := b.sources[:0], riverHiveBeeCap
		for _, h := range b.sources {
			if h.count <= remaining {
				admit = append(admit, h)
				remaining -= h.count
			}
			if remaining < 3 {
				break
			}
		}
		b.sources = admit
		// The previous-frame slots are ID sorted for the linear merge.
		slices.SortFunc(b.sources, func(a, z riverHiveBeeSource) int { return cmp.Compare(a.id, z.id) })
	}
	if len(b.sources) == 0 {
		b.n = 0
		b.indexed = false
		return
	}
	if !reduced && (!b.indexed || (!b.mmoProjection && tick-b.indexedTick >= hiveBeeRefresh)) {
		b.reindex(owner.Fields, tick)
	}
	old, n := 0, 0
	for _, h := range b.sources {
		for i := 0; i < h.count; i++ {
			for old < b.n && hiveBeeBefore(b.bees[old], h.id, i) {
				old++
			}
			slot := hiveBeeNew(h, i)
			if old < b.n && b.bees[old].hive == h.id && b.bees[old].index == i && b.bees[old].home == slot.home && b.bees[old].anchor == h.anchor {
				slot = b.bees[old]
				old++
			}
			if !reduced {
				b.advance(&slot, owner.Fields)
			}
			b.spare[n] = slot
			n++
		}
		if n == riverHiveBeeCap {
			break
		}
	}
	b.bees, b.spare = b.spare, b.bees
	b.n = n
}

// Read-only iteration helper. Camera culling includes a full tile of padding;
// depth follows native flight position so trees/objects keep their old sort.
func (b *riverHiveBees) visit(owner *r.State, ox, oy, w, h int, reduced, export bool, fn func(riverHiveBeePose)) {
	if export || owner == nil || fn == nil || w <= 0 || h <= 0 {
		return
	}
	if b.owner != owner && !b.sameMMOProjection(owner) {
		return
	}
	for _, slot := range b.bees[:b.n] {
		pos := slot.pos
		row := 0
		frame := (max(0, b.tick)/5 + int(slot.seed%4)) % 4
		if slot.carry {
			row = 1
		}
		if reduced {
			pos = slot.home
			row = 0
			frame = 0
		}
		if pos.X < float64(ox-16) || pos.X > float64(ox+w+16) || pos.Y < float64(oy-16) || pos.Y > float64(oy+h+16) {
			continue
		}
		fn(riverHiveBeePose{x: pos.X, y: pos.Y, depth: int(math.Round(pos.Y)) + 8, row: row, frame: frame, west: slot.west})
	}
}

// MMO movement borrows a shallow copy of the exact accepted State for
// camera rendering. Its Player differs but the cursor and object slice are
// shared. Never serve stale bee slots to another snapshot or town/room.
func (b *riverHiveBees) sameMMOProjection(owner *r.State) bool {
	return b.mmoProjection && b.owner != nil && owner != nil && !owner.InTown() && !owner.InInterior() &&
		owner.Realtime != nil && owner.Realtime == b.owner.Realtime &&
		len(owner.Objects) > 0 && len(owner.Objects) == len(b.owner.Objects) &&
		&owner.Objects[0] == &b.owner.Objects[0]
}

type riverHiveBeeAtlas struct{ frames [2][4]*e.Image }

func (a *riverHiveBeeAtlas) bind(sheet *e.Image) bool {
	*a = riverHiveBeeAtlas{}
	if sheet == nil || sheet.Bounds().Dx() != 64 || sheet.Bounds().Dy() != 32 {
		return false
	}
	for row := 0; row < 2; row++ {
		for f := 0; f < 4; f++ {
			a.frames[row][f] = cutRiver(sheet, f*16, row*16, 16, 16)
		}
	}
	return true
}
func (a *riverHiveBeeAtlas) draw(dst *e.Image, p riverHiveBeePose, ox, oy int) {
	if dst == nil || p.row < 0 || p.row >= 2 || p.frame < 0 || p.frame >= 4 {
		return
	}
	im := a.frames[p.row][p.frame]
	if im == nil {
		return
	}
	var op e.DrawImageOptions
	op.Filter = e.FilterNearest
	op.GeoM.Translate(-8, -8)
	if p.west {
		op.GeoM.Scale(-1, 1)
	}
	op.GeoM.Translate(math.Round(p.x)-float64(ox), math.Round(p.y)-float64(oy))
	dst.DrawImage(im, &op)
}

// Runtime adapter: derive sources from committed farm objects only.
// Draw and JPEG never advance these transient clocks.
func (g *riverGame) settleHiveBeeState(focused bool) {
	if !focused || g.s == nil || g.s.InTown() || g.s.InInterior() || g.hiveBees.owner != nil && g.hiveBees.owner != g.s {
		g.hiveBees.settle()
	}
}
func (g *riverGame) updateHiveBeeState() {
	if g.s == nil || g.s.InTown() || g.s.InInterior() {
		g.hiveBees.settle()
		return
	}
	g.collectRiverHiveBeeSources()
	g.hiveBees.update(g.s, g.frame, g.hiveBeeSources, g.treeReduced())
}

func (g *riverGame) collectRiverHiveBeeSources() {
	g.hiveBeeSources = g.hiveBeeSources[:0]
	if g.s.Hives != nil {
		for _, o := range g.s.Objects {
			if o.Kind != r.Hive || o.Hive == nil {
				continue
			}
			g.hiveBeeSources = append(g.hiveBeeSources, riverHiveBeeSource{id: o.Hive.ID, anchor: o.Anchor(), door: o.Door().Center(), count: r.HiveBees(o.Hive.Level)})
		}
	}
}

// The second nest cell indicates honey ready, not just a filled capacity.
// Unplaced preview ghosts have no Hive payload and use the empty sprite.
func riverHiveSpriteKey(o r.Object) string {
	if o.Kind == r.Hive && o.Hive != nil && o.Hive.Honey > 0 {
		return "hive.full"
	}
	return "hive"
}
