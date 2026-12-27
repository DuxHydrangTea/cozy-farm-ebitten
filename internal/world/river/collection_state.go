package river

import (
	"errors"
	"fmt"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/collection"
)

// Collection registration names never depend on translated labels or list
// position. Only existing, actually obtainable items may be registered.
var collectionCropKeys = [...]string{
	"wheat", "tomato", "carrot", "eggplant", "corn", "pumpkin", "white-carrot",
	"cabbage", "cucumber", "chili", "red-pepper", "yellow-pepper", "green-pepper",
	"watermelon", "sunflower", "garlic", "potato", "strawberry", "beetroot",
	"brown-onion", "leek", "grape", "purple-berry", "apple", "cherry", "peach",
	"pear", "red-berry",
}

type collectionRegistration struct {
	entry            collection.Entry
	item             FarmItem
	name, hint, icon string
	fixture, sprite  string
	anchor           Cell
	asset            string
	crop             [4]int
}

var collectionNatureRows = []collectionRegistration{
	natureRegistration("nature.flower-pink", "Hoa hồng", "central-cluster-a", "town.pink-bells", At(19, 18), "Outdoor decoration/Flowers.png", [4]int{0, 96, 16, 16}, collection.ObservationWindow{}),
	natureRegistration("nature.flower-blue", "Hoa xanh", "central-cluster-b", "town.blue-spikes", At(19, 29), "Outdoor decoration/Flowers.png", [4]int{64, 64, 16, 16}, collection.ObservationWindow{}),
	natureRegistration("nature.flower-purple", "Hoa tím", "meadow-gold", "town.gold-blooms", At(19, 11), "Outdoor decoration/Flowers.png", [4]int{48, 64, 16, 16}, collection.ObservationWindow{}),
	natureRegistration("nature.butterfly", "Bướm vàng", "garden-butterfly", "town.garden-butterfly", At(19, 11), "Animals/Butterfly/Butterfly.png", [4]int{0, 16, 8, 8}, collection.ObservationWindow{Start: 420, End: 1080}),
}

func natureRegistration(id, name, fixture, sprite string, anchor Cell, asset string, crop [4]int, hours collection.ObservationWindow) collectionRegistration {
	return collectionRegistration{
		entry: collection.Entry{ID: id, Category: "nature", DisplayKey: id + ".name", HintKey: "nature.town", Source: collection.Observation, ObservationID: id, Spots: []string{fixture}, Hours: hours},
		item:  -1, name: name, hint: "Quan sát ở khu cây hoa trong phố.", icon: sprite, fixture: fixture, sprite: sprite, anchor: anchor, asset: asset, crop: crop,
	}
}

type collectionRegistrationSet struct {
	all, items collection.Catalog
	byID       map[string]collectionRegistration
	byItem     map[FarmItem]collectionRegistration
	byFixture  map[string]collectionRegistration
}

func createCollectionRegistration() collectionRegistrationSet {
	reg := collectionRegistrationSet{byID: map[string]collectionRegistration{}, byItem: map[FarmItem]collectionRegistration{}, byFixture: map[string]collectionRegistration{}}
	var entries []collection.Entry
	add := func(registration collectionRegistration) {
		e := registration.entry
		if _, exists := reg.byID[e.ID]; exists {
			panic("duplicate collection entry: " + e.ID)
		}
		reg.byID[e.ID] = registration
		if e.Source == collection.Observation {
			reg.byFixture[registration.fixture] = registration
		} else {
			reg.byItem[registration.item] = registration
		}
		entries = append(entries, e)
	}
	item := func(id, group, hint string, source collection.Source, item FarmItem, category ItemCategory) {
		info, ok := FarmItemInfo(item)
		if !ok || info.Category != category || item <= 0 {
			panic("invalid collection item: " + id)
		}
		add(collectionRegistration{entry: collection.Entry{ID: id, Category: group, Source: source, ItemID: uint16(item), DisplayKey: id + ".name", HintKey: group + ".hint"}, item: item, name: info.Name, hint: hint, icon: info.IconKey})
	}
	if len(collectionCropKeys) != int(cropCount) {
		panic("collection crop IDs must be explicit")
	}
	for i, key := range collectionCropKeys {
		item("crop."+key, "crops", "Thu hoạch cây đã chín trong nông trại.", collection.Harvest, ProduceItem(Crop(i)), CategoryProduce)
	}
	item("animal.egg", "animals", "Thu sản phẩm ở chuồng vật nuôi.", collection.Animal, EggItem, CategoryAnimal)
	item("animal.milk", "animals", "Thu sản phẩm ở chuồng vật nuôi.", collection.Animal, MilkItem, CategoryAnimal)
	item("food.flour", "processed", "Nhận thành phẩm từ xưởng chế biến.", collection.Processing, FlourItem, CategoryProcessed)
	item("food.cheese", "processed", "Nhận thành phẩm từ xưởng chế biến.", collection.Processing, CheeseItem, CategoryProcessed)
	item("food.berry-jam", "processed", "Nhận thành phẩm từ xưởng chế biến.", collection.Processing, BerryJamItem, CategoryProcessed)
	item("food.fruit-juice", "processed", "Nhận thành phẩm từ xưởng chế biến.", collection.Processing, FruitJuiceItem, CategoryProcessed)
	for _, row := range []struct {
		id     string
		itemID FarmItem
	}{{"food.omelette", OmeletteItem}, {"food.bread", BreadItem}, {"food.salad", SaladItem}, {"food.fish-dish", CookedFishItem}, {"food.fruit-tart", FruitTartItem}} {
		item(row.id, "processed", "Nhận món đã nấu tại bếp.", collection.Processing, row.itemID, CategoryProcessed)
	}
	item("fish.common", "fish", "Nhận cá vừa câu tại một điểm câu hợp lệ.", collection.Fishing, CommonFishItem, CategoryFish)
	item("fish.river", "fish", "Nhận cá vừa câu tại một điểm câu hợp lệ.", collection.Fishing, RiverFishItem, CategoryFish)
	item("fish.rare", "fish", "Nhận cá vừa câu tại một điểm câu hợp lệ.", collection.Fishing, RareFishItem, CategoryFish)
	for _, e := range collectionNatureRows {
		add(e)
	}
	var err error
	reg.all, err = collection.NewCatalog(entries)
	if err != nil {
		panic(err)
	}
	for i := range entries {
		if entries[i].Source == collection.Observation {
			entries[i].Disabled = true
		}
	}
	reg.items, err = collection.NewCatalog(entries)
	if err != nil {
		panic(err)
	}
	return reg
}

var liveCollection = createCollectionRegistration()

var (
	ErrCollectionUnavailable = errors.New("collection action unavailable")
	ErrCollectionBusy        = errors.New("collection save in progress")
)

// Native readiness includes the graphics bridge's check that all four exact
// crops/loop are loaded AND the registered fixtures still match their audit.
// Partial art must not shrink the Nature denominator and award cheap medals.
func collectionFixtureRegistered(row collectionRegistration) (*rc.TownArt, bool) {
	t := &rc.Active().Town
	found := false
	for _, f := range t.Fixtures {
		if f.ID == row.fixture {
			found = f.Sprite == row.sprite && townCell(f.Cell) == row.anchor && f.Solid == ([4]int{}) && f.Approach == nil && (f.Service == "" || f.Service == "none")
			break
		}
	}
	if !found {
		return nil, false
	}
	for i := range t.Art {
		a := &t.Art[i]
		if a.ID != row.sprite {
			continue
		}
		if a.Asset != row.asset || a.Source != row.crop || len(a.Solids) != 0 {
			return nil, false
		}
		if row.fixture == "garden-butterfly" {
			l := a.Loop
			if l == nil || l.Asset != row.asset || l.Source != row.crop || l.Frames != 2 || l.Stride != ([2]int{8, 0}) || l.HoldTicks != 9 || l.VisibleMinutes == nil || *l.VisibleMinutes != ([2]int{420, 1080}) {
				return nil, false
			}
		} else if a.Loop != nil {
			return nil, false
		}
		return a, true
	}
	return nil, false
}

func collectionNatureEnabled(assetReady bool) bool {
	if !assetReady {
		return false
	}
	for _, r := range collectionNatureRows {
		if _, ok := collectionFixtureRegistered(r); !ok {
			return false
		}
	}
	return true
}

func collectionCatalog(natureReady bool) collection.Catalog {
	if collectionNatureEnabled(natureReady) {
		return liveCollection.all
	}
	return liveCollection.items
}

func (s *State) collectionSnapshot() collection.State {
	if s.Collection == nil {
		if s.UnitEconomyActive() {
			return collection.State{Schema: collection.UnitSchemaVersion}
		}
		return collection.State{}
	}
	return *s.Collection
}

func (s *State) validateCollectionState() error {
	if s.Collection == nil {
		return nil
	}
	schema := collection.SchemaVersion
	if s.UnitEconomyActive() {
		schema = collection.UnitSchemaVersion
	}
	if s.Collection.Schema != schema || s.Collection.LastMinute > s.Minutes || s.Collection.HistoricalDisplayDay != 0 && (s.RealtimeRules == nil || s.Realtime == nil || s.Version != RealtimeSaveVersion && s.Version != LivestockSaveVersion && !s.UnitEconomyActive() || s.Collection.HistoricalDisplayDay > s.Minutes/Day+2) {
		return collection.ErrState
	}
	return liveCollection.all.ValidateState(*s.Collection)
}

// MigrateUnitCollection runs on a detached, already-marked V12 State. The
// old journal's quantity denotes physical units acquired, so known acquired
// item IDs are converted by the same factor as actual stock. Unique discovery
// counts, claimed status and chronology are never scaled. Stable unknown IDs
// are retained as-is, since their old unit meaning cannot be inferred.
func (s *State) MigrateUnitCollection() error {
	if s == nil || !s.UnitEconomyActive() {
		return collection.ErrState
	}
	if s.Collection == nil {
		return nil
	}
	if err := liveCollection.all.ValidateState(*s.Collection); err != nil {
		return err
	}
	next, err := s.Collection.MigrateUnits(func(id string) uint64 {
		row, ok := liveCollection.byID[id]
		if !ok || row.item < 0 {
			return 1
		}
		n := s.ItemYield(row.item)
		if n < 1 {
			return 0
		}
		return uint64(n)
	})
	if err != nil {
		return err
	}
	old := s.Collection
	s.Collection = &next
	if err = s.validateCollectionState(); err != nil {
		s.Collection = old
		return err
	}
	return nil
}

// Only trusted world producer paths use this helper. It is not an exported
// raw event consumer, cannot be fed a UI receipt, and never increments B0.
func (s *State) planCollectionAcquisition(source collection.Source, outputs []ItemAmount) (*collection.State, error) {
	if s.collectionWriting {
		return nil, ErrCollectionBusy
	}
	lines := make([]collection.Amount, 0, len(outputs))
	for _, line := range outputs {
		row, known := liveCollection.byItem[line.Item]
		if !known {
			continue
		} // Out-of-scope ingredients/materials, not discovery.
		if row.entry.Source != source || line.Quantity <= 0 {
			return nil, collection.ErrEvent
		}
		lines = append(lines, collection.Amount{ItemID: uint16(line.Item), Quantity: line.Quantity})
	}
	if len(lines) == 0 {
		return nil, nil
	}
	if err := s.validateCollectionState(); err != nil {
		return nil, err
	}
	return s.planCollectionEvent(liveCollection.items, collection.Event{Source: source, Outputs: lines})
}
func (s *State) planCollectionEvent(c collection.Catalog, e collection.Event) (*collection.State, error) {
	old := s.collectionSnapshot()
	if old.Cursor == ^uint64(0) {
		return nil, collection.ErrSequence
	}
	e.Sequence, e.Minute = old.Cursor+1, s.EconomyClock().Minute
	next, out, err := c.ApplyCommitted(old, e)
	if err != nil {
		return nil, err
	}
	if out.Duplicate {
		return nil, collection.ErrSequence
	}
	return &next, nil
}
func (s *State) installCollection(next *collection.State) {
	if next != nil {
		s.Collection = next
	}
}

type CollectionEntryView struct {
	collection.EntryView
	Name, Hint, IconKey, FixtureID string
	Item                           FarmItem // -1 until discovered or for non-item observations
}
type CollectionMilestoneView struct {
	ID                       string
	Percent, Required, Coins int
	Earned, Claimed          bool
}
type CollectionGroupView struct {
	ID, Name          string
	Discovered, Total int
	Entries           []CollectionEntryView
	Milestones        []CollectionMilestoneView
}

// CollectionGroups is a detached read-only projection; merely looking into a
// legacy bag or shipping box can never write journal state or earn rewards.
func (s *State) CollectionGroups(natureReady bool) []CollectionGroupView {
	if s == nil {
		return nil
	}
	c := collectionCatalog(natureReady)
	old := s.collectionSnapshot()
	owned := map[uint16]bool{}
	for item := range liveCollection.byItem {
		owned[uint16(item)] = s.BagQty(item) > 0 || s.ShipQty(item) > 0
	}
	var out []CollectionGroupView
	for _, g := range []struct{ id, name string }{{"crops", "Cây trồng"}, {"animals", "Vật nuôi"}, {"processed", "Chế biến"}, {"fish", "Cá"}, {"nature", "Thiên nhiên"}} {
		p := c.Progress(old, g.id)
		if p.Total == 0 {
			continue
		}
		v := CollectionGroupView{ID: g.id, Name: g.name, Discovered: p.Discovered, Total: p.Total}
		for _, entry := range c.EntriesWithOwnership(old, g.id, owned) {
			r := liveCollection.byID[entry.ID]
			row := CollectionEntryView{EntryView: entry, Hint: r.hint, Item: -1}
			if entry.Discovered {
				row.Name, row.IconKey, row.FixtureID, row.Item = r.name, r.icon, r.fixture, r.item
			}
			v.Entries = append(v.Entries, row)
		}
		for _, pct := range []int{25, 50, 100} {
			id := fmt.Sprintf("%s:%d", g.id, pct)
			reward, _ := collection.MilestoneRewardForSchema(old.Schema, id)
			m, earned := old.Milestones[id]
			if earned {
				reward = m.Reward
			}
			v.Milestones = append(v.Milestones, CollectionMilestoneView{ID: id, Percent: pct, Required: (p.Total*pct + 99) / 100, Coins: reward.Coins, Earned: earned, Claimed: earned && m.Claimed})
		}
		out = append(out, v)
	}
	return out
}

type CollectionObservationOption struct {
	ID, Name        string
	Cell            Cell
	AlreadyObserved bool
}

func (s *State) collectionObservationReach(row collectionRegistration) bool {
	if s == nil || !s.InTown() || s.TownVisit.Zone != activeTownID() || s.Minutes < 0 || !s.Fits(s.Player) {
		return false
	}
	if stamp, _ := TownShoreArt(Locate(s.Player)); stamp != nil {
		return false
	}
	a, ok := collectionFixtureRegistered(row)
	return ok && (a.Loop == nil || a.Loop.Visible(s.Minutes)) && townNear(s.Player, row.anchor.Center())
}

// Every option is an explicit fixture ID, including both observations on the
// shared purple-flower/butterfly tile. No nearest-only tie breaker.
func (s *State) CollectionObservations(natureReady bool) []CollectionObservationOption {
	if s == nil || !collectionNatureEnabled(natureReady) {
		return nil
	}
	old := s.collectionSnapshot()
	var result []CollectionObservationOption
	for _, row := range collectionNatureRows {
		if s.collectionObservationReach(row) {
			day, seen := old.ObservedOn[row.fixture]
			result = append(result, CollectionObservationOption{ID: row.fixture, Name: row.name, Cell: row.anchor, AlreadyObserved: seen && day == careDay(s.Minutes)})
		}
	}
	return result
}

// Explicit claims/observations stage only the fields they own on the same
// authoritative State. The provided writer must be the synchronous observed
// full-State writer (or a disposable QA validation writer) and never reenter
// gameplay. A stale/failed write restores the pre-attempt state.
type collectionWriteBackup struct {
	journal     *collection.State
	coins, wood int
	bag         map[FarmItem]int
	seq         uint64
	hotbar      QuickSlots
	seedPocket  SeedPocket
	legacy      bool
}

func (s *State) backupCollectionWrite() collectionWriteBackup {
	return collectionWriteBackup{s.Collection, s.Coins, s.Wood, s.Economy.Bag, s.Economy.TransactionSeq, s.Hotbar, s.SeedPocket, s.LegacyEconomyLoaded}
}
func (s *State) restoreCollectionWrite(old collectionWriteBackup) {
	s.Collection, s.Coins, s.Wood, s.Economy.Bag, s.Economy.TransactionSeq = old.journal, old.coins, old.wood, old.bag, old.seq
	s.Hotbar, s.SeedPocket, s.LegacyEconomyLoaded = old.hotbar, old.seedPocket, old.legacy
}

func (s *State) ObserveCollection(id string, confirmed, natureReady bool, write func(*State) error) (bool, error) {
	if !confirmed {
		return false, nil
	}
	if s == nil || s.Economy == nil || write == nil || !collectionNatureEnabled(natureReady) {
		return false, ErrCollectionUnavailable
	}
	if s.collectionWriting {
		return false, ErrCollectionBusy
	}
	row, known := liveCollection.byFixture[id]
	if !known || !s.collectionObservationReach(row) {
		return false, ErrCollectionUnavailable
	}
	if err := s.validateCollectionState(); err != nil {
		return false, err
	}
	next, err := s.planCollectionEvent(liveCollection.all, collection.Event{Source: collection.Observation, ObservationID: row.entry.ID, SpotID: id})
	if err != nil {
		return false, err
	}
	old := s.backupCollectionWrite()
	s.collectionWriting = true
	defer func() { s.collectionWriting = false }()
	s.installCollection(next)
	if err := write(s); err != nil {
		s.restoreCollectionWrite(old)
		return false, err
	}
	return true, nil
}

func (s *State) ClaimCollectionMilestone(id string, confirmed, natureReady bool, write func(*State) error) (bool, error) {
	if !confirmed {
		return false, nil
	}
	if s == nil || s.Economy == nil || write == nil {
		return false, ErrCollectionUnavailable
	}
	if s.collectionWriting {
		return false, ErrCollectionBusy
	}
	if err := s.validateCollectionState(); err != nil {
		return false, err
	}
	const walletCap = int(^uint(0) >> 1)
	c := collectionCatalog(natureReady)
	plan, err := c.PlanCoinClaim(s.collectionSnapshot(), id, s.Coins, walletCap)
	if err != nil {
		return false, err
	}
	ticket, err := s.PreviewEconomyTransaction(EconomyTransaction{CoinDelta: plan.CoinsAfter - plan.CoinsBefore, EventKind: EventTransaction, SourceID: "collection:" + id})
	if err != nil {
		return false, err
	}
	q := ticket.Quote()
	if q.CoinsBefore != plan.CoinsBefore || q.CoinsAfter != plan.CoinsAfter {
		return false, ErrEconomyStale
	}
	old := s.backupCollectionWrite()
	s.collectionWriting = true
	defer func() { s.collectionWriting = false }()
	if _, err := s.CommitEconomyTransaction(ticket); err != nil {
		return false, err
	}
	s.installCollection(&plan.Next)
	if err := write(s); err != nil {
		s.restoreCollectionWrite(old)
		return false, err
	}
	return true, nil
}
