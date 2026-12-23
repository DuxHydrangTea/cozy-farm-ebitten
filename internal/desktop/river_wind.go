package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
	"image"
	"math"
	"slices"
)

type windTreeArt struct{ class, leaf string }
type windSilhouette struct {
	top, bottom int
	emit        image.Point
}
type blownLeaf struct {
	rank         uint32
	key          string
	x, y         float64
	depth, age   int
	alpha, angle float64
}
type riverWind struct {
	cfg         *rc.WindSpec
	reg         map[string]windTreeArt
	townKeys    map[string]string
	speciesLeaf map[string]string
	shapes      map[brushShapeID]windSilhouette
	mute        bool
	tick        int
	rain        float64
	leaves      [5]blownLeaf
	n           int
}

func (w *riverWind) init(reg *rc.Registry) {
	*w = riverWind{cfg: reg.Terrain.Wind}
	if w.cfg == nil {
		return
	}
	w.reg = map[string]windTreeArt{}
	w.townKeys = map[string]string{}
	w.speciesLeaf = map[string]string{}
	w.shapes = map[brushShapeID]windSilhouette{}
	for s, cl := range w.cfg.Town {
		w.reg[s] = windTreeArt{class: cl}
	}
	for _, v := range reg.Trees.Types {
		a := windTreeArt{class: "tree"}
		if slices.Contains(w.cfg.Leaves.Allowed, v.LeafSprite) {
			a.leaf = v.LeafSprite
		}
		w.speciesLeaf[v.ID] = a.leaf
		if prior, ok := w.reg[v.Sprite]; ok && prior.class == "tree" && prior.leaf != a.leaf {
			a.leaf = ""
		}
		w.reg[v.Sprite] = a
	}
}

// The attachment point must be an actual opaque canopy texel, not a rectangle corner.
func (w *riverWind) remember(key string, im image.Image, b image.Rectangle) {
	if _, ok := w.reg[key]; !ok {
		return
	}
	top, bottom := b.Max.Y, b.Min.Y-1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := im.At(x, y).RGBA()
			if a >= 0x9000 {
				top = min(top, y)
				bottom = max(bottom, y)
			}
		}
	}
	if bottom < top {
		return
	}
	target := image.Pt(b.Min.X+b.Dx()*2/3, top+(bottom-top)*3/10)
	point := target
	best := math.MaxInt
	for y := top; y <= bottom; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			_, _, _, a := im.At(x, y).RGBA()
			if a < 0xc000 {
				continue
			}
			d := (x-target.X)*(x-target.X) + (y-target.Y)*(y-target.Y)
			if d < best {
				best = d
				point = image.Pt(x, y)
			}
		}
	}
	if best == math.MaxInt {
		point = image.Pt(b.Min.X-1, b.Min.Y-1)
	}
	w.shapes[brushShapeID{key, b}] = windSilhouette{top - b.Min.Y, bottom - b.Min.Y, point.Sub(b.Min)}
}
func (w *riverWind) rememberTown(key string, im image.Image) {
	a, ok := w.reg[key]
	if !ok {
		return
	}
	id := "#town:" + key
	w.townKeys[key] = id
	w.reg[id] = a
	w.remember(id, im, im.Bounds())
}
func (g *riverGame) townWindKey(id string, im *e.Image) string {
	if key, ok := g.wind.townKeys[id]; ok {
		if f, local := g.townFrames[id]; local && f.img == im {
			return key
		}
	}
	return id
}
func (w *riverWind) begin(tick int, rain float64) {
	w.tick = tick
	w.rain = max(0, min(1, rain))
	w.n = 0
}
func (w *riverWind) active() bool { return w != nil && w.cfg != nil && !w.mute && w.cfg.Strength > 0 }

// Shared slow fronts, not an independent oscillation per tile. The secondary
// phase follows the rooted plant, not camera position, window size or Draw count.
var windWave = func() (a [1024]float64) {
	for i := range a {
		a[i] = math.Sin(2 * math.Pi * float64(i) / 1024)
	}
	return
}()

func windSin(phase float64) float64 {
	i := int(math.Floor(phase))
	u := phase - float64(i)
	return windWave[i&1023] + (windWave[(i+1)&1023]-windWave[i&1023])*u
}
func windSeed(x, y int) uint32 { return r.Hash(x/4*313 + y/4*877) }
func (w *riverWind) field(t, x, y int) float64 {
	spatial := float64(x)*.45 + float64(y)*.23
	tt := float64(t)
	local := float64(windSeed(x, y) % 256)
	return (.72*windSin(tt*2.85-spatial) + .18*windSin(tt*5.3-spatial*.7+local) + .10*windSin(tt*1.05-spatial*.3+85)) * (1 + .12*w.rain)
}
func (w *riverWind) strength(p rc.WindBend, x, y int) float64 {
	if !w.active() {
		return 0
	}
	return w.cfg.Strength * p.Tip * w.field(w.tick, x, y)
}
func windPin(s windSilhouette, p rc.WindBend) int {
	return s.bottom - max(1, (s.bottom-s.top)*p.Still/100)
}

// Integer-shifted bands preserve every source pixel and never read neighboring frames.
func bendBands(dst, src *e.Image, x, y, top, pin int, dx float64, alpha float32) {
	if math.Abs(dx) < .5 || pin <= top {
		blitRiver(dst, src, x, y, alpha)
		return
	}
	h := src.Bounds().Dy()
	offset := func(row int) int {
		v := min(1., max(0., float64(pin-row)/float64(pin-top)))
		return int(math.Round(dx * v))
	}
	for row := 0; row < h; {
		n := offset(row)
		end := row + 1
		for end < h && offset(end) == n {
			end++
		}
		blitRiver(dst, cutRiver(src, 0, row, src.Bounds().Dx(), end-row), x+n, y+row, alpha)
		row = end
	}
}
func (w *riverWind) profile(class string) rc.WindBend {
	switch class {
	case "tree":
		return w.cfg.Tree
	case "shrub":
		return w.cfg.Shrub
	case "planter":
		return w.cfg.Planter
	case "flower":
		return w.cfg.Flower
	}
	return w.cfg.Grass
}
func (w *riverWind) drawPlant(dst, src *e.Image, key string, x, y, wx, wy int, alpha float32) bool {
	if !w.active() {
		return false
	}
	s, ok := w.shapes[brushShapeID{key, src.Bounds()}]
	if !ok {
		return false
	}
	p := w.profile(w.reg[key].class)
	dx := w.strength(p, wx+src.Bounds().Dx()/2, wy+s.bottom)
	bendBands(dst, src, x, y, s.top, windPin(s, p), dx, alpha)
	return true
}
func (w *riverWind) leafFor(key string, src *e.Image, wx, wy, ox, oy int) (blownLeaf, bool) {
	return w.leafFrom(key, w.reg[key].leaf, src, wx, wy, ox, oy)
}
func (w *riverWind) farmLeaf(o r.Object) string {
	id := o.TypeID
	if id == "" {
		if v, ok := rc.LegacyTree(r.ObjectSpecFor(o.Kind).ID, o.Foot.Col, o.Foot.Row, r.Hash(o.Foot.ID())); ok {
			id = v.ID
		}
	}
	return w.speciesLeaf[id]
}
func (w *riverWind) leafFrom(key, leaf string, src *e.Image, wx, wy, ox, oy int) (blownLeaf, bool) {
	if !w.active() || w.cfg.Leaves.Max == 0 || src == nil {
		return blownLeaf{}, false
	}
	if leaf == "" {
		return blownLeaf{}, false
	}
	s, ok := w.shapes[brushShapeID{key, src.Bounds()}]
	if !ok {
		return blownLeaf{}, false
	}
	if s.emit.X < 0 {
		return blownLeaf{}, false
	}
	ex, ey := wx+s.emit.X, wy+s.emit.Y
	if ex < ox-52 || ex > ox+692 || ey < oy-65 || ey > oy+365 {
		return blownLeaf{}, false
	}
	l := w.cfg.Leaves
	interval := int(float64(l.Interval) / max(.12, w.cfg.Strength))
	seed := windSeed(wx+7, wy+11)
	clock := w.tick + int(seed%uint32(interval))
	age := clock % interval
	if age < 0 || age >= l.Life {
		return blownLeaf{}, false
	}
	cycle := clock / interval
	h := r.Hash(int(seed%17000000) + cycle*211)
	u := float64(age) / float64(l.Life)
	gust := w.field(w.tick-age, ex, ey)
	dx := gust * (14 + float64(h%12)) * u
	sway := 3 * windSin(u*1080+float64(h%512)) * math.Sin(u*math.Pi)
	x := float64(ex) + dx + sway
	y := float64(ey) + u*float64(min(40, max(15, s.bottom-s.emit.Y+3))) + 1.5*math.Sin(3*math.Pi*u)
	if x < float64(ox-8) || x > float64(ox+648) || y < float64(oy-8) || y > float64(oy+368) {
		return blownLeaf{}, false
	}
	alpha := min(1., u/.1, (1-u)/.26) * min(1., w.cfg.Strength*1.35)
	return blownLeaf{h, leaf, x, y, wy + s.bottom + 1 + int(4*u), age, alpha, .35*windSin(u*1150+float64(h%320)) + .45*gust*u}, true
}
func (w *riverWind) offer(a blownLeaf) {
	n := w.cfg.Leaves.Max
	if w.n < n {
		w.leaves[w.n] = a
		w.n++
		return
	}
	high := 0
	for i := 1; i < w.n; i++ {
		if w.leaves[i].rank > w.leaves[high].rank {
			high = i
		}
	}
	if a.rank < w.leaves[high].rank {
		w.leaves[high] = a
	}
}
func (g *riverGame) drawWindLeaf(dst *e.Image, a blownLeaf, ox, oy int) {
	im := g.art[a.key]
	if im == nil || a.alpha <= 0 {
		return
	}
	var op e.DrawImageOptions
	op.Filter = e.FilterNearest
	op.GeoM.Translate(-float64(im.Bounds().Dx())/2, -float64(im.Bounds().Dy())/2)
	op.GeoM.Rotate(a.angle)
	op.GeoM.Translate(math.Round(a.x)-float64(ox), math.Round(a.y)-float64(oy))
	op.ColorScale.ScaleAlpha(float32(a.alpha))
	dst.DrawImage(im, &op)
}
