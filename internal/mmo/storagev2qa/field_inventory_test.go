package storagev2qa

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

// Logical authorities for an audit, not the physical schema. Every persisted
// root field must have an explicit owner. Nested fields inherit that owner
// unless explicitly split here; no field may be authoritative in two stores.
var fieldOwners = map[string]string{
	"UnitEconomy": "aux.flags", "LivestockLifecycle": "aux.flags",
	"RealtimeFirstPartialMinute": "anchor.clock", "Realtime": "anchor.clock",
	"RealtimeRules": "aux.rules", "Hives": "aux.sequence",
	"Forestry": "aux.forestry", "Forestry.Stock": "stock.tree",
	"Warehouse": "aux.warehouse", "Warehouse.Goods": "inventory.warehouse",
	"Silo": "stock.silo", "NextPenID": "aux.sequence",
	"CommunityGarden": "aux.garden", "Interior": "aux.interior",
	"Interior.Stock": "stock.furniture", "Interior.Visit": "online-mode-absent",
	"ToolUpgrades": "aux.tools", "ResourceNodeDeltas": "sparse.node",
	"NextProcessingStationID": "aux.sequence", "WoodDrops": "entity.wood-drop",
	"NextWoodID": "aux.sequence", "TownVisit": "online-mode-absent",
	"Economy": "aux.economy", "Economy.Bag": "inventory.bag",
	"Economy.Shipping": "inventory.shipping", "Economy.TransactionSeq": "aux.sequence",
	"Fishing": "aux.fishing", "Collection": "aux.collection",
	"Version": "anchor.save-version", "Player": "anchor.checkpoint",
	"Objects": "entity.ordered-object", "Objects.Herd": "entity.ordered-herd",
	"Objects.Hive": "entity.hive", "Objects.PlantedTree": "entity.tree",
	"Objects.Pen": "entity.pen", "Objects.Processing": "entity.processing",
	"Fields": "sparse.plot", "Stock": "stock.build",
	"SeedPocket": "aux.selection", "Hotbar": "aux.selection",
	"Coins": "wallet", "Wood": "stock.wood", "Harvest": "aux.harvest",
	"Can": "aux.tools", "Level": "aux.tools", "NextAnimal": "aux.sequence",
	"Minutes": "anchor.clock", "Phase": "aux.weather", "Remaining": "aux.weather",
	"Seed": "anchor.rng-seed",
}

func inventory(t *testing.T) []byte {
	t.Helper()
	var out strings.Builder
	out.WriteString("go_path\tjson_member\tgo_type\tlogical_authority\n")
	used := map[string]bool{}
	root := reflect.TypeOf(r.State{})
	var walk func(reflect.Type, string, string)
	walk = func(typ reflect.Type, parent, inherited string) {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice ||
			typ.Kind() == reflect.Array || typ.Kind() == reflect.Map {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct {
			return
		}
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			path := f.Name
			if parent != "" {
				path = parent + "." + path
			}
			tag := f.Tag.Get("json")
			owner := inherited
			if o, ok := fieldOwners[path]; ok {
				owner = o
				used[path] = true
			}
			if !f.IsExported() || tag == "-" {
				owner = "transient/not-json"
			} else if owner == "" {
				t.Errorf("unassigned V12 field %s", path)
				owner = "UNASSIGNED"
			}
			wire := tag
			if wire == "" {
				wire = f.Name
			}
			if owner == "transient/not-json" {
				wire = "-"
			}
			fmt.Fprintf(&out, "%s\t%s\t%s\t%s\n", path, wire, f.Type, owner)
			if owner != "transient/not-json" {
				walk(f.Type, path, owner)
			}
		}
	}
	walk(root, "", "")
	for k := range fieldOwners {
		if !used[k] {
			t.Errorf("stale field owner mapping %s", k)
		}
	}
	return []byte(out.String())
}

// This golden inventory is a schema-drift sentinel, not proof of migration.
// A new/removed/retagged field or changed nested type requires review, mapping
// and a round-trip fixture before the golden can be updated.
func TestV12FieldInventory(t *testing.T) {
	got := inventory(t)
	const path = "testdata/v12-fields.tsv"
	want, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("V12 field inventory changed; audit before updating golden (%v)\nBEGIN_INVENTORY\n%sEND_INVENTORY", err, got)
	}
}

// Canonical V12 compares the whole typed view, preserving JSON-visible
// distinctions and ordered slices. This is deliberately not a list of only
// selected fields: the candidate must be reconstructed into the full domain
// view before comparison. ValidateLoaded canonicalizes only existing domain
// legacy recovery; the test must not invent defaults or sort Objects itself.
func canonicalJSON(s *r.State) ([]byte, error) { return json.Marshal(s) }
