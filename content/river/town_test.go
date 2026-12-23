package rivercontent

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestTownCompatibilityAndAuthoredIdentity(t *testing.T) {
	const n = "town.v1.json"
	dir := t.TempDir()
	testDocuments(t, dir)
	a, err := Bundled()
	if err != nil {
		t.Fatal(err)
	}
	if a.Town.ID != "town.riverside" || len(a.Town.Residents) < 3 {
		t.Fatal("missing distinct populated town")
	}
	if err = os.Remove(filepath.Join(dir, n)); err != nil {
		t.Fatal(err)
	}
	legacy, err := LoadDir(dir)
	if err != nil || !reflect.DeepEqual(a.Town, legacy.Town) || legacy.Digest() != a.Digest() {
		t.Fatal("old 3-file pack must get the shipped town as its fourth, effective document", err)
	}
	legacy.Town.Fixtures[0].Solid[0]++
	if reflect.DeepEqual(a.Town, legacy.Town) {
		t.Fatal("legacy fallback shares mutable data")
	}
	testDocuments(t, dir)
	editDocument(t, dir, n, func(v map[string]any) {
		v["name"] = "Phố Mộc"
		people := v["residents"].([]any)
		person := people[0].(map[string]any)
		person["line"] = "Hôm nay trời đẹp."
	})
	renamed, err := LoadDir(dir)
	if err != nil || renamed.Town.Name != "Phố Mộc" || renamed.Digest() == a.Digest() || renamed.Town.Residents[0].Line != "Hôm nay trời đẹp." || renamed.Town.ID != a.Town.ID {
		t.Fatal("editable names/dialogue must change identity, not venue IDs", err)
	}
	if err = os.WriteFile(filepath.Join(dir, n), []byte(`{"version":1,"version":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = LoadDir(dir); err == nil || !strings.Contains(err.Error(), n) || !strings.Contains(err.Error(), "duplicate") {
		t.Fatal("existing malformed town silently fell back", err)
	}
}

func TestTownVenueRegistrationAndSoleRoutes(t *testing.T) {
	fixtures := func(m map[string]any) []any { return m["fixtures"].([]any) }
	person := func(m map[string]any) map[string]any { return m["residents"].([]any)[0].(map[string]any) }
	for title, tt := range map[string]struct {
		want string
		fn   func(map[string]any)
	}{
		"bad cross reference":                     {"sprite", func(m map[string]any) { fixtures(m)[0].(map[string]any)["sprite"] = "../../outside.png" }},
		"duplicate stable IDs":                    {"duplicate", func(m map[string]any) { fixtures(m)[1].(map[string]any)["id"] = fixtures(m)[0].(map[string]any)["id"] }},
		"unknown cash service":                    {"unknown service", func(m map[string]any) { fixtures(m)[0].(map[string]any)["service"] = "sell_everything" }},
		"negative painted extent":                 {"ground", func(m map[string]any) { m["ground"].([]any)[0].(map[string]any)["rect"] = []int{0, 0, -1, 3} }},
		"oversized collider including beyond art": {"solid", func(m map[string]any) { fixtures(m)[1].(map[string]any)["solid"] = []int{-150, -200, 300, 100} }},
		"ambiguous door": {"approach", func(m map[string]any) {
			v := fixtures(m)
			v[0].(map[string]any)["approach"] = m["portal"].(map[string]any)["town_arrival"]
		}},
		"unregistered person":          {"venue reference", func(m map[string]any) { person(m)["venue"] = "missing-shop" }},
		"missing clerk":                {"staffed", func(m map[string]any) { person(m)["venue"] = "" }},
		"nonexistent NPC skin":         {"skin", func(m map[string]any) { person(m)["skin"] = 99 }},
		"entry returns into same tile": {"portal", func(m map[string]any) { p := m["portal"].(map[string]any); p["farm_arrival"] = p["farm_cell"] }},
		"malformed native coords":      {"exactly 2", func(m map[string]any) { m["portal"].(map[string]any)["town_cell"] = []int{28} }},
		"sole blocked at arrival": {"town_arrival", func(m map[string]any) {
			p := m["portal"].(map[string]any)["town_arrival"]
			v := fixtures(m)
			m["fixtures"] = append(v, map[string]any{"id": "block-spawn", "name": "Thùng thử", "sprite": "barrel", "cell": p, "solid": []int{-5, -3, 5, 4}, "service": "none"})
		}},
		"return gate cut off without occupying gate": {"unreachable", func(m map[string]any) {
			v := fixtures(m)
			gate := m["portal"].(map[string]any)["town_cell"].([]any)
			r, c := int(gate[0].(float64)), int(gate[1].(float64))
			for i, p := range [][2]int{{r - 1, c}, {r + 1, c}, {r, c - 1}, {r, c + 1}} {
				v = append(v, map[string]any{"id": []string{"outer-n", "outer-s", "outer-w", "outer-e"}[i], "name": "Thùng thử", "sprite": "barrel", "cell": p, "service": "none", "solid": []int{-8, -8, 8, 8}})
			}
			m["fixtures"] = v
		}},
	} {
		t.Run(title, func(t *testing.T) {
			dir := t.TempDir()
			testDocuments(t, dir)
			editDocument(t, dir, "town.v1.json", tt.fn)
			r, err := LoadDir(dir)
			if r != nil || err == nil || !strings.Contains(err.Error(), "town.v1.json") || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("malformed town not rejected at expected boundary %q: %v", tt.want, err)
			}
		})
	}
}

func TestTownEntrancePreservesSeparateNativeFixtureFeet(t *testing.T) {
	a, e := Bundled()
	if e != nil {
		t.Fatal(e)
	}
	q := a.Town.Portal
	if q.FarmCell == q.FarmArrival || q.TownCell == q.TownArrival {
		t.Fatal("entering can instantly retrigger a portal")
	}
	venues := map[string]TownFixture{}
	for _, v := range a.Town.Fixtures {
		venues[v.Service] = v
	}
	buy, sell := venues["seed_shop"], venues["produce_market"]
	if buy.ID == sell.ID || buy.Sprite == sell.Sprite || buy.Approach == nil || sell.Approach == nil || *buy.Approach == *sell.Approach {
		t.Fatal("buy and sell must each have a distinct shop, registration and doorway")
	}
	for _, f := range []TownFixture{buy, sell} {
		boxes := [][4]int{f.Solid}
		if art, ok := a.Town.localArt[f.Sprite]; ok {
			boxes = art.Solids
		}
		if len(boxes) == 0 || boxes[0] == [4]int{} {
			t.Fatalf("shop %s has no grounded footprint", f.ID)
		}
		for _, b := range boxes {
			// A real footprint is nonempty and does not cover its public approach.
			p, q := townPoint(f.Cell), townPoint(*f.Approach)
			x, y := q.X-p.X, q.Y-p.Y
			if b[0] >= b[2] || b[1] >= b[3] || x >= b[0] && x < b[2] && y >= b[1] && y < b[3] {
				t.Fatalf("invalid ground footprint %s %v", f.ID, b)
			}
		}
	}
}

// Missing inlay preserves paving for earlier authored towns, and changing only
// the sampled native frame must still change the effective content identity.
func TestOptionalTownPlazaInlayStrictAuthoring(t *testing.T) {
	const doc = "town.v1.json"
	dir := t.TempDir()
	testDocuments(t, dir)
	shipped, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	p := shipped.Town.PlazaInlay
	if p == nil || p.Asset != "Tiles/Cobble_Road/Cobble_Road_2.png" || p.Source != [4]int{16, 16, 16, 16} {
		t.Fatalf("missing authored cobble frame: %+v", p)
	}
	editDocument(t, dir, doc, func(d map[string]any) { delete(d, "plaza_inlay") })
	old, err := LoadDir(dir)
	if err != nil || old.Town.PlazaInlay != nil || old.Digest() == shipped.Digest() {
		t.Fatalf("old towns with no inlay must keep paving: %v", err)
	}
	editDocument(t, dir, doc, func(d map[string]any) {
		d["plaza_inlay"] = map[string]any{"asset": p.Asset, "source": []int{0, 0, 16, 16}}
	})
	updated, err := LoadDir(dir)
	if err != nil || updated.Digest() == shipped.Digest() {
		t.Fatalf("alternate valid source must change digest: %v", err)
	}
	for label, in := range map[string]any{
		"explicit null":      nil,
		"outside asset root": map[string]any{"asset": "../outside.png", "source": []int{0, 0, 16, 16}},
		"non PNG":            map[string]any{"asset": "Tiles/stone.gif", "source": []int{0, 0, 16, 16}},
		"wrong dimensions":   map[string]any{"asset": p.Asset, "source": []int{0, 0, 17, 16}},
		"out of bounds":      map[string]any{"asset": p.Asset, "source": []int{2040, 0, 16, 16}},
		"negative origin":    map[string]any{"asset": p.Asset, "source": []int{0, -1, 16, 16}},
		"wrong arity":        map[string]any{"asset": p.Asset, "source": []int{0, 0, 16}},
		"unknown member":     map[string]any{"asset": p.Asset, "Source": []int{0, 0, 16, 16}},
	} {
		t.Run(label, func(t *testing.T) {
			editDocument(t, dir, doc, func(d map[string]any) { d["plaza_inlay"] = in })
			bad, err := LoadDir(dir)
			if bad != nil || err == nil || !strings.Contains(err.Error(), "plaza_inlay") {
				t.Fatalf("invalid inlay not refused at its own field: %v", err)
			}
		})
	}
}
