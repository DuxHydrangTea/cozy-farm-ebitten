package rivercontent

import (
	"fmt"
	"image"
	"strings"
	"unicode"
	"unicode/utf8"
)

func townText(v string, maxRunes int) bool {
	return v != "" && strings.TrimSpace(v) == v && utf8.RuneCountInString(v) <= maxRunes && strings.IndexFunc(v, unicode.IsControl) < 0
}
func townIn(p [2]int, rows, cols int) bool {
	return p[0] >= 0 && p[0] < rows && p[1] >= 0 && p[1] < cols
}
func townNear(a, b [2]int, k int) bool {
	return a[0]-b[0] <= k && b[0]-a[0] <= k && a[1]-b[1] <= k && b[1]-a[1] <= k
}
func townPoint(p [2]int) image.Point { return image.Pt(p[1]*16+8, p[0]*16+8) }

func validateTown(t *TownSpec, o *ObjectDocument, sole SoleSpec) error {
	if a := t.PlazaInlay; a != nil && (!validAssetPath(a.Asset) || !strings.HasSuffix(a.Asset, ".png") || a.Source[2] != 16 || a.Source[3] != 16 || a.Source[0] < 0 || a.Source[0] > 2048-16 || a.Source[1] < 0 || a.Source[1] > 2048-16) {
		return fmt.Errorf("town.plaza_inlay: require a portable relative PNG path and one native 16x16 crop inside the 2048px atlas budget")
	}
	if t.Version != 1 || !validID(t.ID) || !townText(t.Name, 64) {
		return fmt.Errorf("town: invalid version, scene id or name")
	}
	if !TownExtentOK(t.Rows, t.Cols) {
		return fmt.Errorf("town: rows/cols must each be 8..128 with at most 8192 cells")
	}
	if err := t.areaLabelsOK(); err != nil {
		return err
	}
	if err := validateTownLoops(t); err != nil {
		return err
	}
	inside := func(p [2]int) bool { return townIn(p, t.Rows, t.Cols) }
	q := t.Portal
	if !townIn(q.FarmCell, 128, 200) || !townIn(q.FarmArrival, 128, 200) || q.FarmCell == q.FarmArrival || !townNear(q.FarmCell, q.FarmArrival, 4) {
		return fmt.Errorf("town.portal: farm_cell/farm_arrival must be distinct neighbouring locations on the farm")
	}
	if !inside(q.TownCell) || !inside(q.TownArrival) || q.TownCell == q.TownArrival || !townNear(q.TownCell, q.TownArrival, 4) {
		return fmt.Errorf("town.portal: town_cell/town_arrival must be distinct neighbouring locations in town")
	}
	if len(t.Ground) < 1 || len(t.Ground) > 128 || len(t.Fixtures) < 2 || len(t.Fixtures) > 224 || len(t.Residents) < 2 || len(t.Residents) > 32 {
		return fmt.Errorf("town: expected 1..128 ground patches, 2..224 fixtures, 2..32 residents")
	}
	floorIDs, err := validateTownFloors(t)
	if err != nil {
		return err
	}
	for i, v := range t.Ground {
		a := v.Rect
		if !floorIDs[v.Kind] || a[0] < 0 || a[1] < 0 || a[2] < 1 || a[3] < 1 || a[2] > t.Rows || a[3] > t.Cols || a[0] > t.Rows-a[2] || a[1] > t.Cols-a[3] {
			return fmt.Errorf("town.ground[%d]: unknown material or out-of-bounds [row,col,height,width]", i)
		}
	}
	sprites := map[string]SpriteSpec{}
	for _, s := range o.Sprites {
		sprites[s.ID] = s
	}
	frameBounds, err := validateTownFrames(t.Frames, sprites)
	if err != nil {
		return err
	}
	if err := validateLocalArt(t, sprites); err != nil {
		return err
	}
	ids := map[string]bool{t.ID: true}
	services := map[string]string{}
	venues := map[string]*TownFixture{}
	venueCells := map[[2]int]string{}
	staff := map[string]bool{}
	solids := make([]image.Rectangle, 0, len(t.Fixtures))
	goals := map[[2]int]string{q.TownCell: "portal.town_cell", q.TownArrival: "portal.town_arrival"}
	checkID := func(id, name string) bool {
		if !validID(id) || ids[id] || !townText(name, 64) {
			return false
		}
		ids[id] = true
		return true
	}
	world := image.Rect(0, 0, t.Cols*16, t.Rows*16)
	for i := range t.Fixtures {
		v := &t.Fixtures[i]
		fail := func(msg string) error { return fmt.Errorf("town.fixtures[%d] (%s): %s", i, v.ID, msg) }
		if !checkID(v.ID, v.Name) || !inside(v.Cell) {
			return fail("duplicate/invalid ID or invalid name/cell")
		}
		var boxes [][4]int
		if p, local := t.localArt[v.Sprite]; local {
			if v.Solid != [4]int{} {
				return fail("local profile already owns solids; fixture solid must be zero")
			}
			if !p.bounds().Add(townPoint(v.Cell)).In(world) {
				return fail("local artwork is clipped by the scene boundary")
			}
			boxes = p.Solids
		} else {
			frame, ok := sprites[v.Sprite]
			if !ok {
				return fail("sprite not found in objects.v1.json or town.art: " + v.Sprite)
			}
			if a := v.Solid; a != [4]int{} {
				w, h := frame.Source[2], frame.Source[3]
				if a[0] >= a[2] || a[1] >= a[3] || a[0] < -(w/2) || a[2] > w-w/2 || a[1] < 8-h || a[3] > 8 {
					return fail("solid must be a nonempty local native rectangle contained in the registered sprite")
				}
				local := image.Rect(a[0], a[1], a[2], a[3])
				if art, ok := frameBounds[v.Sprite]; ok && !local.In(art) {
					return fail("town.frames visual crop/offset leaves fixture solid outside its artwork")
				}
				boxes = [][4]int{a}
			}
		}
		previous := len(solids)
		for _, vbox := range boxes {
			box := image.Rect(vbox[0], vbox[1], vbox[2], vbox[3]).Add(townPoint(v.Cell))
			if !box.In(world) {
				return fail("solid extends outside the scene")
			}
			for _, other := range solids[:previous] {
				if box.Overlaps(other) {
					return fail("collision rectangles of separate fixtures overlap")
				}
			}
			solids = append(solids, box)
		}
		switch v.Service {
		case "none":
			if v.Approach != nil {
				return fail("noninteractive decor cannot declare approach")
			}
		case "talk", "seed_shop", "produce_market", "blacksmith":
			if other, dup := venueCells[v.Cell]; dup {
				return fail("public venue occupies the same location as " + other)
			}
			venueCells[v.Cell] = v.ID
			if v.Approach == nil || !inside(*v.Approach) || !townNear(v.Cell, *v.Approach, 3) {
				return fail("interactive venue requires a nearby in-bounds approach")
			}
			if label, dupe := goals[*v.Approach]; dupe {
				return fail("ambiguous approach coincides with " + label)
			}
			goals[*v.Approach] = v.ID
			venues[v.ID] = v
			if v.Service != "talk" {
				if _, dupe := services[v.Service]; dupe {
					return fail("duplicate trade venue for " + v.Service)
				}
				services[v.Service] = v.ID
			}
		default:
			return fail("unknown service: " + v.Service)
		}
	}
	occupied := map[[2]int]bool{}
	for i, v := range t.Residents {
		if !checkID(v.ID, v.Name) || !inside(v.Cell) || occupied[v.Cell] || v.Cell == q.TownArrival || v.Cell == q.TownCell || v.Skin < 0 || v.Skin > 6 || !townText(v.Line, 240) {
			return fmt.Errorf("town.residents[%d] (%s): invalid ID/name/dialogue/skin/cell or occupied arrival", i, v.ID)
		}
		occupied[v.Cell] = true
		if other, shared := goals[v.Cell]; shared && v.Venue != other {
			return fmt.Errorf("town.residents[%d] (%s): cannot stand on another public interaction (%s)", i, v.ID, other)
		}
		if v.Venue != "" {
			dest := venues[v.Venue]
			if dest == nil || !townNear(v.Cell, *dest.Approach, 3) {
				return fmt.Errorf("town.residents[%d] (%s): venue reference missing or too far from its approach: %s", i, v.ID, v.Venue)
			}
			staff[v.Venue] = true
		}
		goals[v.Cell] = v.ID
	}
	for _, key := range []string{"seed_shop", "produce_market"} {
		if id := services[key]; id == "" || !staff[id] {
			return fmt.Errorf("town: require a reachable staffed %s venue", key)
		}
	}

	if err := addTownLandmarks(t, ids, goals); err != nil {
		return err
	}
	boundaryRects, boundaryErr := validateTownBoundaries(t, solids, goals)
	if boundaryErr != nil {
		return boundaryErr
	}
	solids = append(solids, boundaryRects...)

	if err := validateTownWater(t, solids); err != nil {
		return err
	}
	// Authoring a street/route requires a genuinely dry center lane. The live
	// player's smaller sole still uses precise farm shore polygons at the lip.
	authorSolids := solids
	t.WaterBounds(func(q image.Rectangle) bool { authorSolids = append(authorSolids, q); return true })
	if err := validateTownRoutes(t, sole, authorSolids, goals); err != nil {
		return err
	}
	if err := validateTownLanes(t, sole, authorSolids, sprites); err != nil {
		return err
	}
	t.contact = solids
	return nil
}

// Independent authoring audit: at least one four-connected, sole-width route
// must exist from the arrival to the return portal and every public target.
// This is validation only, not an NPC pathfinder or the gameplay move loop.
func validateTownRoutes(t *TownSpec, s SoleSpec, solids []image.Rectangle, goals map[[2]int]string) error {
	free := func(a, b [2]int) bool {
		pa, pb := townPoint(a), townPoint(b)
		// Inclusive furthest probe matches the simulation's half-open scenery rects.
		swept := image.Rect(min(pa.X, pb.X)+s.Left, min(pa.Y, pb.Y)+s.Top, max(pa.X, pb.X)+s.Right+1, max(pa.Y, pb.Y)+s.Bottom+1)
		if !swept.In(image.Rect(0, 0, t.Cols*16, t.Rows*16)) {
			return false
		}
		for _, box := range solids {
			if box.Overlaps(swept) {
				return false
			}
		}
		return true
	}
	start := t.Portal.TownArrival
	if !free(start, start) {
		return fmt.Errorf("town.portal.town_arrival: configured player sole overlaps a blocker")
	}
	seen := make([]bool, t.Rows*t.Cols)
	index := func(c [2]int) int { return c[0]*t.Cols + c[1] }
	todo := make([][2]int, 1, t.Rows*t.Cols)
	todo[0] = start
	seen[index(start)] = true
	for head := 0; head < len(todo); head++ {
		p := todo[head]
		delete(goals, p)
		if len(goals) == 0 {
			return nil
		}
		for _, d := range [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
			q := [2]int{p[0] + d[0], p[1] + d[1]}
			if townIn(q, t.Rows, t.Cols) && !seen[index(q)] && free(p, q) {
				seen[index(q)] = true
				todo = append(todo, q)
			}
		}
	}
	for r := 0; r < t.Rows; r++ {
		for c := 0; c < t.Cols; c++ {
			if id, ok := goals[[2]int{r, c}]; ok {
				return fmt.Errorf("town: %s at [%d,%d] is blocked or unreachable from portal arrival with the configured sole", id, r, c)
			}
		}
	}
	return nil
}
