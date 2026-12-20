package navigation

import (
	"cozyfarm.local/golang/internal/farm"
	"cozyfarm.local/golang/internal/world"
)

const TransplantReach = 2 * farm.TileSize

// Transplant is a session-only proposal for two precise, currently assigned
// plots. It never allocates a new field slot or pretends a sparse-grid void is a plot.
type Transplant struct {
	Active                bool
	From, To              int
	day, fromCell, toCell int
	plant                 farm.Plot
}

func nearbyPlant(g *farm.State, n int) bool {
	if g == nil || g.Area != farm.Farm || n < 0 || n >= farm.PlotCapacity(g.Level) || world.Dist2(g.Player, g.PlotPos(n)) > TransplantReach*TransplantReach {
		return false
	}
	p := g.Plots[n]
	return p.Crop > 0 && p.Crop <= farm.CropMoonPlum && p.Growth >= 0 && p.Growth < 1
}
func BeginTransplant(g *farm.State, board Board) (v Transplant) {
	if board.Filter == Pens || !nearbyPlant(g, board.Plot) {
		return
	}
	v = Transplant{Active: true, From: board.Plot, To: -1, day: g.Day, fromCell: world.FieldSlotID(&g.FieldCells, board.Plot), toCell: -1, plant: g.Plots[board.Plot]}
	for n := 0; n < farm.PlotCapacity(g.Level); n++ {
		if v.Available(g, n) {
			return v
		}
	}
	return Transplant{}
}
func (v Transplant) Valid(g *farm.State) bool {
	return v.Active && nearbyPlant(g, v.From) && g.Day == v.day && g.Plots[v.From] == v.plant && world.FieldSlotID(&g.FieldCells, v.From) == v.fromCell
}
func (v Transplant) Available(g *farm.State, n int) bool {
	if !v.Valid(g) || n < 0 || n >= farm.PlotCapacity(g.Level) || n == v.From || g.Plots[n].Crop != farm.CropNone || world.Dist2(g.Player, g.PlotPos(n)) > TransplantReach*TransplantReach {
		return false
	}
	a, b := world.FieldCell(v.fromCell)
	x, y := world.FieldCell(world.FieldSlotID(&g.FieldCells, n))
	return a >= 0 && x >= 0 && (a == x && (b-y == 1 || b-y == -1) || b == y && (a-x == 1 || a-x == -1))
}
func (v *Transplant) Pick(g *farm.State, n int) bool {
	if v == nil || !v.Available(g, n) {
		return false
	}
	v.To = n
	v.toCell = world.FieldSlotID(&g.FieldCells, n)
	return true
}
func (v *Transplant) Direction(g *farm.State, dx, dy int) bool {
	if v == nil || !v.Valid(g) {
		return false
	}
	a, b := world.FieldCell(v.fromCell)
	for n := 0; n < farm.PlotCapacity(g.Level); n++ {
		x, y := world.FieldCell(world.FieldSlotID(&g.FieldCells, n))
		if x == a+dx && y == b+dy {
			return v.Pick(g, n)
		}
	}
	return false
}
func (v *Transplant) Commit(g *farm.State, board *Board, mark *Marker) bool {
	if v == nil || board == nil || board.Filter == Pens || board.Plot != v.From || !v.Available(g, v.To) || world.FieldSlotID(&g.FieldCells, v.To) != v.toCell {
		return false
	}
	from, to := v.From, v.To
	g.Plots[to], g.Plots[from] = g.Plots[from], farm.Plot{}
	board.Plot = to
	if mark != nil && mark.Target.Kind == "plot" && mark.Target.Index == from {
		*mark = Marker{}
	}
	*v = Transplant{}
	return true
}
