package river

import (
	"errors"
	"image"
	"math"

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
)

// TreeSpecies is a separate typed construction stock, not a FarmItem or
// numeric ObjectKind stock. Authored mature art/ground comes from TreeSpec.
type TreeSpecies struct {
	ID, Name                       string
	Kind                           Kind
	UnitPrice, GrowDays, WoodYield int
}

func TreeCatalog() []TreeSpecies {
	return []TreeSpecies{
		{"tree.oak", "Sồi", Oak, 3, 3, 2},
		{"tree.birch", "Bạch dương", Birch, 5, 4, 3},
		{"tree.spruce", "Thông", Spruce, 7, 5, 4},
	}
}

// TreeCatalog is a state-aware UI projection; only purchase currency changes.
func (s *State) TreeCatalog() []TreeSpecies {
	out := TreeCatalog()
	for i := range out {
		out[i].UnitPrice = s.CoinScale(out[i].UnitPrice)
	}
	return out
}

func treeSpecies(id string) (TreeSpecies, bool) {
	for _, v := range TreeCatalog() {
		if v.ID != id {
			continue
		}
		spec, ok := c.Active().Trees.Lookup(id)
		if !ok {
			return TreeSpecies{}, false
		}
		k, ok := treeKind(spec.Base)
		if !ok {
			return TreeSpecies{}, false
		}
		v.Kind = k
		return v, true
	}
	return TreeSpecies{}, false
}

func IsPlantableTreeSpecies(id string) bool { _, ok := treeSpecies(id); return ok }
func (s *State) TreeStock(id string) int {
	if s == nil || s.Forestry == nil {
		return 0
	}
	return s.Forestry.Stock[id]
}

type TreeStage uint8

const (
	TreeYoung TreeStage = iota + 1
	TreeMid
	TreeMature
)

// TreeStage is the canonical stage projection for domain, UI and ghost art.
func (s *State) TreeStage(o Object) TreeStage {
	if o.PlantedTree == nil {
		return 0
	}
	if s.RealtimeRules != nil && o.PlantedTree.MidMinute > 0 {
		if s.Minutes >= o.PlantedTree.MatureMinute {
			return TreeMature
		}
		if s.Minutes >= o.PlantedTree.MidMinute {
			return TreeMid
		}
		return TreeYoung
	}
	day := careDay(s.Minutes)
	if day >= o.PlantedTree.MatureDawn {
		return TreeMature
	}
	if day >= o.PlantedTree.MidDawn {
		return TreeMid
	}
	return TreeYoung
}

func (s *State) plantedStage(o Object) TreeStage { return s.TreeStage(o) }

type TreeView struct {
	MidMinute, MatureMinute                                              int
	ID                                                                   uint64
	Species                                                              string
	Cell                                                                 Cell
	Stage                                                                TreeStage
	PlantedMinute, MidDawn, MatureDawn, Damage, HitsRemaining, WoodYield int
	CanReturn                                                            bool
	Root                                                                 image.Rectangle
}

func (s *State) treeView(o Object) (TreeView, bool) {
	if s == nil || o.PlantedTree == nil || !o.IsTree() {
		return TreeView{}, false
	}
	row, ok := treeSpecies(o.TypeID)
	if !ok {
		return TreeView{}, false
	}
	p := o.PlantedTree
	stage := s.plantedStage(o)
	yield := 0
	if stage == TreeMature {
		yield = row.WoodYield
	}
	return TreeView{ID: p.ID, Species: o.TypeID, Cell: o.Foot, Stage: stage, PlantedMinute: p.PlantedMinute, MidDawn: p.MidDawn, MatureDawn: p.MatureDawn, MidMinute: p.MidMinute, MatureMinute: p.MatureMinute, Damage: o.ChopDamage, HitsRemaining: s.TreeStrikesRemaining(o), WoodYield: yield, CanReturn: careDay(s.Minutes) == careDay(p.PlantedMinute) && o.ChopDamage == 0 && s.TreeStock(o.TypeID) < MaxTreeStock, Root: o.TreeGround().Root}, true
}
func (s *State) TreeView(id uint64) (TreeView, bool) {
	if s != nil && id != 0 {
		for _, o := range s.Objects {
			if o.PlantedTree != nil && o.PlantedTree.ID == id {
				return s.treeView(o)
			}
		}
	}
	return TreeView{}, false
}
func (s *State) TreeViewAt(cell Cell) (TreeView, bool) {
	if s == nil || !cell.Valid() {
		return TreeView{}, false
	}
	i := s.Index(cell)
	if i < 0 || s.Objects[i].Foot != cell {
		return TreeView{}, false
	}
	return s.treeView(s.Objects[i])
}

type TreeAction uint8

const (
	TreeBuy TreeAction = iota + 1
	TreePlace
	TreeMove
	TreeReturn
)

type TreeActionRequest struct {
	Action           TreeAction
	Species          string
	Quantity         int
	TreeID           uint64
	FromCell, ToCell Cell
}
type TreeQuote struct {
	Request                                                            TreeActionRequest
	Species                                                            TreeSpecies
	Tree                                                               TreeView
	UnitPrice, Total, StockBefore, StockAfter, CoinsBefore, CoinsAfter int
	Reason                                                             string
	Ready                                                              bool
	Day                                                                int
	Venue                                                              string
	Root                                                               image.Rectangle
}
type TreeActionResult struct {
	Quote TreeQuote
	Tree  TreeView
}

var (
	ErrTreeUnavailable = errors.New("tree action unavailable")
	ErrTreeStale       = errors.New("tree action preview expired")
)

type treeIntent struct {
	owner              *State
	marker             *ForestryState
	economy            *FarmEconomy
	zoneEpoch          uint64
	epoch, seq, nextID uint64
	quote              TreeQuote
	used               bool
}
type TreeTicket struct{ intent *treeIntent }

func (t *TreeTicket) Quote() TreeQuote {
	if t == nil || t.intent == nil {
		return TreeQuote{}
	}
	return t.intent.quote
}
func (t *TreeTicket) Cancel() {
	if t != nil && t.intent != nil {
		t.intent.used = true
	}
}
func (s *State) CancelTreeAction(t *TreeTicket) {
	if t != nil && t.intent != nil && t.intent.owner == s {
		t.Cancel()
	}
}
func (s *State) treeNextID() uint64 {
	if s.Forestry == nil {
		return 0
	}
	return s.Forestry.NextTreeID
}

func (s *State) QuoteTreeAction(req TreeActionRequest) (TreeQuote, error) {
	q := TreeQuote{Request: req}
	fail := func(reason string) (TreeQuote, error) { q.Reason = reason; return q, ErrTreeUnavailable }
	if s == nil || s.Economy == nil || s.Minutes < 0 || s.Minutes > math.MaxInt32 || s.Coins < 0 {
		return fail("Dữ liệu cây trồng không hợp lệ")
	}
	q.Day = careDay(s.Minutes)
	q.CoinsBefore = s.Coins
	q.CoinsAfter = s.Coins
	id := req.Species
	if req.Action == TreeMove || req.Action == TreeReturn {
		v, ok := s.TreeViewAt(req.FromCell)
		if !ok || req.TreeID == 0 || v.ID != req.TreeID || req.Species != "" && req.Species != v.Species {
			return fail("Cây đã đổi")
		}
		q.Tree = v
		id = v.Species
	}
	sp, ok := treeSpecies(id)
	if !ok {
		return fail("Loài cây không hợp lệ")
	}
	q.Species = sp
	q.UnitPrice = s.CoinScale(sp.UnitPrice)
	q.Species.UnitPrice = q.UnitPrice
	q.StockBefore = s.TreeStock(id)
	q.StockAfter = q.StockBefore
	spec, _ := c.Active().Trees.Lookup(id)
	q.Root = profileOf(spec).Root
	if q.StockBefore < 0 || q.StockBefore > MaxTreeStock {
		return fail("Kho giống không hợp lệ")
	}
	switch req.Action {
	case TreeBuy:
		if !s.InTown() || s.InInterior() || s.NearbyTownService() != "seed_shop" || s.NearbyVenue() != "seed-house" {
			return fail("Đứng trước quầy cô Liên")
		}
		q.Venue = s.NearbyVenue()
		if req.Quantity < 1 || req.Quantity > MaxTreeStock-q.StockBefore || req.Quantity > s.Coins/q.UnitPrice || s.Economy.TransactionSeq == math.MaxUint64 {
			return fail("Thiếu xu hoặc kho giống đã đầy")
		}
		q.Total = req.Quantity * q.UnitPrice
		q.CoinsAfter -= q.Total
		q.StockAfter += req.Quantity
	case TreePlace:
		if s.InTown() || s.InInterior() || req.Quantity != 0 || req.TreeID != 0 || q.StockBefore < 1 || s.treeNextID() == math.MaxUint64 || !s.canPlantTreeTimer(sp) {
			return fail("Không thể trồng cây này")
		}
		o := s.newPlantedTree(sp, req.ToCell)
		if why := s.treePlacementReason(o, -1); why != "" {
			return fail(why)
		}
		q.StockAfter--
		q.Tree, _ = s.treeView(o)
		q.Tree.CanReturn = q.StockAfter < MaxTreeStock
	case TreeMove:
		if s.InTown() || s.InInterior() || req.Quantity != 0 || req.ToCell == req.FromCell {
			return fail("Chọn chỗ mới ở nông trại")
		}
		i := s.Index(req.FromCell)
		o := s.Objects[i]
		o.Foot = req.ToCell
		if why := s.treePlacementReason(o, i); why != "" {
			return fail(why)
		}
	case TreeReturn:
		if s.InTown() || s.InInterior() || req.Quantity != 0 || !q.Tree.CanReturn {
			return fail("Chỉ thu hồi cây trong ngày trồng, chưa chặt")
		}
		q.StockAfter++
	default:
		return fail("Thao tác không hợp lệ")
	}
	q.Ready = true
	return q, nil
}
func (s *State) newPlantedTree(sp TreeSpecies, p Cell) Object {
	day := careDay(s.Minutes)
	meta := &PlantedTreeMeta{ID: s.treeNextID() + 1, PlantedMinute: s.Minutes, MidDawn: day + (sp.GrowDays+1)/2, MatureDawn: day + sp.GrowDays}
	if s.RealtimeRules != nil {
		total := s.TreeGrowMinutes(sp.ID)
		meta.MidMinute = s.Minutes + (total+1)/2 + 1
		meta.MatureMinute = s.Minutes + total + 1
	}
	return Object{Kind: sp.Kind, Foot: p, TypeID: sp.ID, PlantedTree: meta}
}

func (s *State) BeginTreeAction(req TreeActionRequest) (*TreeTicket, error) {
	q, err := s.QuoteTreeAction(req)
	if err != nil {
		return nil, err
	}
	return &TreeTicket{&treeIntent{owner: s, marker: s.Forestry, economy: s.Economy, zoneEpoch: s.treeZoneEpoch, epoch: s.structureEpoch, seq: s.Economy.TransactionSeq, nextID: s.treeNextID(), quote: q}}, nil
}

func (s *State) CommitTreeAction(t *TreeTicket) (TreeActionResult, error) {
	if s == nil || t == nil || t.intent == nil || t.intent.owner != s || t.intent.used {
		return TreeActionResult{}, ErrTreeStale
	}
	i := t.intent
	i.used = true
	if s.Forestry != i.marker || s.Economy != i.economy || s.treeZoneEpoch != i.zoneEpoch || s.structureEpoch != i.epoch || s.Economy.TransactionSeq != i.seq || s.treeNextID() != i.nextID {
		return TreeActionResult{}, ErrTreeStale
	}
	q, err := s.QuoteTreeAction(i.quote.Request)
	// Placement preview exposes absolute planned timestamps; moving the clock
	// within the same day must not expire a quote or change its agreed dawns.
	if q.Request.Action == TreePlace {
		q.Tree.PlantedMinute = i.quote.Tree.PlantedMinute
		q.Tree.MidMinute, q.Tree.MatureMinute = i.quote.Tree.MidMinute, i.quote.Tree.MatureMinute
	}
	if err != nil || q != i.quote {
		return TreeActionResult{}, ErrTreeStale
	}
	req := q.Request
	result := TreeActionResult{Quote: q, Tree: q.Tree}
	switch req.Action {
	case TreeBuy:
		s.Coins = q.CoinsAfter
		s.Economy.TransactionSeq++
	case TreePlace:
		o := s.newPlantedTree(q.Species, req.ToCell)
		if why := s.place(o, -1, true, true); why != "" {
			return TreeActionResult{}, ErrTreeStale
		}
		result.Tree, _ = s.treeView(o)
	case TreeMove:
		index := s.Index(req.FromCell)
		o := s.Objects[index]
		o.Foot = req.ToCell
		if why := s.place(o, index, true, true); why != "" {
			return TreeActionResult{}, ErrTreeStale
		}
		result.Tree, _ = s.treeView(o)
	case TreeReturn:
		s.detachObject(s.Index(req.FromCell))
	}
	if req.Action != TreeMove {
		if s.Forestry == nil {
			s.Forestry = &ForestryState{}
		}
		if s.Forestry.Stock == nil {
			s.Forestry.Stock = make(map[string]int)
		}
		if q.StockAfter == 0 {
			delete(s.Forestry.Stock, q.Species.ID)
		} else {
			s.Forestry.Stock[q.Species.ID] = q.StockAfter
		}
		if req.Action == TreePlace {
			s.Forestry.NextTreeID = result.Tree.ID
		}
		s.setZoneVersion()
	}
	if req.Action == TreePlace {
		// Recompute the result after consuming typed stock, so a full seed
		// ledger correctly reports the newly available same-day return slot.
		result.Tree, _ = s.TreeView(result.Tree.ID)
	}
	return result, nil
}

// Use the existing common placement policy on an isolated spatial snapshot.
// Keep custom pasture service/gates/anchors free even if another valid
// path exists. Preview must not populate shared caches or spend resources.
func (s *State) treePlacementReason(o Object, moving int) string {
	if !o.Foot.Valid() || Land(o.Foot) != Grass {
		return "Chỉ trồng cây trên cỏ"
	}
	trial := *s
	trial.Objects = append([]Object(nil), s.Objects...)
	trial.penLayout = penLayoutCache{}
	prior := make(map[int]PenStatus)
	for index, p := range trial.Objects {
		if !p.IsCustomPen() {
			continue
		}
		v, ok := trial.PenStatusAt(index)
		if !ok {
			continue
		}
		prior[index] = v
		for _, cells := range [][]Cell{v.Region, v.Gates, v.ServiceLane, v.TroughCells, v.Anchors} {
			for _, cell := range cells {
				if cell == o.Foot {
					return "Chừa khoảng trống và lối đi chuồng"
				}
			}
		}
	}
	if why := trial.place(o, moving, true, true); why != "" {
		return why
	}
	for index, old := range prior {
		next, ok := trial.PenStatusAt(index)
		if !ok || old.PenLayoutValid() && (!next.PenLayoutValid() || next.Capacity < old.Capacity || next.AnchorCapacity < old.AnchorCapacity) {
			return "Chừa khoảng trống và lối đi chuồng"
		}
	}
	return ""
}

// Existing physical wood drops and axe upgrades remain the only harvesting
// path. A targeted root itself is excluded from the continuous contact sweep.
func (s *State) canReachPlantedTree(i int) bool {
	if s.InTown() || s.InInterior() || !s.Fits(s.Player) {
		return false
	}
	o := s.Objects[i]
	target := o.Anchor()
	dist := math.Sqrt(world.Dist2(s.Player, target))
	if math.IsNaN(dist) || dist > 28 {
		return false
	}
	for n, j := max(1, int(math.Ceil(dist))), 0; j <= n; j++ {
		v := s.Player.Add(target.Sub(s.Player).Scale(float64(j) / float64(n)))
		a := PlayerContactPoints(v)
		if !s.freeBoundsExceptObjectAndSurface(a[0].X, a[2].X, a[0].Y, a[2].Y, currentGround, "", i) {
			return false
		}
	}
	return true
}
