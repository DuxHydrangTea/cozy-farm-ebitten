package river

import (
	"reflect"

	"cozyfarm.local/golang/internal/world"
)

type BuildingReturnStatus uint8

const (
	BuildingReturnNoTarget BuildingReturnStatus = iota
	BuildingReturnProtected
	BuildingReturnHasPayload
	BuildingReturnStockFull
	BuildingReturnReady
	BuildingReturnStale
	BuildingReturnDone
)

// BuildingReturnQuote is transient consent for one exact farm, footprint,
// aimed cell and placement epoch. Neither it nor the epoch is saved.
type BuildingReturnQuote struct {
	farm                         *State
	epoch                        uint64
	player                       world.Vec
	target, foot                 Cell
	kind                         Kind
	index, subRow, subCol, stock int
	penID                        uint64
	siloReserve, siloCapacity    int
	siloAuto                     bool
	warehouse                    WarehouseReturnView
}

func (q BuildingReturnQuote) Kind() Kind { return q.kind }

func optionalReturnBuilding(k Kind) bool {
	switch k {
	case Barn, Coop, Glass, Mill, Windmill, Stall, Silo, Shed:
		return true
	}
	return false
}

// Clear only spatial identity, not payload. If Object gains initialized
// metadata later, the zero check rejects instead of silently destroying it.
// An allocated but empty herd carries no animals.
func optionalBuildingHasKnownPayload(o Object) bool {
	return !returnablePenIdentity(o) || len(o.Herd) != 0 || o.Feed != 0 || o.LegacyGoods != 0 ||
		o.Stored != 0 || o.Work != 0 || o.Level != 0 || o.Processing != nil && len(o.Processing.Jobs) > 0
}

// A valid, empty tier-one pen may be returned; its ID is retired and the
// high-water mark remains in State. A paid upgrade must never become a
// generic tier-one stock item, even if the player has emptied its payload.
func returnablePenIdentity(o Object) bool {
	return o.Pen == nil || o.Kind.Pen() && o.Pen.ID != 0 && o.Pen.Schema == PenMetaSchema &&
		o.Pen.Level == 1 && PenLevelCapacity(o.Pen.Mode, o.Pen.Level) == 4
}

func returnPenID(o Object) uint64 {
	if o.Pen != nil {
		return o.Pen.ID
	}
	return 0
}

func emptyOptionalBuilding(o Object, states ...*State) bool {
	if optionalBuildingHasKnownPayload(o) {
		return false
	}
	if o.Processing != nil {
		if !o.timedProcessingStation() || !o.Processing.Valid(states...) {
			return false
		}
		o.Processing = nil // idle identity may be retired; global counter never rewinds
	}
	if o.Kind == Shed {
		if o.WarehouseID == 0 || o.WarehouseLevel != 1 {
			return false
		}
		o.WarehouseID, o.WarehouseLevel = 0, 0
	}
	o.Pen = nil // only validated, empty tier-one identities reach this point
	o.Kind, o.Foot, o.SubRow, o.SubCol = 0, Cell{}, 0, 0
	if len(o.Herd) == 0 {
		o.Herd = nil
	}
	return reflect.ValueOf(o).IsZero()
}

func (s *State) PreviewBuildingReturn(p Cell) (BuildingReturnQuote, BuildingReturnStatus) {
	if s == nil || s.InTown() || s.InInterior() {
		return BuildingReturnQuote{}, BuildingReturnNoTarget
	}
	i := s.Index(p)
	if i < 0 || i >= len(s.Objects) {
		return BuildingReturnQuote{}, BuildingReturnNoTarget
	}
	o := s.Objects[i]
	if i < 3 || !optionalReturnBuilding(o.Kind) {
		return BuildingReturnQuote{}, BuildingReturnProtected
	}
	if !o.Foot.Valid() || !o.Covers(p) || !o.OffsetOK() {
		return BuildingReturnQuote{}, BuildingReturnStale
	}
	if !emptyOptionalBuilding(o, s) || o.Kind == Silo && !s.CanReturnSilo() || o.Kind == Shed && !s.CanReturnWarehouse(i) {
		return BuildingReturnQuote{}, BuildingReturnHasPayload
	}
	stock := s.Stock[o.Kind]
	if stock < 0 || stock == int(^uint(0)>>1) {
		return BuildingReturnQuote{}, BuildingReturnStockFull
	}
	q := BuildingReturnQuote{
		farm: s, epoch: s.structureEpoch, player: s.Player, target: p, foot: o.Foot,
		kind: o.Kind, index: i, subRow: o.SubRow, subCol: o.SubCol, stock: stock, penID: returnPenID(o),
	}
	if o.Kind == Shed {
		q.warehouse = s.WarehouseReturnPreview(i)
	}
	if o.Kind == Silo && s.Silo != nil {
		q.siloReserve, q.siloCapacity, q.siloAuto = s.Silo.Rations, s.SiloCapacity(), s.Silo.Auto
	}
	return q, BuildingReturnReady
}

// BuildingReturnStillTarget is the cheap UI visibility check: no reflection
// or preview placement in Draw. Exact unpublished payload is additionally
// checked on explicit Preview/Commit and on pending simulation changes.
func (s *State) BuildingReturnStillTarget(q BuildingReturnQuote) bool {
	if s == nil || s.InTown() || s.InInterior() || q.farm != s || q.epoch != s.structureEpoch || q.player != s.Player ||
		q.index < 3 || q.index >= len(s.Objects) || s.Index(q.target) != q.index {
		return false
	}
	o := s.Objects[q.index]
	return o.Kind == q.kind && o.Foot == q.foot && o.SubRow == q.subRow && o.SubCol == q.subCol &&
		s.Stock[q.kind] == q.stock && returnPenID(o) == q.penID && !optionalBuildingHasKnownPayload(o) &&
		(o.Kind != Shed || s.WarehouseReturnPreview(q.index) == q.warehouse && s.CanReturnWarehouse(q.index)) &&
		(o.Kind != Silo || s.Silo != nil && s.Silo.Rations == q.siloReserve && s.Silo.Auto == q.siloAuto && s.SiloCapacity() == q.siloCapacity && s.CanReturnSilo())
}

func (s *State) CommitBuildingReturn(quote BuildingReturnQuote) BuildingReturnStatus {
	if s == nil || quote.farm != s || quote.epoch != s.structureEpoch || quote.player != s.Player {
		return BuildingReturnStale
	}
	current, status := s.PreviewBuildingReturn(quote.target)
	switch status {
	case BuildingReturnHasPayload, BuildingReturnStockFull:
		return status
	case BuildingReturnReady:
		if current != quote {
			return BuildingReturnStale
		}
	default:
		return BuildingReturnStale
	}
	// Removing a solid footprint cannot close an existing route; it only
	// releases those cells and removes one target entrance. Detach advances
	// the epoch, so this quote cannot reclaim a replacement on the same tile.
	s.detachObject(current.index)
	s.Stock[current.kind]++
	return BuildingReturnDone
}
