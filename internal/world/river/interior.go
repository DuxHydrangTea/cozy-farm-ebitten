package river

import (
	"errors"
	"fmt"
	"image"
	"maps"
	"math"
	"reflect"
	"slices"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
)

// The protected singleton farmhouse has one identity independent of its
// current outdoor Foot. The sole wallet, produce bag and outdoor build stock
// remain on State. This keyed furnishing stock is the interior build-stock
// extension, never a second currency, produce inventory or save.
const MainHouseInteriorID = "main-house"
const InteriorSaveVersion = 3
const interiorMaxPlacements = 12 * 10 * 16
const interiorStockLimit = ledgerLimit

type InteriorPlacement struct {
	ID    uint64 `json:"id"`
	Decor string `json:"decor"`
	X     int    `json:"x"`
	Y     int    `json:"y"`
}
type InteriorVisit struct {
	Position world.Vec `json:"position"`
}
type HouseInterior struct {
	HouseID         string              `json:"house_id"`
	RoomID          string              `json:"room_id"`
	Stock           map[string]int      `json:"stock"`
	Placements      []InteriorPlacement `json:"placements,omitempty"`
	NextPlacementID uint64              `json:"next_placement_id,omitempty"`
	Visit           *InteriorVisit      `json:"visit,omitempty"`
}

func ActiveInteriorRoom() *rc.InteriorRoom {
	d := rc.Active().Interior
	if d == nil {
		return nil
	}
	return d.Room
}
func (s *State) InInterior() bool { return s != nil && s.Interior != nil && s.Interior.Visit != nil }
func (s *State) InteriorPosition() world.Vec {
	if !s.InInterior() {
		return world.Vec{}
	}
	return s.Interior.Visit.Position
}
func (s *State) InteriorStock(id string) int {
	if s == nil || s.Interior == nil {
		return 0
	}
	return s.Interior.Stock[id]
}
func (s *State) InteriorPlacements() []InteriorPlacement {
	if s == nil || s.Interior == nil {
		return nil
	}
	return slices.Clone(s.Interior.Placements)
}
func interiorDoor(r *rc.InteriorRoom) world.Vec {
	return world.Vec{X: float64(r.Door[0]), Y: float64(r.Door[1])}
}

// requiredZoneVersion is the single durable-feature downgrade gate. Add
// future feature cases in descending version order, based on actual durable
// state, never on the incoming version number alone. Travel/exit must use
// the same selector as validation so older writers cannot erase progress.
func (s *State) requiredZoneVersion() int {
	switch {
	case s.UnitEconomy:
		return UnitEconomySaveVersion
	case s.LivestockLifecycle:
		return LivestockSaveVersion
	case s.Realtime != nil || s.RealtimeRules != nil:
		return RealtimeSaveVersion
	case s.Hives != nil:
		return HiveSaveVersion
	case s.Forestry != nil:
		return ForestrySaveVersion
	case s.Silo != nil || s.Warehouse != nil:
		return BuildExpandSaveVersion
	case s.hasPenState():
		return PenSaveVersion
	case s.CommunityGarden != nil:
		return GardenSaveVersion
	case s.Economy != nil && s.Economy.Affinity != nil:
		return AffinitySaveVersion
	case s.Interior != nil:
		return InteriorSaveVersion
	case s.InTown():
		return 2
	default:
		return 1
	}
}
func (s *State) setZoneVersion() { s.Version = s.requiredZoneVersion() }
func (s *State) houseInteriorReturn() (world.Vec, bool) {
	if s == nil || len(s.Objects) < 3 || s.Objects[0].Kind != House {
		return world.Vec{}, false
	}
	door := s.Objects[0].Door()
	v := s.doorApproach(door)
	return v, door.Valid() && s.contactsFree(v, v) && s.farmRoutes(v, false) == ""
}
func (s *State) NearInteriorEntrance() bool {
	return s != nil && s.NearInteriorEntranceAt(s.Player)
}

// NearInteriorEntranceAt checks the same outdoor geometry at explicit feet,
// without changing the persisted player position or copying State.
func (s *State) NearInteriorEntranceAt(position world.Vec) bool {
	if s == nil || s.InTown() || s.InInterior() || ActiveInteriorRoom() == nil || len(s.Objects) < 3 || s.Objects[0].Kind != House {
		return false
	}
	// Enter only on the actual outdoor doorstep. Adjacent intended sleep
	// remains the original interaction; this new action cannot skip dawn.
	return Locate(position) == s.Objects[0].Door() && s.contactsFree(position, position)
}
func (s *State) EnterInterior() bool {
	if !s.NearInteriorEntrance() || s.collectionWriting {
		return false
	}
	room := ActiveInteriorRoom()
	v, ok := s.houseInteriorReturn()
	if !ok {
		return false
	}
	p := s.Interior
	if p == nil {
		p = &HouseInterior{HouseID: MainHouseInteriorID, RoomID: room.ID, Stock: map[string]int{}}
		for _, st := range room.Starter {
			p.NextPlacementID++
			o := InteriorPlacement{ID: p.NextPlacementID, Decor: st.Decor, X: st.At[0], Y: st.At[1]}
			if !validInteriorPlacement(room, o, p.Placements) {
				return false
			}
			p.Placements = append(p.Placements, o)
		}
	}
	if p.HouseID != MainHouseInteriorID || p.RoomID != room.ID || !interiorRoutes(room, p.Placements, interiorDoor(room)) {
		return false
	}
	q := cloneInterior(p)
	q.Visit = &InteriorVisit{Position: interiorDoor(room)}
	s.Interior = q
	s.Player = v
	s.treeZoneEpoch++
	s.setZoneVersion()
	return true
}
func (s *State) NearInteriorExit() bool {
	room := ActiveInteriorRoom()
	if room == nil || !s.InInterior() {
		return false
	}
	return interiorNearExit(room, s.Interior.Placements, s.InteriorPosition())
}

// Shared native portal reach; MMO and local indoor navigation must use
// precisely the same distance and swept path.
func interiorNearExit(room *rc.InteriorRoom, placements []InteriorPlacement, v world.Vec) bool {
	if room == nil {
		return false
	}
	d := interiorDoor(room)
	return world.Dist2(v, d) <= 12*12 && interiorEdge(room, placements, v, d)
}
func (s *State) LeaveInterior() bool {
	if !s.NearInteriorExit() || s.collectionWriting {
		return false
	}
	v, ok := s.houseInteriorReturn()
	if !ok {
		return false
	}
	q := cloneInterior(s.Interior)
	q.Visit = nil
	s.Interior = q
	s.Player = v
	s.treeZoneEpoch++
	s.setZoneVersion()
	return true
}
func cloneInterior(p *HouseInterior) *HouseInterior {
	if p == nil {
		return nil
	}
	q := *p
	q.Stock = maps.Clone(p.Stock)
	q.Placements = slices.Clone(p.Placements)
	if p.Visit != nil {
		v := *p.Visit
		q.Visit = &v
	}
	return &q
}
func interiorArtRect(d rc.InteriorDecor, p InteriorPlacement) image.Rectangle {
	return image.Rect(p.X-d.Art.Pivot[0], p.Y-d.Art.Pivot[1], p.X-d.Art.Pivot[0]+d.Art.Source[2], p.Y-d.Art.Pivot[1]+d.Art.Source[3])
}
func interiorFoot(d rc.InteriorDecor, p InteriorPlacement) image.Rectangle {
	return rc.InteriorRect(d.Foot).Add(image.Pt(p.X, p.Y))
}
func InteriorPlacementFoot(p InteriorPlacement) (image.Rectangle, bool) {
	r := ActiveInteriorRoom()
	d, ok := r.Find(p.Decor)
	if !ok {
		return image.Rectangle{}, false
	}
	return interiorFoot(d, p), true
}
func (s *State) InteriorCollisionRects(yield func(image.Rectangle) bool) {
	if s == nil || s.Interior == nil {
		return
	}
	room := ActiveInteriorRoom()
	if room == nil {
		return
	}
	walk := rc.InteriorRect(room.Walk)
	for _, b := range []image.Rectangle{
		image.Rect(0, 0, room.Size[0], walk.Min.Y), image.Rect(0, walk.Max.Y, room.Size[0], room.Size[1]),
		image.Rect(0, walk.Min.Y, walk.Min.X, walk.Max.Y), image.Rect(walk.Max.X, walk.Min.Y, room.Size[0], walk.Max.Y),
	} {
		if !b.Empty() && !yield(b) {
			return
		}
	}
	for _, p := range s.Interior.Placements {
		if d, ok := room.Find(p.Decor); ok && !yield(interiorFoot(d, p)) {
			return
		}
	}
}
func interiorSweep(room *rc.InteriorRoom, placements []InteriorPlacement, a, b world.Vec) bool {
	if room == nil {
		return false
	}
	sole := currentSole()
	l, rr := min(a.X, b.X)+float64(sole.Left), max(a.X, b.X)+float64(sole.Right)
	t, bb := min(a.Y, b.Y)+float64(sole.Top), max(a.Y, b.Y)+float64(sole.Bottom)
	walk := rc.InteriorRect(room.Walk)
	if !(l >= float64(walk.Min.X) && rr < float64(walk.Max.X) && t >= float64(walk.Min.Y) && bb < float64(walk.Max.Y)) {
		return false
	}
	for _, p := range placements {
		d, ok := room.Find(p.Decor)
		if !ok {
			return false
		}
		f := interiorFoot(d, p)
		if l < float64(f.Max.X) && rr >= float64(f.Min.X) && t < float64(f.Max.Y) && bb >= float64(f.Min.Y) {
			return false
		}
	}
	return true
}
func interiorEdge(room *rc.InteriorRoom, p []InteriorPlacement, a, b world.Vec) bool {
	if a.X == b.X || a.Y == b.Y {
		return interiorSweep(room, p, a, b)
	}
	k := world.Vec{X: b.X, Y: a.Y}
	if interiorSweep(room, p, a, k) && interiorSweep(room, p, k, b) {
		return true
	}
	k = world.Vec{X: a.X, Y: b.Y}
	return interiorSweep(room, p, a, k) && interiorSweep(room, p, k, b)
}
func (s *State) InteriorFits(v world.Vec) bool {
	return s.InInterior() && interiorSweep(ActiveInteriorRoom(), s.Interior.Placements, v, v)
}
func (s *State) MoveInterior(dx, dy float64) {
	if !s.InInterior() || s.collectionWriting {
		return
	}
	room, p := ActiveInteriorRoom(), s.Interior
	v := p.Visit.Position
	q := v
	q.X += dx
	if interiorSweep(room, p.Placements, v, q) {
		v = q
	}
	q = v
	q.Y += dy
	if interiorSweep(room, p.Placements, v, q) {
		v = q
	}
	p.Visit.Position = v
}
func validInteriorPlacement(room *rc.InteriorRoom, p InteriorPlacement, placements []InteriorPlacement) bool {
	d, ok := room.Find(p.Decor)
	if !ok || p.ID == 0 || p.X < 0 || p.Y < 0 || p.X >= room.Size[0] || p.Y >= room.Size[1] || p.X%d.Step != 0 || p.Y%d.Step != 0 {
		return false
	}
	f := interiorFoot(d, p)
	if f.Empty() || !f.In(rc.InteriorRect(room.Walk)) || f.Overlaps(rc.InteriorRect(room.DoorClear)) || !interiorArtRect(d, p).In(image.Rect(0, 0, room.Size[0], room.Size[1])) {
		return false
	}
	for _, o := range placements {
		if o.ID == p.ID {
			continue
		}
		od, ok := room.Find(o.Decor)
		if !ok || f.Overlaps(interiorFoot(od, o)) {
			return false
		}
	}
	return true
}

// The same swept sole as MoveInterior builds a 4px navigation lattice.
// Placement/validation invokes it, not every frame. Door and every authored
// interaction are exact lattice vertices; fractional feet must connect to a
// nearby visited vertex via the same swept geometry.
func interiorRoutes(room *rc.InteriorRoom, p []InteriorPlacement, player world.Vec) bool {
	if room == nil {
		return false
	}
	door := interiorDoor(room)
	if !interiorSweep(room, p, door, door) || !interiorSweep(room, p, player, player) {
		return false
	}
	const step = 4
	width, height := room.Size[0]/step, room.Size[1]/step
	seen := make([]bool, width*height)
	start := image.Pt(int(door.X)/step, int(door.Y)/step)
	valid := func(x image.Point) bool { return x.X >= 0 && x.X < width && x.Y >= 0 && x.Y < height }
	id := func(x image.Point) int { return x.Y*width + x.X }
	vec := func(x image.Point) world.Vec { return world.Vec{X: float64(x.X * step), Y: float64(x.Y * step)} }
	q := []image.Point{start}
	seen[id(start)] = true
	for i := 0; i < len(q); i++ {
		a := q[i]
		for _, d := range []image.Point{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}} {
			b := a.Add(d)
			if valid(b) && !seen[id(b)] && interiorSweep(room, p, vec(a), vec(b)) {
				seen[id(b)] = true
				q = append(q, b)
			}
		}
	}
	reaches := func(v world.Vec) bool {
		if !interiorSweep(room, p, v, v) {
			return false
		}
		at := image.Pt(int(math.Floor(v.X/step)), int(math.Floor(v.Y/step)))
		for y := at.Y - 1; y <= at.Y+2; y++ {
			for x := at.X - 1; x <= at.X+2; x++ {
				b := image.Pt(x, y)
				if valid(b) && seen[id(b)] && world.Dist2(v, vec(b)) <= 64 && interiorEdge(room, p, v, vec(b)) {
					return true
				}
			}
		}
		return false
	}
	if !reaches(player) {
		return false
	}
	for _, o := range p {
		d, ok := room.Find(o.Decor)
		if !ok {
			return false
		}
		if d.Approach != nil && !reaches(world.Vec{X: float64(o.X + (*d.Approach)[0]), Y: float64(o.Y + (*d.Approach)[1])}) {
			return false
		}
	}
	return true
}
func (s *State) validateInterior(loading bool) error {
	p := s.Interior
	if p == nil {
		return nil
	}
	room := ActiveInteriorRoom()
	if room == nil {
		return errors.New("thiếu cấu hình nội thất đã kiểm chứng; không ghi đè bản lưu")
	}
	if p.HouseID != MainHouseInteriorID || p.RoomID != room.ID || p.Stock == nil || len(p.Placements) > interiorMaxPlacements || !s.validZoneVersion() || p.Visit != nil && s.InTown() {
		return errors.New("dữ liệu nhà ở không hợp lệ")
	}
	for k, n := range p.Stock {
		if _, ok := room.Find(k); !ok || n < 0 || n > interiorStockLimit {
			return errors.New("kho nội thất không hợp lệ")
		}
	}
	ids := map[uint64]bool{}
	for _, o := range p.Placements {
		if o.ID == 0 || ids[o.ID] || o.ID > p.NextPlacementID || !validInteriorPlacement(room, o, p.Placements) {
			return errors.New("vị trí nội thất không hợp lệ")
		}
		ids[o.ID] = true
	}
	if !interiorRoutes(room, p.Placements, interiorDoor(room)) {
		return errors.New("nội thất chắn cửa hoặc điểm tương tác")
	}
	if p.Visit != nil {
		if !interiorRoutes(room, p.Placements, p.Visit.Position) {
			if !loading {
				return errors.New("vị trí người chơi trong nhà không hợp lệ")
			}
			p.Visit.Position = interiorDoor(room)
		}
		v, ok := s.houseInteriorReturn()
		if !ok {
			return errors.New("không có lối trở về cửa nhà")
		}
		if loading {
			s.Player = v
		} else if s.Player != v {
			return errors.New("điểm trở về nhà đã đổi")
		}
	}
	return nil
}

type InteriorOperation uint8

const (
	InteriorBuy InteriorOperation = iota + 1
	InteriorPlace
	InteriorMove
	InteriorReclaim
)

type InteriorRequest struct {
	Operation   InteriorOperation
	Decor       string
	PlacementID uint64
	X, Y        int
}
type InteriorQuote struct {
	Request                        InteriorRequest
	Placement                      InteriorPlacement
	Price, StockBefore, StockAfter int
}
type InteriorTicket struct{ intent *interiorIntent }
type interiorIntent struct {
	owner   *State
	before  *HouseInterior // deep snapshot, not alias
	epoch   *HouseInterior
	seq     uint64
	quote   InteriorQuote
	after   *HouseInterior
	economy *EconomyTicket
	used    bool
}

var (
	ErrInteriorUnavailable = errors.New("hãy vào nhà")
	ErrInteriorInvalid     = errors.New("vị trí hoặc loại đồ không hợp lệ")
	ErrInteriorBlocked     = errors.New("đồ chắn lối đi hoặc điểm tương tác")
	ErrInteriorStock       = errors.New("kho nội thất thiếu hoặc đầy")
	ErrInteriorStale       = errors.New("phiếu nội thất đã thay đổi")
)

func (t *InteriorTicket) Quote() InteriorQuote {
	if t == nil || t.intent == nil {
		return InteriorQuote{}
	}
	return t.intent.quote
}
func (t *InteriorTicket) Cancel() {
	if t != nil && t.intent != nil {
		t.intent.used = true
		t.intent.economy.Cancel()
	}
}
func (s *State) PreviewInterior(req InteriorRequest) (*InteriorTicket, error) {
	if s != nil && s.collectionWriting {
		return nil, ErrCollectionBusy
	}
	if !s.InInterior() || s.InTown() || s.Economy == nil || s.Economy.TransactionSeq == ^uint64(0) {
		return nil, ErrInteriorUnavailable
	}
	room := ActiveInteriorRoom()
	if room == nil {
		return nil, ErrInteriorUnavailable
	}
	p := s.Interior
	if p.Stock == nil {
		return nil, ErrInteriorInvalid
	}
	q := cloneInterior(p)
	quote := InteriorQuote{Request: req}
	var econ *EconomyTicket
	switch req.Operation {
	case InteriorBuy, InteriorPlace:
		d, ok := room.Find(req.Decor)
		if !ok || req.PlacementID != 0 {
			return nil, ErrInteriorInvalid
		}
		quote.StockBefore = q.Stock[d.ID]
		if req.Operation == InteriorBuy {
			if req.X != 0 || req.Y != 0 {
				return nil, ErrInteriorInvalid
			}
			if quote.StockBefore < 0 || quote.StockBefore >= interiorStockLimit {
				return nil, ErrInteriorStock
			}
			quote.StockAfter = quote.StockBefore + 1
			quote.Price = s.CoinScale(d.Price)
			var err error
			econ, err = s.PreviewEconomyTransaction(EconomyTransaction{CoinDelta: -quote.Price, EventKind: EventTransaction, SourceID: "interior:buy:" + d.ID})
			if err != nil {
				return nil, err
			}
		} else {
			if quote.StockBefore <= 0 || len(q.Placements) >= interiorMaxPlacements || q.NextPlacementID == ^uint64(0) {
				return nil, ErrInteriorStock
			}
			quote.StockAfter = quote.StockBefore - 1
			q.NextPlacementID++
			quote.Placement = InteriorPlacement{ID: q.NextPlacementID, Decor: d.ID, X: req.X, Y: req.Y}
			q.Placements = append(q.Placements, quote.Placement)
		}
		q.Stock[d.ID] = quote.StockAfter
	case InteriorMove, InteriorReclaim:
		i := slices.IndexFunc(q.Placements, func(v InteriorPlacement) bool { return v.ID == req.PlacementID })
		if i < 0 || req.Decor != "" {
			return nil, ErrInteriorInvalid
		}
		o := q.Placements[i]
		quote.Placement = o
		quote.StockBefore = q.Stock[o.Decor]
		quote.StockAfter = quote.StockBefore
		if req.Operation == InteriorMove {
			if o.X == req.X && o.Y == req.Y {
				return nil, ErrInteriorInvalid
			}
			o.X, o.Y = req.X, req.Y
			q.Placements[i] = o
			quote.Placement = o
		} else {
			if req.X != 0 || req.Y != 0 {
				return nil, ErrInteriorInvalid
			}
			if quote.StockBefore < 0 || quote.StockBefore >= interiorStockLimit {
				return nil, ErrInteriorStock
			}
			quote.StockAfter++
			q.Stock[o.Decor] = quote.StockAfter
			q.Placements = slices.Delete(q.Placements, i, i+1)
		}
	default:
		return nil, ErrInteriorInvalid
	}
	if req.Operation == InteriorPlace || req.Operation == InteriorMove {
		if !validInteriorPlacement(room, quote.Placement, q.Placements) {
			return nil, ErrInteriorInvalid
		}
		if !interiorRoutes(room, q.Placements, q.Visit.Position) {
			return nil, ErrInteriorBlocked
		}
	}
	return &InteriorTicket{&interiorIntent{owner: s, before: cloneInterior(p), epoch: p, seq: s.Economy.TransactionSeq, quote: quote, after: q, economy: econ}}, nil
}
func (s *State) CommitInterior(t *InteriorTicket) (EconomyEvent, error) {
	if s != nil && s.collectionWriting {
		return EconomyEvent{}, ErrCollectionBusy
	}
	if t == nil || t.intent == nil || t.intent.used || t.intent.owner != s {
		return EconomyEvent{}, ErrInteriorStale
	}
	i := t.intent
	i.used = true
	if !s.InInterior() || s.Interior != i.epoch || s.Economy == nil || s.Economy.TransactionSeq != i.seq || !reflect.DeepEqual(s.Interior, i.before) {
		return EconomyEvent{}, ErrInteriorStale
	}
	fresh, err := s.PreviewInterior(i.quote.Request)
	if err != nil || fresh.Quote() != i.quote || !reflect.DeepEqual(fresh.intent.after, i.after) {
		return EconomyEvent{}, ErrInteriorStale
	}
	event := EconomyEvent{}
	if i.economy != nil {
		event, err = s.CommitEconomyTransaction(i.economy)
		if err != nil {
			return EconomyEvent{}, err
		}
	} else {
		// These actions move only the interior stock ledger. No artificial
		// FarmItem/currency change or dummy B0 transaction: a committed stable
		// placement event shares the canonical monotonically increasing sequence.
		kind := EventTransaction
		if i.quote.Request.Operation == InteriorPlace {
			kind = EventDecorPlaced
		}
		s.Economy.TransactionSeq++
		event = EconomyEvent{Sequence: s.Economy.TransactionSeq, Minute: s.Minutes, Transaction: EconomyTransaction{EventKind: kind, SourceID: fmt.Sprintf("interior:%d:%s:%d", i.quote.Request.Operation, i.quote.Placement.Decor, i.quote.Placement.ID)}}
	}
	s.Interior = i.after
	return event, nil
}
