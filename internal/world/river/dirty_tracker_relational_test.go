package river

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/realtime"
)

type simulatedRelationalDB struct {
	core    []byte
	scalars StateScalars
	tiles   map[int]Plot
	objects []Object
}

func newSimulatedRelationalDB(t *testing.T, s *State) *simulatedRelationalDB {
	t.Helper()
	core, scalars, tiles, objects, err := s.SplitRelational()
	if err != nil {
		t.Fatal("SplitRelational:", err)
	}
	tileMap := make(map[int]Plot, len(tiles))
	for _, row := range tiles {
		tileMap[row.CellID] = row.Plot
	}
	objSlice := make([]Object, len(objects))
	for _, row := range objects {
		objSlice[row.SlotIndex] = CloneObject(row.Object)
	}
	return &simulatedRelationalDB{
		core:    bytes.Clone(core),
		scalars: scalars,
		tiles:   tileMap,
		objects: objSlice,
	}
}

func (db *simulatedRelationalDB) applyDirty(t *testing.T, next *State, dirty StateDirtySet, writeCore bool) {
	t.Helper()
	for _, id := range dirty.DeleteTiles {
		delete(db.tiles, id)
	}
	for _, row := range dirty.UpsertTiles {
		db.tiles[row.CellID] = row.Plot
	}
	if dirty.TruncateObjectsFrom >= 0 && dirty.TruncateObjectsFrom < len(db.objects) {
		db.objects = db.objects[:dirty.TruncateObjectsFrom]
	}
	for _, row := range dirty.UpsertObjects {
		for len(db.objects) <= row.SlotIndex {
			db.objects = append(db.objects, Object{})
		}
		db.objects[row.SlotIndex] = CloneObject(row.Object)
	}
	if writeCore {
		core, scalars, err := next.MarshalCoreJSON()
		if err != nil {
			t.Fatal("MarshalCoreJSON:", err)
		}
		db.core = bytes.Clone(core)
		db.scalars = scalars
	} else {
		db.scalars = next.Scalars()
	}
}

func (db *simulatedRelationalDB) assertMatchesState(t *testing.T, step string, want *State) {
	t.Helper()
	tiles := make([]DirtyTile, 0, len(db.tiles))
	for id, p := range db.tiles {
		tiles = append(tiles, DirtyTile{CellID: id, Plot: p})
	}
	slices.SortFunc(tiles, func(a, b DirtyTile) int { return a.CellID - b.CellID })
	objects := make([]DirtyObject, len(db.objects))
	for i, o := range db.objects {
		objects[i] = DirtyObject{SlotIndex: i, Object: CloneObject(o)}
	}
	got, err := AssembleRelational(db.core, db.scalars, tiles, objects)
	if err != nil {
		t.Fatalf("%s: AssembleRelational: %v", step, err)
	}
	if err = got.ValidateLoaded(); err != nil {
		t.Fatalf("%s: ValidateLoaded: %v", step, err)
	}
	wantBytes, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	gotBytes, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotBytes, wantBytes) {
		t.Fatalf("%s: relational state diverged from canonical state\ngotLen=%d wantLen=%d", step, len(gotBytes), len(wantBytes))
	}
}

func newV12TestState(t *testing.T, now time.Time) *State {
	t.Helper()
	s := New()
	a, err := s.StageRealtimeMigration(now.UTC(), realtime.Vietnam, DefaultRealtimeProductionRules())
	if err != nil {
		t.Fatal(err)
	}
	b, err := a.StageLivestockMigration()
	if err != nil {
		t.Fatal(err)
	}
	c, err := b.StageUnitEconomyMigration()
	if err != nil {
		t.Fatal(err)
	}
	if err = c.ValidateLoaded(); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDirtyTrackerDirectRelationalParityNoFiltering(t *testing.T) {
	start := time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC)
	s := newV12TestState(t, start)
	db := newSimulatedRelationalDB(t, s)
	db.assertMatchesState(t, "initial", s)

	// 1. Hoe a new grass tile (WriteCore = false: only farm_tiles + scalars).
	hoeCell := At(58, 94)
	s.Player = At(59, 94).Center()
	s.BeginDirtyTracking()
	if n := s.Use(Hoe, hoeCell, At(-1, 0), 0); n != 1 {
		t.Fatalf("expected hoe 1, got %d", n)
	}
	dirty, ok := s.DrainDirty()
	if !ok || len(dirty.UpsertTiles) != 1 || dirty.UpsertTiles[0].CellID != hoeCell.ID() || len(dirty.UpsertObjects) != 0 || dirty.TruncateObjectsFrom != -1 {
		t.Fatalf("unexpected hoe dirty set: %+v", dirty)
	}
	db.applyDirty(t, s, dirty, false)
	db.assertMatchesState(t, "hoe", s)

	// 2. Sow wheat on that tile (WriteCore = true: bag seed count changed + 1 dirty tile).
	s.SelectedCrop = CropWheat
	s.BeginDirtyTracking()
	if n := s.Use(Sow, hoeCell, At(-1, 0), 0); n != 1 {
		t.Fatalf("expected sow 1, got %d", n)
	}
	dirty, ok = s.DrainDirty()
	if !ok || len(dirty.UpsertTiles) != 1 || len(dirty.UpsertObjects) != 0 {
		t.Fatalf("unexpected sow dirty set: %+v", dirty)
	}
	db.applyDirty(t, s, dirty, true)
	db.assertMatchesState(t, "sow", s)

	// 3. Water tile (WriteCore = false: only farm_tiles + can_water scalar!).
	plot := s.Fields[hoeCell.ID()]
	plot.Moist = 10
	s.Fields[hoeCell.ID()] = plot
	db.tiles[hoeCell.ID()] = plot
	s.BeginDirtyTracking()
	if n := s.Use(Pour, hoeCell, At(-1, 0), 0); n != 1 {
		t.Fatalf("expected pour 1, got %d", n)
	}
	dirty, ok = s.DrainDirty()
	if !ok || len(dirty.UpsertTiles) != 1 || dirty.UpsertTiles[0].Plot.Moist != 100 || len(dirty.UpsertObjects) != 0 {
		t.Fatalf("unexpected water dirty set: %+v", dirty)
	}
	db.applyDirty(t, s, dirty, false)
	db.assertMatchesState(t, "water", s)

	// 4. Advance realtime chunk across 15 minutes and verify StageRealtimeChunk inherits dirty tracking.
	plan, err := s.Realtime.Plan(start.Add(15*time.Minute), 720)
	if err != nil {
		t.Fatal(err)
	}
	s.BeginDirtyTracking()
	s, err = s.StageRealtimeChunk(plan)
	if err != nil {
		t.Fatal("StageRealtimeChunk:", err)
	}
	dirty, ok = s.DrainDirty()
	if !ok || len(dirty.UpsertTiles) == 0 {
		t.Fatalf("expected realtime dirty tiles, got ok=%v len=%d", ok, len(dirty.UpsertTiles))
	}
	db.applyDirty(t, s, dirty, true)
	db.assertMatchesState(t, "realtime-chunk", s)

	// 5. Harvest ripe crop.
	ripe := s.Fields[hoeCell.ID()]
	ripe.Growth = 1
	s.Fields[hoeCell.ID()] = ripe
	db.tiles[hoeCell.ID()] = ripe
	s.BeginDirtyTracking()
	if n := s.Use(Reap, hoeCell, At(-1, 0), 0); n != 1 {
		t.Fatalf("expected reap 1, got %d", n)
	}
	dirty, ok = s.DrainDirty()
	if !ok || len(dirty.UpsertTiles) != 1 || dirty.UpsertTiles[0].Plot.Planted || len(dirty.UpsertObjects) != 0 {
		t.Fatalf("unexpected reap dirty set: %+v", dirty)
	}
	db.applyDirty(t, s, dirty, true)
	db.assertMatchesState(t, "reap", s)

	// 6. Preview/trial copy (`trial := *s`) must NEVER pollute s's dirty tracker!
	s.BeginDirtyTracking()
	trial := *s
	trial.Fields = maps.Clone(s.Fields)
	trial.Objects = cloneObjectsSlice(s.Objects)
	trial.setField(At(60, 94).ID(), Plot{Moist: 55})
	trial.markObjectDirty(0)
	dirty, ok = s.DrainDirty()
	if !ok || len(dirty.UpsertTiles) != 0 || len(dirty.DeleteTiles) != 0 || len(dirty.UpsertObjects) != 0 || dirty.TruncateObjectsFrom != -1 {
		t.Fatalf("shallow preview copy leaked into authoritative dirty tracker: %+v", dirty)
	}

	// 7. Place a fence, then remove an earlier natural object (swap-delete) + clear bare tile.
	fenceCell := At(58, 93)
	s.BeginDirtyTracking()
	if reason := s.Place(Object{Kind: Fence, Foot: fenceCell}, -1, true); reason != "" {
		t.Fatalf("Place fence failed: %s", reason)
	}
	dirty, ok = s.DrainDirty()
	if !ok || len(dirty.UpsertObjects) != 1 || dirty.UpsertObjects[0].SlotIndex != len(s.Objects)-1 || dirty.TruncateObjectsFrom != -1 {
		t.Fatalf("unexpected place dirty set: %+v", dirty)
	}
	db.applyDirty(t, s, dirty, true)
	db.assertMatchesState(t, "place-fence", s)

	// Clear tilled bare plot (deletes tile from farm_tiles) AND remove a mid-slice natural object (swap-delete in farm_objects).
	naturalIdx := -1
	for i := 3; i < len(s.Objects)-2; i++ {
		if s.Objects[i].Kind == Rock || s.Objects[i].Kind == Weed {
			naturalIdx = i
			break
		}
	}
	if naturalIdx < 0 {
		t.Fatal("expected at least one natural rock/weed in mid-slice")
	}
	beforeLen := len(s.Objects)
	s.BeginDirtyTracking()
	if n := s.Use(Clear, hoeCell, At(-1, 0), 0); n != 1 {
		t.Fatalf("expected clear plot 1, got %d", n)
	}
	if !s.Remove(naturalIdx) {
		t.Fatalf("Remove natural object at %d failed", naturalIdx)
	}
	dirty, ok = s.DrainDirty()
	if !ok || len(dirty.DeleteTiles) != 1 || dirty.DeleteTiles[0] != hoeCell.ID() ||
		len(dirty.UpsertObjects) != 1 || dirty.UpsertObjects[0].SlotIndex != naturalIdx ||
		dirty.TruncateObjectsFrom != beforeLen-1 {
		t.Fatalf("unexpected clear+swap-remove dirty set: %+v", dirty)
	}
	db.applyDirty(t, s, dirty, true)
	db.assertMatchesState(t, "clear-tile-and-swap-remove-object", s)

	// 8. Feed pen (mutates single Pen Object slot in farm_objects).
	penIdx := -1
	for i, o := range s.Objects {
		if o.Kind == Coop || o.Kind == Barn {
			penIdx = i
			break
		}
	}
	if penIdx < 0 {
		t.Fatal("expected starter pen")
	}
	s.Player = s.Objects[penIdx].Door().Center()
	s.BeginDirtyTracking()
	if fed := s.FeedPen(penIdx); fed <= 0 {
		t.Fatalf("expected FeedPen > 0, got %d", fed)
	}
	dirty, ok = s.DrainDirty()
	if !ok || len(dirty.UpsertObjects) != 1 || dirty.UpsertObjects[0].SlotIndex != penIdx || dirty.TruncateObjectsFrom != -1 {
		t.Fatalf("unexpected feed-pen dirty set: %+v", dirty)
	}
	db.applyDirty(t, s, dirty, true)
	db.assertMatchesState(t, "feed-pen", s)
}
