// Package world contains source-backed, renderer-independent map coordinates.
// The reference is the owner's R25 working geometry: config.odin, world.odin,
// collision.odin, farm_plot_grid.odin, farm_field_terrain.odin and player_camera.odin.
// Never derive collision or logical cell IDs from a particular art asset.
package world

import (
	"math"

	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"cozyfarm.local/golang/pkg/cozykit/mathx"
	"cozyfarm.local/golang/pkg/cozykit/motion"
)

// Vec giữ danh tính kiểu của game và dạng dữ liệu lưu.
type Vec geometry.Vec2

func (a Vec) Add(b Vec) Vec       { return Vec(geometry.Vec2(a).Add(geometry.Vec2(b))) }
func (a Vec) Sub(b Vec) Vec       { return Vec(geometry.Vec2(a).Sub(geometry.Vec2(b))) }
func (a Vec) Scale(s float64) Vec { return Vec(geometry.Vec2(a).Scale(s)) }
func Dist2(a, b Vec) float64      { return geometry.DistanceSquared(geometry.Vec2(a), geometry.Vec2(b)) }

// Lerp nội suy hai vị trí theo tiến độ t.
func Lerp(a, b Vec, t float64) Vec { return Vec(motion.Lerp(geometry.Vec2(a), geometry.Vec2(b), t)) }

// InRange so sánh vị trí trong thế giới bằng cùng một đơn vị.
func InRange(a, b Vec, radius float64) bool {
	return geometry.InRange(geometry.Vec2(a), geometry.Vec2(b), radius)
}

type Area int

const (
	Farm Area = iota
	Town
)
const (
	WorldW         = 1600
	WorldH         = 1000
	Tile           = 16
	WalkingSpeed   = 230
	SprintingSpeed = 310
	PlayerRadius   = 7
	PlotKeyReach   = 15
	PlotClickReach = 24
)

var (
	FarmStart   = Vec{285, 420}
	TownStart   = Vec{225, 510}
	FarmReturn  = Vec{1355, 510}
	GateFarm    = Vec{1450, 510}
	GateTown    = Vec{145, 510}
	BedPos      = Vec{250, 300}
	ProcessPos  = Vec{1100, 760}
	ChestPos    = Vec{188, 344}
	FountainPos = Vec{809, 417}
	FestivalPos = Vec{809, 473}
	Stalls      = [5]Vec{{420, 300}, {780, 300}, {1140, 300}, {570, 700}, {1010, 700}}
)

func PenPos(species int) Vec {
	if species == 5 {
		return Vec{1270, 760}
	}
	return Vec{485 + float64(max(0, species-1)%4)*210, 170}
}

func ChestNear(a Area, p Vec) bool { return a == Farm && InRange(p, ChestPos, 95) }
func Destination(a Area) (Area, Vec) {
	if a == Farm {
		return Town, TownStart
	}
	return Farm, FarmReturn
}

func clamp(v, lo, hi float64) float64 { return mathx.Clamp(v, lo, hi) }
func finite(v float64) bool           { return !math.IsNaN(v) && !math.IsInf(v, 0) }

const (
	FieldWest  = 20
	FieldEast  = 58
	FieldNorth = 26
	FieldSouth = 42
	FieldLeft  = FieldWest + 1
	FieldTop   = FieldNorth
	FieldCols  = FieldEast - FieldLeft
	FieldRows  = FieldSouth - FieldTop
	FieldCount = FieldCols * FieldRows
	FieldSlots = 36
)

type FieldLayout = [FieldSlots]int // 0 means default position, nonzero = cell id + 1
func FieldID(col, row int) int {
	if col < FieldLeft || col >= FieldEast || row < FieldTop || row >= FieldSouth {
		return -1
	}
	return (row-FieldTop)*FieldCols + col - FieldLeft
}
func FieldCell(id int) (col, row int) {
	if id < 0 || id >= FieldCount {
		return -1, -1
	}
	return FieldLeft + id%FieldCols, FieldTop + id/FieldCols
}
func FieldDefault(i int) int {
	if i < 0 || i >= FieldSlots {
		return -1
	}
	cols := [9]int{22, 23, 24, 25, 26, 27, 54, 55, 56}
	rows := [4]int{27, 28, 29, 40}
	return FieldID(cols[i%9], rows[i/9])
}
func FieldSlotID(layout *FieldLayout, i int) int {
	if i < 0 || i >= FieldSlots {
		return -1
	}
	if layout != nil && layout[i] != 0 {
		return layout[i] - 1
	}
	return FieldDefault(i)
}
func SetFieldSlotID(layout *FieldLayout, i, id int) {
	if layout == nil || i < 0 || i >= FieldSlots || id < 0 || id >= FieldCount {
		return
	}
	layout[i] = id + 1
	if id == FieldDefault(i) {
		layout[i] = 0
	}
}
func ValidLayout(layout *FieldLayout) bool {
	var seen [FieldCount]bool
	for i := 0; i < FieldSlots; i++ {
		id := FieldSlotID(layout, i)
		if id < 0 || id >= FieldCount || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}
func FieldCellIDForTarget(t int, layout *FieldLayout) int {
	if t >= FieldSlots {
		if t < FieldSlots+FieldCount {
			return t - FieldSlots
		}
		return -1
	}
	return FieldSlotID(layout, t)
}
func FieldTarget(col, row int, layout *FieldLayout, capacity int) int {
	id := FieldID(col, row)
	if id < 0 {
		return -1
	}
	for i := 0; i < min(capacity, FieldSlots); i++ {
		if FieldSlotID(layout, i) == id {
			return i
		}
	}
	return FieldSlots + id
}
func PlotPos(i int, layout *FieldLayout) Vec {
	c, r := FieldCell(FieldCellIDForTarget(i, layout))
	if c < 0 {
		return Vec{}
	}
	return Vec{float64(c*Tile + Tile/2), float64(r*Tile + Tile/2)}
}
func PlotAt(p Vec, layout *FieldLayout, capacity int) (int, bool) {
	if !finite(p.X) || !finite(p.Y) || p.X < 0 || p.Y < 0 || p.X >= WorldW || p.Y >= WorldH {
		return -1, false
	}
	i := FieldTarget(int(p.X)/Tile, int(p.Y)/Tile, layout, capacity)
	return i, i >= 0
}
func PlotCapacity(level int) int { return [5]int{6, 12, 20, 28, 36}[max(0, min(4, level))] }

type Kind int

const (
	KindNone Kind = iota
	KindGate
	KindBed
	KindProcess
	KindPlot
	KindPen
	KindStall
	KindNPC
	KindFestivalBoard
)

type Target struct {
	Kind  Kind
	Index int
}

// Extra points are NPC positions (quest order), supplied by the NPC simulation.
// NPC hit circle is half-open; static landmarks are closed circles. The farm
// pointer may pick an empty map cell: the caller still enforces player reach.
func TargetAt(a Area, p Vec, layout *FieldLayout, capacity int, pointer bool, npcs ...Vec) Target {
	t := Target{}
	best := math.Inf(1)
	take := func(pos Vec, r float64, k Kind, i int) {
		q := Dist2(pos, p)
		if q <= r*r && q < best {
			t = Target{k, i}
			best = q
		}
	}
	if !finite(p.X) || !finite(p.Y) {
		return t
	}
	if a == Farm {
		take(GateFarm, 85, KindGate, 0)
		take(BedPos, 75, KindBed, 0)
		take(ProcessPos, 80, KindProcess, 0)
		if pointer {
			if i, ok := PlotAt(p, layout, capacity); ok {
				return Target{KindPlot, i}
			}
		} else {
			c, r := int(math.Floor(p.X/Tile)), int(math.Floor(p.Y/Tile))
			for y := r - 1; y <= r+1; y++ {
				for x := c - 1; x <= c+1; x++ {
					if i := FieldTarget(x, y, layout, capacity); i >= 0 {
						take(PlotPos(i, layout), PlotKeyReach, KindPlot, i)
					}
				}
			}
		}
		for i := 1; i <= 5; i++ {
			take(PenPos(i), 90, KindPen, i)
		}
	} else if a == Town {
		take(GateTown, 85, KindGate, 0)
		for i, pos := range Stalls {
			take(pos, 87, KindStall, i)
		}
		if t.Kind == KindNone {
			reach := float64(76)
			if pointer {
				reach = 28
			}
			limit := reach * reach
			for i, pos := range npcs {
				if q := Dist2(p, pos); q < limit {
					limit = q
					t = Target{KindNPC, i}
				}
			}
			if t.Kind == KindNone {
				reach = 42
				if pointer {
					reach = 28
				}
				take(FestivalPos, reach, KindFestivalBoard, 0)
			}
		}
	}
	return t
}
