package desktop

import (
	"fmt"
	"math"

	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// Rendering and interaction use the same animated position instead of the
// route's previous cell. At a doorway the building keeps E.
func (g *riverGame) riverVisitorAnimation() (r.VisitorPose, bool) {
	active, second := g.realtimeVisualSecond()
	return g.riverVisitorAnimationWithClock(active, second)
}

// Both interaction and draw use the same snapshot, and Reduced Motion
// simplifies the authored sprite column without changing physical position.
func (g *riverGame) riverVisitorAnimationWithClock(realtime bool, second float64) (r.VisitorPose, bool) {
	if g.s == nil || len(g.route) == 0 {
		return r.VisitorPose{}, false
	}
	var p r.VisitorPose
	if realtime {
		p = g.s.VisitorAnimationRealtime(g.route, second)
	} else {
		p = g.s.VisitorAnimation(g.route, float64(g.frame%120)/120)
	}
	if g.ui != nil && g.ui.reduced {
		p.Column = 0
		if p.Walking {
			p.Column = 2 // steady ground-contact pose; position stays exact
		}
	}
	return p, true
}

func (g *riverGame) riverVisitorPose() (pos world.Vec, facing string, walking, present bool) {
	p, present := g.riverVisitorAnimation()
	return p.Position, p.Facing, p.Walking, present
}

func (g *riverGame) aimedRiverVisitor() bool {
	if !g.aim.Valid() {
		return false
	}
	pos, _, _, present := g.riverVisitorPose()
	if !present || r.Locate(pos) != g.aim || world.Dist2(pos, g.s.Player) > 24*24 {
		return false
	}
	if i, _ := g.farmBinAt(g.aim); i >= 0 || r.Land(g.aim) == r.Water {
		return false
	}
	for _, cell := range [...]r.Cell{g.aim, g.aim.Add(-1, 0)} {
		if i := g.s.Index(cell); i >= 0 {
			o := g.s.Objects[i]
			if o.Kind.Interactive() && (o.Door() == g.aim || o.Covers(g.aim)) &&
				world.Dist2(o.Door().Center(), g.s.Player) <= 25*25 {
				return false
			}
		}
	}
	return true
}

func riverTipBearing(from, to world.Vec) string {
	d := to.Sub(from)
	n := math.Hypot(d.X, d.Y) / r.Tile
	if n < 1 {
		return "ngay đây"
	}
	ax, ay := math.Abs(d.X), math.Abs(d.Y)
	h, v := "tây", "bắc"
	if d.X > 0 {
		h = "đông"
	}
	if d.Y > 0 {
		v = "nam"
	}
	name := h + " " + v
	switch {
	case ax > 2*ay:
		name = h
	case ay > 2*ax:
		name = v
	}
	return fmt.Sprintf("phía %s (~%d ô)", name, int(math.Round(n)))
}

func (g *riverGame) riverVisitorTip() string {
	s := g.s
	bearing := func(to world.Vec) string { return riverTipBearing(s.Player, to) }
	if n := s.ShipmentValue(); n > 0 {
		return fmt.Sprintf("Giỏ có %d xu dự kiến. Hàng chốt lúc 06:00; còn có thể rút trước đó.", n)
	}
	if s.Can <= max(3, s.Capacity()/4) && len(s.Objects) > 2 {
		return fmt.Sprintf("Bình sắp cạn. Giếng ở %s; đến cạnh giếng rồi bấm E.", bearing(s.Objects[2].Door().Center()))
	}
	near := -1
	dist := math.Inf(1)
	for i, o := range s.Objects {
		if !o.Kind.Pen() {
			continue
		}
		n, legacy := farmGoods(o)
		if n+legacy == 0 {
			continue
		}
		if d := world.Dist2(o.Door().Center(), s.Player); d < dist {
			dist, near = d, i
		}
	}
	if near >= 0 {
		o := s.Objects[near]
		return fmt.Sprintf("%s ở %s có hàng. Bấm E ở cửa để thu.", r.Catalog[o.Kind].Name, bearing(o.Door().Center()))
	}
	ripe, best := 0, -1
	dist = math.Inf(1)
	for id, p := range s.Fields {
		if !p.Planted || p.Growth < 1 {
			continue
		}
		ripe++
		d := world.Dist2(r.From(id).Center(), s.Player)
		if d < dist || (d == dist && id < best) {
			dist, best = d, id
		}
	}
	if best >= 0 {
		return fmt.Sprintf("%d cây đã chín. Gần nhất ở %s; dùng Thu hoạch (4).", ripe, bearing(r.From(best).Center()))
	}
	if s.LocalOrder().Available {
		return "Có đơn tự chọn trong Nông vụ → Đơn khách. Không có hạn giao."
	}
	if len(s.Objects) > 0 {
		if g.riverRealClockActive() {
			return fmt.Sprintf("Nhà ở %s. %s ở cửa để nghỉ, không tua giờ; %s xem bản đồ.", bearing(s.Objects[0].Door().Center()), g.riverHint("E", "X"), g.riverHint("F4", "LT"))
		}
		return fmt.Sprintf("Nhà ở %s. Bấm E ở cửa để ngủ tới 06:00, hoặc F4 xem bản đồ.", bearing(s.Objects[0].Door().Center()))
	}
	return "Bấm F4 xem vị trí nhà, giếng và chuồng trên bản đồ."
}
