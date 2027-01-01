// Package river is the deterministic simulation of the independent riverside farm.
// Grid coordinates use row then column. Only mobile actors use continuous positions.
package river

import (
	"fmt"
	"math"

	"cozyfarm.local/golang/internal/collection"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	"cozyfarm.local/golang/pkg/cozykit/geometry"
	"cozyfarm.local/golang/pkg/cozykit/grid"
)

const (
	Rows = 128
	Cols = 200
	Tile = 16
	Size = Rows * Cols
)

type Cell struct{ Row, Col int }

func At(r, c int) Cell           { return Cell{r, c} }
func (p Cell) Add(r, c int) Cell { return At(p.Row+r, p.Col+c) }
func (p Cell) Valid() bool       { return p.Row >= 0 && p.Row < Rows && p.Col >= 0 && p.Col < Cols }
func (p Cell) ID() int           { return p.Row*Cols + p.Col }
func From(i int) Cell            { return At(i/Cols, i%Cols) }
func (p Cell) Center() world.Vec {
	return world.Vec(grid.Square(Tile).Center(p.Row, p.Col))
}
func Locate(v world.Vec) Cell { return At(grid.Square(Tile).Locate(geometry.Vec2(v))) }

type Terrain uint8

const (
	Grass Terrain = iota
	Road
	Water
	Bridge
	Falls
	Dock
)

func Land(p Cell) Terrain {
	r, c := p.Row, p.Col
	stream := 174 + int(5*math.Sin(float64(r)*.096))
	if r <= 6 {
		stream = 174
	}
	if r >= 53 && r <= 59 {
		stream = 170
	}
	if r < 5 && c >= 173 && c <= 175 {
		return Falls
	}
	if r >= 55 && r <= 57 && c >= 168 && c <= 172 {
		return Bridge
	}
	if dc := dockCellBounds(); r >= dc.Min.Y && r < dc.Max.Y && c >= dc.Min.X && c < dc.Max.X {
		return Dock
	}
	if (r <= 96 && abs(c-stream) <= 2) || sq(c-163)*225+sq(r-95)*400 <= 90000 {
		return Water
	}
	if p.Valid() && trails[p.ID()] {
		return Road
	}
	if (r >= 55 && r <= 57 && c >= 38 && c <= 189) || (abs(c-92) <= 1 && r >= 50) || (r >= 52 && r <= 53 && c >= 85 && c <= 100) || ((c >= 85 && c <= 86) || (c >= 99 && c <= 100)) && r >= 52 && r <= 56 {
		return Road
	}
	return Grass
}
func sq(i int) int  { return i * i }
func abs(i int) int { return max(i, -i) }

type Kind int

const (
	House Kind = iota
	Shed
	Well
	Barn
	Coop
	Glass
	Mill
	Windmill
	Stall
	Fence
	Gate
	Path
	Bloom
	Bench
	Lamp
	Oak
	Birch
	Spruce
	Rock
	Weed
	Barrel
	Planter
	Hay
	Scarecrow
	Sign
	Picnic
	Silo
	Hive
	Count
)

type Spec struct {
	Name               string
	Width, Depth, Cost int
}

// Catalog holds display/stock metadata for append-only save slots.
// Startup RefreshObjectCatalog repopulates this view after registry selection.
var Catalog = initialObjectCatalog()

func (k Kind) Interactive() bool { return ObjectSpecFor(k).Has("interactive") }
func (k Kind) Decor() bool       { return ObjectSpecFor(k).Has("decor") }
func (k Kind) Pen() bool         { return ObjectSpecFor(k).Has("pen") }
func (k Kind) Natural() bool     { return ObjectSpecFor(k).Has("natural") }

type Animal struct {
	LifeStage       AnimalLifeStage `json:"lifeStage,omitempty"`
	GrowthMeals     int             `json:"growthMeals,omitempty"`
	MatureMinute    int             `json:"matureMinute,omitempty"`
	RetireMinute    int             `json:"retireMinute,omitempty"`
	ID, Goods       int
	NextReadyMinute int `json:"nextReadyMinute,omitempty"`
}
type Object struct {
	RealtimeWorkDueMinute int              `json:"realtimeWorkDueMinute,omitempty"`
	Hive                  *HiveMeta        `json:"hive,omitempty"`
	PlantedTree           *PlantedTreeMeta `json:"plantedTree,omitempty"`
	WarehouseID           uint64           `json:"warehouseId,omitempty"`
	WarehouseLevel        int              `json:"warehouseLevel,omitempty"`
	Pen                   *PenMeta         `json:"pen,omitempty"`
	Processing            *ProcessingQueue `json:"processing,omitempty"`
	ChopDamage            int              `json:"chopDamage,omitempty"`
	TypeID                string           `json:"typeId,omitempty"` // stable authored species; empty on pre-content-pack saves
	Kind                  Kind
	// Foot is the bottom center tile. Offsets are in quarter tiles.
	Foot                Cell
	SubRow, SubCol      int
	Herd                []Animal
	Stored, Work, Level int
	Feed, LegacyGoods   int
}

func (o Object) Door() Cell { return o.Foot.Add(1, 0) }
func (o Object) Anchor() world.Vec {
	return o.Foot.Center().Add(world.Vec{X: float64(o.SubCol * 4), Y: float64(o.SubRow * 4)})
}
func (o Object) Covers(p Cell) bool {
	s := o.FootprintSpec()
	x := p.Col - o.Foot.Col + s.Width/2
	y := o.Foot.Row - p.Row
	return x >= 0 && x < s.Width && y >= 0 && y < s.Depth
}
func (o Object) Cells(yield func(Cell) bool) {
	s := o.FootprintSpec()
	for r := 0; r < s.Depth; r++ {
		for c := 0; c < s.Width; c++ {
			if !yield(o.Foot.Add(-r, c-s.Width/2)) {
				return
			}
		}
	}
}
func (o Object) Solid() bool {
	return ContentGroundKind(o.Kind) != "none"
}

type State struct {
	TotalXP                    int64                    `json:"total_xp,omitempty"`
	UnitEconomy                bool                     `json:"unitEconomy,omitempty"`
	LivestockLifecycle         bool                     `json:"livestockLifecycle,omitempty"`
	RealtimeFirstPartialMinute bool                     `json:"realtimeFirstPartialMinute,omitempty"`
	Realtime                   *realtime.Cursor         `json:"realtime,omitempty"`
	RealtimeRules              *RealtimeProductionRules `json:"realtimeRules,omitempty"`
	realtimeNowUnix            int64                    // transient observed UTC supplied by clock adapter

	Hives                                        *HiveState      `json:"hives,omitempty"`
	Forestry                                     *ForestryState  `json:"forestry,omitempty"`
	Warehouse                                    *WarehouseState `json:"warehouse,omitempty"`
	Silo                                         *SiloReserve    `json:"silo,omitempty"`
	NextPenID                                    uint64          `json:"nextPenId,omitempty"`
	penLayout                                    penLayoutCache
	CommunityGarden                              *GardenProgress     `json:"communityGarden,omitempty"`
	Interior                                     *HouseInterior      `json:"interior,omitempty"`
	ToolUpgrades                                 ToolProgress        `json:"toolUpgrades,omitzero"`
	ResourceNodeDeltas                           []ResourceNodeState `json:"resourceNodes,omitempty"`
	surfaceNodesEnabled                          bool
	NextProcessingStationID                      uint64            `json:"nextProcessingStationId,omitempty"`
	WoodDrops                                    []WoodDrop        `json:"woodDrops,omitempty"`
	NextWoodID                                   uint64            `json:"nextWoodId,omitempty"`
	TownVisit                                    *TownVisit        `json:"townVisit,omitempty"`
	LegacyEconomyLoaded                          bool              `json:"-"`
	Economy                                      *FarmEconomy      `json:"farmEconomy,omitempty"`
	Fishing                                      *FishingSave      `json:"fishing,omitempty"`
	Collection                                   *collection.State `json:"collectionJournal,omitempty"`
	collectionWriting                            bool
	fishingRuntime                               fishingLiveBinding
	marketClockEvents                            MarketClockEvents
	DebugGrowth                                  int `json:"-"`
	Version                                      int
	Player                                       world.Vec
	Objects                                      []Object
	Fields                                       map[int]Plot
	SelectedCrop                                 Crop `json:"-"`
	Stock                                        [Count]int
	SeedPocket                                   SeedPocket `json:"seedPocket,omitempty"`
	Hotbar                                       QuickSlots `json:"quickSlots,omitzero"`
	Coins, Wood, Harvest, Can, Level, NextAnimal int
	Minutes, Phase, Remaining                    int
	Seed                                         uint32
	grid                                         [Size]int
	structureEpoch                               uint64
	routeMemoEnabled                             bool
	routeValidation                              *RouteValidationWitness
	treeZoneEpoch                                uint64 // transient: invalidates forestry reviews across successful zone changes
	surfaceRouteRetries                          map[string]surfaceRouteAttempt
	dirty                                        *dirtyTracker
}

func StarterPosition() Cell { return At(59, 93) }

func New() *State {
	s := &State{Version: 1, Player: StarterPosition().Center(), Fields: map[int]Plot{}, Coins: 100, Wood: 12, Can: 20, Minutes: 360, Seed: 123456, Remaining: 300}
	s.Economy = starterEconomy(s.Minutes)
	s.Stock[Fence] = 14
	s.Stock[Bloom] = 6
	add := func(k Kind, r, c int) {
		o := Object{Kind: k, Foot: At(r, c)}
		if o.IsTree() {
			spec, ok := generatedTree(k, o.Foot)
			if !ok {
				panic("validated River tree generator missing base " + ObjectSpecFor(k).ID)
			}
			o.TypeID = spec.ID
		}
		s.Objects = append(s.Objects, o)
		s.mark(len(s.Objects) - 1)
	}
	add(House, 49, 92)
	add(Shed, 51, 100)
	add(Well, 51, 85)
	for r := 59; r < 62; r++ {
		for c := 94; c < 98; c++ {
			s.Fields[At(r, c).ID()] = Plot{Moist: 80}
		}
	}
	for _, p := range []Cell{{49, 81}, {46, 86}, {45, 97}, {47, 105}, {52, 77}, {53, 108}, {64, 110}, {67, 86}, {60, 72}} {
		add(Oak, p.Row, p.Col)
	}
	for _, p := range []Cell{{51, 89}, {51, 95}, {54, 83}, {54, 101}, {59, 90}, {59, 101}} {
		add(Lamp, p.Row, p.Col)
	}
	add(Bench, 51, 97)
	s.dressYard(add)
	// Standard pens own their rails and gate. Reserve the full footprint
	// before scattering wild objects so the starter animals can roam inside.
	for _, pen := range []struct {
		kind         Kind
		col, animals int
	}{{Barn, 80, 1}, {Coop, 105, 2}} {
		add(pen.kind, 65, pen.col)
		o := &s.Objects[len(s.Objects)-1]
		for range pen.animals {
			s.NextAnimal++
			o.Herd = append(o.Herd, Animal{ID: s.NextAnimal})
		}
	}
	// Sparse clearings between irregular groves. Keep the main yard open.
	for i := 0; i < Size; i++ {
		p := From(i)
		r, c := p.Row, p.Col
		if Land(p) != Grass || s.grid[i] != 0 || abs(r-54) < 12 && abs(c-92) < 18 {
			continue
		}
		n := int(Hash(i))
		density := 5
		if r < 5 || r > 122 || c < 5 || c > 194 || math.Sin(float64(c)*.14)+math.Cos(float64(r)*.19) > 1.15 {
			density = 31
		}
		if n%100 < density {
			kind, ok := treeKind(scatterTreeBase(c, r, uint32(n)))
			if !ok {
				panic("validated River grove has unknown base")
			}
			if n/1000%10 == 0 {
				kind = Rock
			} else if n/1000%10 == 1 {
				kind = Weed
			}
			if s.clearSite(p, kind) {
				add(kind, r, c)
			}
		}
	}
	if err := s.hydrateSurfaceResources(true); err != nil {
		panic(err)
	}
	return s
}
func Hash(i int) uint32 {
	x := uint32(i + 721)
	x ^= x >> 16
	x *= 0x7feb352d
	x ^= x >> 15
	x *= 0x846ca68b
	return x ^ (x >> 16)
}
func (s *State) mark(i int) {
	for p := range s.Objects[i].Cells {
		s.grid[p.ID()] = i + 1
	}
}
func (s *State) Index(p Cell) int {
	if !p.Valid() {
		return -1
	}
	return s.grid[p.ID()] - 1
}

// cultivationNeighborhood is the shared one-cell clearance around a plot or
// footprint cell, including diagonals. The relation is symmetric.
func (p Cell) cultivationNeighborhood(yield func(Cell) bool) {
	for dr := -1; dr <= 1; dr++ {
		for dc := -1; dc <= 1; dc++ {
			q := p.Add(dr, dc)
			if q.Valid() && !yield(q) {
				return
			}
		}
	}
}

// CanCultivate checks terrain and occupancy independently of the plot stage.
// The spatial index covers the whole footprint, including corners.
func (s *State) CanCultivate(p Cell) bool {
	if s.InTown() || s.InInterior() || !p.Valid() || Land(p) != Grass || s.Index(p) >= 0 || s.surfaceCovers(surfaceCellRect(p)) {
		return false
	}
	for q := range p.cultivationNeighborhood {
		if i := s.Index(q); i >= 0 && s.Objects[i].Kind.Interactive() {
			return false
		}
	}
	return true
}

// PreparedPlotClearance is the placement refusal for newly blocked tilled soil.
const PreparedPlotClearance = "Chặn luống đã cuốc • Chừa 1 ô quanh luống"

// PreparedPlotsAtRisk yields each previously cultivable prepared cell in
// the one-tile ring of a prospective interactive footprint. It does not
// validate placement or report pre-existing legacy blockages. The rectangular
// perimeter visits a corner once, even when it touches several footprint cells.
func (s *State) PreparedPlotsAtRisk(o Object, yield func(Cell) bool) {
	if o.Kind < House || !o.Kind.Interactive() || !o.Foot.Valid() || len(s.Fields) == 0 {
		return
	}
	spec := o.FootprintSpec()
	left := o.Foot.Col - spec.Width/2
	right := left + spec.Width - 1
	top := o.Foot.Row - spec.Depth + 1
	bottom := o.Foot.Row
	for row := max(0, top-1); row <= min(Rows-1, bottom+1); row++ {
		for col := max(0, left-1); col <= min(Cols-1, right+1); col++ {
			p := At(row, col)
			if o.Covers(p) {
				continue
			}
			if f, ok := s.Fields[p.ID()]; ok && !f.Bare && s.CanCultivate(p) && !yield(p) {
				return
			}
		}
	}
}

func (s *State) blocksPreparedPlot(o Object) bool {
	found := false
	s.PreparedPlotsAtRisk(o, func(Cell) bool {
		found = true
		return false
	})
	return found
}

func (s *State) Walkable(p Cell) bool {
	return p.Valid() && s.Fits(p.Center())
}

// PlayerContactPoints are the bounds of the same swept sole used by Move,
// clockwise from top left. The interior, not just the corners, is solid.
func PlayerContactPoints(v world.Vec) [4]world.Vec {
	sole := currentSole()
	return [4]world.Vec{
		{X: v.X + float64(sole.Left), Y: v.Y + float64(sole.Top)}, {X: v.X + float64(sole.Right), Y: v.Y + float64(sole.Top)},
		{X: v.X + float64(sole.Right), Y: v.Y + float64(sole.Bottom)}, {X: v.X + float64(sole.Left), Y: v.Y + float64(sole.Bottom)},
	}
}

func (s *State) Fits(v world.Vec) bool {
	return s.activeSweep(v, v)
}
func (s *State) Move(dx, dy float64) {
	if s.InInterior() {
		return
	}
	before := s.Player
	v := before
	v.X += dx
	if s.activeSweep(s.Player, v) {
		s.Player = v
	}
	v = s.Player
	v.Y += dy
	if s.activeSweep(s.Player, v) {
		s.Player = v
	}
	if !s.InTown() && s.Player != before {
		s.respawnSurfaceResources(false)
	}
}
func (s *State) Routes() string {
	if !s.InTown() {
		return s.farmRoutes(s.Player, false)
	}
	if s.TownVisit.Content != currentTownContent() || s.TownVisit.Zone != activeTownID() || !validFarmReturn(s.TownVisit.FarmReturn) || !townCanReturn(s.Player) {
		return "Không thể đến cổng thị trấn"
	}
	return s.farmRoutes(s.TownVisit.FarmReturn, false)
}

const blockedTownGate = "Chặn lối đi thị trấn"

func (s *State) farmRoutes(player world.Vec, verifyPortal bool) string {
	if !s.contactsFree(player, player) {
		return "Vị trí này sẽ làm bạn bị kẹt"
	}
	const (
		door    = 1
		reached = 2
		_       = uint16(Size - 1) // Every flattened tile ID must fit in the queue.
	)
	var visit [Size]uint8
	var approach map[int]world.Vec
	remaining := 0
	for _, o := range s.Objects {
		if p := o.Door(); o.Kind.Interactive() && p.Valid() && visit[p.ID()] == 0 {
			visit[p.ID()] = door
			if v := s.doorApproach(p); v != p.Center() {
				if approach == nil {
					approach = make(map[int]world.Vec)
				}
				approach[p.ID()] = v
			}
			remaining++
		}
	}

	portal := FarmTownGate()
	if verifyPortal && visit[portal.ID()] == 0 {
		visit[portal.ID()] = door
		remaining++
	}
	// Build validation only needs to reach every entrance, not scan the
	// whole map. Use compact tile IDs and a fixed queue for repeated previews.
	var queue [Size]uint16
	start := Locate(player).ID()
	node := func(p Cell) world.Vec {
		if approach != nil {
			if v, ok := approach[p.ID()]; ok {
				return v
			}
		}
		return p.Center()
	}
	// The player may occupy a legal sub-tile point whose own tile center
	// is separated by a pen rail or a narrow post. Seed only graph nodes
	// with a witnessed collision-free path from the actual feet, rather
	// than marking the player's cell center reachable unconditionally.
	tail := 0
	enqueue := func(p Cell) {
		id := p.ID()
		if visit[id] == reached {
			return
		}
		if visit[id] == door {
			remaining--
		}
		visit[id] = reached
		queue[tail] = uint16(id)
		tail++
	}
	trySeed := func(from world.Vec, p Cell) {
		if p.Valid() && visit[p.ID()] != reached && s.routeEdge(from, node(p)) {
			enqueue(p)
		}
	}
	for _, d := range [...]Cell{{0, 0}, {0, 1}, {0, -1}, {1, 0}, {-1, 0}} {
		trySeed(player, From(start).Add(d.Row, d.Col))
	}
	if tail == 0 {
		// Rare off-center contact: search at most one tile in each axis,
		// on a 1px lattice anchored at the real fractional player point.
		// Each edge is the same swept-foot collision check as movement;
		// no teleport or fence bypass, and the live player is unchanged.
		s.localFarmRouteSeeds(player, trySeed)
	}
	for head := 0; head < tail && remaining > 0; head++ {
		p := From(int(queue[head]))
		from := node(p)
		for _, d := range [...]Cell{{0, 1}, {0, -1}, {1, 0}, {-1, 0}} {
			n := p.Add(d.Row, d.Col)
			if !n.Valid() || visit[n.ID()] == reached || !s.routeEdge(from, node(n)) {
				continue
			}
			enqueue(n)
			if remaining == 0 {
				break
			}
		}
	}
	// Keep the same first blocked entrance when several are unreachable.
	for _, o := range s.Objects {
		p := o.Door()
		if o.Kind.Interactive() && (!p.Valid() || visit[p.ID()] != reached) {
			return "Chặn lối vào: " + Catalog[o.Kind].Name
		}
	}
	if verifyPortal && visit[portal.ID()] != reached {
		return blockedTownGate
	}
	return ""
}

// Place temporarily changes only the spatial index and restores it for previews or failures.
func (s *State) Place(o Object, moving int, commit bool) string {
	if o.Kind == Hive || o.Hive != nil || moving >= 0 && moving < len(s.Objects) && s.Objects[moving].Kind == Hive {
		return "Dùng thao tác tổ ong"
	}
	return s.place(o, moving, commit, false)
}

// forestry is private; only validated TreeAction tickets can enter it.
func (s *State) place(o Object, moving int, commit, forestry bool) string {
	if s.InTown() || s.InInterior() {
		return "Chỉ xây được ở trang trại"
	}
	// Existing Path objects still load and render, but cannot be placed or moved.
	if o.Kind == Path {
		return "Không thể đặt lối đi"
	}
	if o.Kind < 0 || o.Kind >= Count || (o.Kind.Natural() && !forestry) || moving < -1 || moving >= len(s.Objects) {
		return "Không hợp lệ"
	}
	if forestry {
		if !o.IsTree() || o.PlantedTree == nil || Land(o.Foot) != Grass || moving >= 0 && s.Objects[moving].PlantedTree == nil {
			return "Dữ liệu cây không hợp lệ"
		}
	} else if o.PlantedTree != nil || moving >= 0 && s.Objects[moving].PlantedTree != nil {
		return "Dùng thao tác cây trồng"
	}
	if moving >= 0 {
		old := s.Objects[moving]
		if old.Kind != o.Kind {
			return "Sai công trình"
		}
		old.Foot, old.SubRow, old.SubCol = o.Foot, o.SubRow, o.SubCol
		o = old
	} else if o.Processing != nil {
		return "Không thể đặt bản sao trạm chế biến"
	} else if !forestry && s.Stock[o.Kind] <= 0 {
		return "Hết vật phẩm"
	}
	var warehouseID uint64
	if moving < 0 && o.Kind == Shed {
		var ok bool
		warehouseID, ok = s.WarehousePlacementID()
		if !ok || o.WarehouseID != 0 || o.WarehouseLevel != 0 || o.Stored != 0 || o.Work != 0 || o.Level != 0 || o.Feed != 0 || o.LegacyGoods != 0 || o.Pen != nil || len(o.Herd) != 0 || o.TypeID != "" || o.ChopDamage != 0 {
			return "Dữ liệu kho mới không hợp lệ"
		}
	} else if o.Kind != Shed && (o.WarehouseID != 0 || o.WarehouseLevel != 0) {
		return "Dữ liệu kho không hợp lệ"
	}
	if o.Kind == Silo && (s.Silo == nil || !o.validSiloPayload()) {
		return "Dữ liệu silo không hợp lệ"
	}
	if moving < 0 && o.Kind.Pen() {
		if len(o.Herd) != 0 || o.Feed != 0 || o.LegacyGoods != 0 || o.Stored != 0 || o.Work != 0 || o.Level != 0 {
			return "Không thể đặt bản sao đàn vật nuôi"
		}
		if o.Pen != nil {
			// The new-house placement itself is one atomic stock transaction.
			// Allocate a fresh ID only when its geometry succeeded.
			if !o.IsCustomPen() || !o.validPenMeta() || o.Pen.Level != 1 || s.NextPenID == ^uint64(0) || o.Pen.ID != s.NextPenID+1 {
				return "Dữ liệu chuồng mới không hợp lệ"
			}
			meta := *o.Pen
			o.Pen = &meta
		}
	}
	if !o.OffsetOK() || !o.Foot.Valid() || o.Foot.Row < o.placementMinRow() || o.Foot.Row == Rows-1 && o.SubRow > 0 || o.Foot.Col == Cols-1 && o.SubCol > 0 {
		return "Ngoài bản đồ"
	}
	for p := range o.Cells {
		if !p.Valid() || Land(p) >= Water {
			return "Địa hình không hợp lệ"
		}
		if farmPortalReserved(p) {
			return blockedTownGate
		}
		if i := s.Index(p); i >= 0 && i != moving {
			return "Trùng vật thể"
		}
		if _, ok := s.Fields[p.ID()]; ok {
			return "Đang có luống"
		}
	}
	if !o.validPenMeta() || o.Kind.Pen() && len(o.Herd) > o.penLevelCapacity() || !o.Kind.Pen() && len(o.Herd) > 0 {
		return "Không đủ chỗ cho đàn"
	}
	if s.blocksPreparedPlot(o) {
		return PreparedPlotClearance
	}
	i := moving
	var old Object
	if i >= 0 {
		old = s.Objects[i]
		for p := range old.Cells {
			s.grid[p.ID()] = 0
		}
		s.Objects[i] = o
	} else {
		i = len(s.Objects)
		s.Objects = append(s.Objects, o)
	}
	s.mark(i)
	reason := ""
	if s.surfaceObjectBlocksResource(i) {
		reason = "Trùng điểm khai thác"
	} else if o.Solid() || o.Kind.Interactive() {
		reason = s.farmRoutes(s.Player, true)
		if reason == blockedTownGate {
			// Legacy farms may already have an inaccessible marker. Reject
			// only a newly severed route, not unrelated work on such a farm.
			for p := range o.Cells {
				s.grid[p.ID()] = 0
			}
			if moving >= 0 {
				s.Objects[i] = old
				s.mark(i)
			} else {
				s.Objects = s.Objects[:i]
			}
			oldReason := s.farmRoutes(s.Player, true)
			if moving >= 0 {
				for p := range old.Cells {
					s.grid[p.ID()] = 0
				}
				s.Objects[i] = o
			} else {
				s.Objects = append(s.Objects, o)
			}
			s.mark(i)
			if oldReason == blockedTownGate {
				reason = ""
			}
		}
	}
	// Assign identity only after geometry passes. A defensive failure rolls back
	// placement before consuming stock; preview never assigns an ID.
	if commit && reason == "" && warehouseID != 0 && !s.RecordWarehousePlacement(i, warehouseID) {
		reason = "Dữ liệu kho mới không hợp lệ"
	}
	if !commit || reason != "" {
		for p := range o.Cells {
			s.grid[p.ID()] = 0
		}
		if moving >= 0 {
			s.Objects[i] = old
			s.mark(i)
		} else {
			s.Objects = s.Objects[:i]
		}
	} else {
		if moving < 0 && !forestry {
			s.Stock[o.Kind]--
			if o.Pen != nil {
				s.NextPenID = o.Pen.ID
				s.setZoneVersion()
			}
		}
		s.structureEpoch++
		s.markObjectDirty(i)
	}
	return reason
}
func height(k Kind) int {
	if k.Interactive() {
		return max(Catalog[k].Depth-1, ObjectSpecFor(k).BuildMinRow)
	}
	return 0
}
func (o Object) OffsetOK() bool {
	return o.SubCol >= 0 && o.SubRow >= 0 && o.SubCol < 4 && o.SubRow < 4 && (o.Kind.Decor() || o.SubRow+o.SubCol == 0)
}
func (s *State) Remove(i int) bool {
	if s.InTown() || s.InInterior() || i < 0 || i >= len(s.Objects) {
		return false
	}
	o := s.Objects[i]
	if o.Kind.Interactive() || o.PlantedTree != nil {
		return false
	}
	// Removing a fence can move the hinge of an adjacent open gate. Check
	// that prospective graph without changing the object, stock or epoch.
	if ContentGroundKind(o.Kind) == "fence" {
		adjacentGate := false
		for _, d := range [...]Cell{{-1, 0}, {0, 1}, {1, 0}, {0, -1}} {
			j := s.Index(o.Foot.Add(d.Row, d.Col))
			if j >= 0 && ContentGroundKind(s.Objects[j].Kind) == "gate" {
				adjacentGate = true
				break
			}
		}
		if adjacentGate {
			id := o.Foot.ID()
			stored := s.grid[id]
			s.grid[id] = 0
			blocked := s.Routes() != ""
			s.grid[id] = stored
			if blocked {
				return false
			}
		}
	}
	if o.IsTree() {
		// Non-interactive scene cleanup, not a harvest command: never fabricate materials.
		// Gameplay calls strikeTree via the locked axe swing, never Remove for trees.
	} else if o.Kind.Natural() {
		s.Wood += 2
	} else {
		s.Stock[o.Kind]++
	}
	s.detachObject(i)
	return true
}

func (s *State) detachObject(i int) {
	o := s.Objects[i]
	for p := range o.Cells {
		s.grid[p.ID()] = 0
	}
	last := len(s.Objects) - 1
	if i != last {
		s.Objects[i] = s.Objects[last]
		s.mark(i)
		s.markObjectDirty(i)
	}
	s.Objects = s.Objects[:last]
	s.structureEpoch++
}
func (s *State) Validate() error { return s.validate(false) }

// ValidateLoaded checks the same world invariants, with a bounded recovery
// for old saves whose feet now overlap a quarter-tile-offset prop.
func (s *State) ValidateLoaded() error {
	s.routeMemoEnabled = false
	s.routeValidation = nil
	return s.validateLoaded()
}
func (s *State) validateLoaded() error {
	s.resetPenSession()
	s.treeZoneEpoch++
	return s.validate(true)
}
func (s *State) validate(loading bool) error {
	if s.TotalXP < 0 || s.TotalXP > MaxTotalXP {
		return fmt.Errorf("invalid total_xp: %d", s.TotalXP)
	}
	s.clearPenLayoutProjections()
	if err := s.validateRealtimeState(); err != nil {
		return err
	}
	if err := s.ValidateRealtimePenTimers(); err != nil {
		return err
	}
	if err := validateGarden(s.CommunityGarden, s.Minutes, loading, s); err != nil {
		return err
	}
	if err := s.ValidateEconomy(); err != nil {
		return err
	}
	if err := s.validateFishingState(loading); err != nil {
		return err
	}
	if err := s.validateCollectionState(); err != nil {
		return err
	}
	bad := fmt.Errorf("dữ liệu nông trại không hợp lệ")
	if err := s.validateProcessingStations(); err != nil {
		return err
	}
	if !s.ToolUpgrades.Valid() {
		return bad
	}
	if err := s.ValidateHives(); err != nil {
		return err
	}
	if err := s.ValidateForestry(); err != nil {
		return err
	}
	if err := s.ValidateWarehouse(); err != nil {
		return err
	}
	if err := s.ValidateSilo(); err != nil {
		return err
	}
	if err := s.validateWoodDrops(); err != nil {
		return err
	}
	if len(s.Objects) < 3 || s.Objects[0].Kind != House || s.Objects[1].Kind != Shed || s.Objects[2].Kind != Well {
		return bad
	}
	if !s.validZoneVersion() || s.Fields == nil || s.Minutes < 0 || s.Level < 0 || s.Level > 4 || s.Can < 0 || s.Can > s.Capacity() || s.Phase < 0 || s.Phase > 5 || s.Remaining <= 0 || len(s.Objects) > Size {
		return bad
	}
	clear(s.grid[:])
	var homes [3]int
	penIDs := make(map[uint64]bool)
	for i, o := range s.Objects {
		if o.Kind < 0 || o.Kind >= Count || !o.Foot.Valid() || !o.OffsetOK() || !o.validPenMeta() || o.Kind.Pen() && len(o.Herd) > o.penLevelCapacity() || !o.Kind.Pen() && len(o.Herd) > 0 {
			return bad
		}
		if o.Pen != nil {
			if penIDs[o.Pen.ID] || o.Pen.ID > s.NextPenID {
				return bad
			}
			penIDs[o.Pen.ID] = true
		}
		if o.IsTree() {
			def, ok := o.treeDefinition()
			if !ok {
				return fmt.Errorf("tree at %v: unknown or mismatched typeId %q (base %s)", o.Foot, o.TypeID, ObjectSpecFor(o.Kind).ID)
			}
			if o.ChopDamage < 0 || o.ChopDamage > maxTreeDamage {
				return fmt.Errorf("tree at %v: invalid chop damage", o.Foot)
			}
			if loading && o.TypeID == "" {
				s.Objects[i].TypeID = def.ID
				s.markObjectDirty(i)
			}
		} else if o.TypeID != "" || o.ChopDamage != 0 {
			return fmt.Errorf("non-tree object at %v contains typeId %q", o.Foot, o.TypeID)
		}
		if o.Kind <= Well {
			homes[o.Kind]++
		}
		for p := range o.Cells {
			if !p.Valid() || s.Index(p) >= 0 || Land(p) >= Water {
				return bad
			}
		}
		s.mark(i)
	}
	if homes[House] != 1 || homes[Shed] < 1 || homes[Well] != 1 {
		return bad
	}
	for i, f := range s.Fields {
		if i < 0 || i >= Size || s.grid[i] != 0 || Land(From(i)) >= Water || !f.valid() {
			return bad
		}
	}
	if err := s.hydrateSurfaceResources(loading); err != nil {
		return err
	}
	if err := s.validateInterior(loading); err != nil {
		return err
	}
	portalVerified := false
	beforeRoutePlayer := s.Player
	if loading {
		s.surfaceRouteRetries = nil
		// The stronger portal check also proves every interactive entrance.
		// If loading changed nothing afterwards, do not traverse the same graph again.
		portalVerified = s.routeValidation.matches(s, true)
		if !portalVerified {
			portalVerified = s.preserveLegacySurfaceRoutes()
		}
		if s.InTown() {
			s.rebindTownContent()
		} else {
			if !s.customPenContactCollision(s.Player) {
				s.recoverLegacyContact()
			}
		}
	}
	portalVerified = s.routeMemoEnabled && portalVerified && !s.InTown() && !s.InInterior() && s.Player == beforeRoutePlayer
	if !portalVerified && !s.routeValidation.matches(s, false) {
		if s.routeMemoEnabled && !loading && !s.InTown() && !s.InInterior() {
			// A fresh pose/geometry needs a real traversal. Check the stronger
			// portal condition too, so post-commit load can reuse that proof.
			// A pre-existing blocked portal is tolerated by ordinary Validate.
			msg := s.farmRoutes(s.Player, true)
			if msg != "" && msg != blockedTownGate {
				return fmt.Errorf("%s", msg)
			}
			portalVerified = msg == ""
		} else if msg := s.Routes(); msg != "" {
			return fmt.Errorf("%s", msg)
		}
	}
	if s.routeMemoEnabled {
		// Preserve stronger portal evidence only if it still matches exactly.
		portalVerified = portalVerified || s.routeValidation.matches(s, true)
		if !s.routeValidation.matches(s, portalVerified) {
			s.routeValidation = s.captureRouteWitness(portalVerified)
		}
	}
	s.Hotbar.normalize()
	if !Crop(s.SeedPocket).Valid() {
		s.SeedPocket = 0
	}
	for i, id := range s.Hotbar {
		if id == QuickSeed(s.PrimarySeed()) {
			s.Hotbar[i] = QuickEmpty
		}
	}
	if loading {
		if err := s.bindLoadedFishing(); err != nil {
			return err
		}
		s.settleCommunityGarden()
	}
	return nil
}
