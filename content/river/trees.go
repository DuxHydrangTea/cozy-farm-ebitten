package rivercontent

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"
)

// IDs, rather than numeric engine behavior kinds or selection order, identify
// authored species in saves. A base chooses an existing mechanical family.
type TreeSpec struct {
	HarvestProfile string `json:"harvest_profile,omitempty"`
	ID             string `json:"id"`
	Name           string `json:"name"`
	Base           string `json:"base"`
	Sprite         string `json:"sprite"`
	LeafSprite     string `json:"leaf_sprite,omitempty"`
	DrawShift      [2]int `json:"draw_shift"` // relative to the base sprite pivot
	Root           [4]int `json:"root"`       // native half-open rectangle from the object's anchor
}

type TreeRule struct {
	Type           string  `json:"type"`
	Zone           *[4]int `json:"zone,omitempty"` // inclusive minCol,minRow,maxCol,maxRow
	HashMod        int     `json:"hash_mod,omitempty"`
	HashRemainders []int   `json:"hash_remainders,omitempty"`
}

type TreeScatter struct {
	Bases         []string    `json:"bases"`
	CycleEvery    int         `json:"cycle_every"`
	OverrideEvery int         `json:"override_every"`
	Overrides     []TreeBiome `json:"overrides"`
}
type TreeBiome struct {
	Base         string `json:"base"`
	Zone         [4]int `json:"zone"`
	Mod          int    `json:"mod"`
	RemainderNot int    `json:"remainder_not"`
}

func (g TreeScatter) BaseAt(col, row int, seed uint32) string {
	for _, b := range g.Overrides {
		z := b.Zone
		if col >= z[0] && row >= z[1] && col <= z[2] && row <= z[3] && seed/uint32(g.OverrideEvery)%uint32(b.Mod) != uint32(b.RemainderNot) {
			return b.Base
		}
	}
	return g.Bases[seed/uint32(g.CycleEvery)%uint32(len(g.Bases))]
}

type WoodProfile struct {
	Hits   int `json:"hits"`
	Yield  int `json:"yield"`
	Radius int `json:"attract_radius_px"`
}
type TreeDocument struct {
	HarvestProfiles map[string]WoodProfile `json:"harvest_profiles,omitempty"`
	DefaultHarvest  string                 `json:"default_harvest,omitempty"`
	Scattering      TreeScatter            `json:"scattering"`

	Version int        `json:"version"`
	Types   []TreeSpec `json:"types"`
	Rules   []TreeRule `json:"rules"` // first match for the generated base
	index   map[string]int
}

func (d *TreeDocument) Lookup(id string) (TreeSpec, bool) {
	i, ok := d.index[id]
	if !ok {
		return TreeSpec{}, false
	}
	return d.Types[i], true
}

func (d *TreeDocument) Choose(base string, col, row int, hash uint32) (TreeSpec, bool) {
	for _, rule := range d.Rules {
		def, ok := d.Lookup(rule.Type)
		if !ok || def.Base != base {
			continue
		}
		if z := rule.Zone; z != nil && (col < z[0] || row < z[1] || col > z[2] || row > z[3]) {
			continue
		}
		if rule.HashMod > 0 {
			hit := false
			mod := int(hash % uint32(rule.HashMod))
			for _, val := range rule.HashRemainders {
				if val == mod {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		return def, true
	}
	return TreeSpec{}, false
}

// A pre-harvest v1 pack inherits the bundled profiles, matching stable species IDs
// when available. Custom species without an override inherit the pack default.
func (d *TreeDocument) Harvest(t TreeSpec) WoodProfile {
	if len(d.HarvestProfiles) == 0 {
		fallback := bundledHarvest()
		if old, ok := fallback.Lookup(t.ID); ok {
			return fallback.Harvest(old)
		}
		return fallback.Harvest(TreeSpec{})
	}
	key := t.HarvestProfile
	if key == "" {
		key = d.DefaultHarvest
	}
	return d.HarvestProfiles[key]
}

var bundledHarvest = sync.OnceValue(func() *TreeDocument {
	raw, err := bundledDocs.ReadFile("trees.v1.json")
	if err != nil {
		panic(err)
	}
	d := new(TreeDocument)
	if err = json.Unmarshal(raw, d); err != nil {
		panic(err)
	}
	if err = validateTrees(d); err != nil {
		panic(err)
	}
	if len(d.HarvestProfiles) == 0 {
		panic("bundled harvest profiles missing")
	}
	return d
})

func validateTrees(d *TreeDocument) error {
	if d.Version != 1 {
		return fmt.Errorf("trees: unsupported version %d; want 1", d.Version)
	}
	if len(d.Types) < 1 || len(d.Types) > 1024 || len(d.Rules) > 4096 {
		return fmt.Errorf("trees: invalid type or rule count")
	}
	if len(d.HarvestProfiles) > 0 || d.DefaultHarvest != "" {
		if d.DefaultHarvest == "" || len(d.HarvestProfiles) > 32 {
			return fmt.Errorf("trees: invalid default harvest or count")
		}
		if _, ok := d.HarvestProfiles[d.DefaultHarvest]; !ok {
			return fmt.Errorf("trees: unknown default harvest %q", d.DefaultHarvest)
		}
		for id, p := range d.HarvestProfiles {
			if !validID(id) || p.Hits < 1 || p.Hits > 16 || p.Yield < 1 || p.Yield > 8 || p.Radius < 8 || p.Radius > 48 {
				return fmt.Errorf("trees: invalid harvest profile %q", id)
			}
		}
	}
	d.index = make(map[string]int, len(d.Types))
	bases := map[string]bool{}
	for i, t := range d.Types {
		if !validID(t.ID) || !validID(t.Base) || !validID(t.Sprite) || strings.TrimSpace(t.Name) == "" || !utf8.ValidString(t.Name) || len(t.Name) > 160 {
			return fmt.Errorf("trees.types[%d]: invalid id, base, sprite or name (%q)", i, t.ID)
		}
		if t.HarvestProfile != "" {
			if _, ok := d.HarvestProfiles[t.HarvestProfile]; !ok {
				return fmt.Errorf("tree %s: unknown harvest profile %q", t.ID, t.HarvestProfile)
			}
		}
		if _, ok := d.index[t.ID]; ok {
			return fmt.Errorf("trees.types: duplicate id %q", t.ID)
		}
		d.index[t.ID] = i
		bases[t.Base] = true
		for _, v := range t.DrawShift {
			if v < -128 || v > 128 {
				return fmt.Errorf("tree %s: draw_shift outside 128px", t.ID)
			}
		}
		// Ordinary trees reserve one cell; this ensures the contact broad phase
		// never drops a root and allows the canopy to overhang that cell freely.
		if t.Root[0] < -8 || t.Root[1] < -8 || t.Root[2] > 8 || t.Root[3] > 8 || t.Root[0] >= t.Root[2] || t.Root[1] >= t.Root[3] {
			return fmt.Errorf("tree %s: root must be a nonempty half-open [left,top,right,bottom] inside its 16px reservation", t.ID)
		}
	}
	unconditional := map[string]bool{}
	for i, r := range d.Rules {
		t, ok := d.Lookup(r.Type)
		if !ok {
			return fmt.Errorf("trees.rules[%d]: unknown type %q", i, r.Type)
		}
		if unconditional[t.Base] {
			return fmt.Errorf("trees.rules[%d]: shadowed by fallback for %q", i, t.Base)
		}
		if z := r.Zone; z != nil && (z[0] < 0 || z[1] < 0 || z[0] > z[2] || z[1] > z[3] || z[2] >= 200 || z[3] >= 128) {
			return fmt.Errorf("trees.rules[%d]: invalid map zone", i)
		}
		if r.HashMod < 0 || r.HashMod > 65535 || r.HashMod == 0 && len(r.HashRemainders) != 0 || r.HashMod > 0 && len(r.HashRemainders) == 0 {
			return fmt.Errorf("trees.rules[%d]: invalid hash_mod/hash_remainders", i)
		}
		seen := map[int]bool{}
		for _, v := range r.HashRemainders {
			if v < 0 || v >= r.HashMod || seen[v] {
				return fmt.Errorf("trees.rules[%d]: invalid or duplicate remainder %d", i, v)
			}
			seen[v] = true
		}
		if r.Zone == nil && r.HashMod == 0 {
			unconditional[t.Base] = true
		}
	}
	sc := d.Scattering
	if sc.CycleEvery < 1 || sc.CycleEvery > 1<<28 || sc.OverrideEvery < 1 || sc.OverrideEvery > 1<<28 || len(sc.Bases) == 0 || len(sc.Bases) > 128 || len(sc.Overrides) > 1024 {
		return fmt.Errorf("trees.scattering: invalid base list or hash scale")
	}
	for _, base := range sc.Bases {
		if !bases[base] {
			return fmt.Errorf("trees.scattering: no types for base %q", base)
		}
	}
	for i, b := range sc.Overrides {
		z := b.Zone
		if !bases[b.Base] || z[0] < 0 || z[1] < 0 || z[0] > z[2] || z[1] > z[3] || z[2] >= 200 || z[3] >= 128 || b.Mod <= 0 || b.Mod > 65535 || b.RemainderNot < 0 || b.RemainderNot >= b.Mod {
			return fmt.Errorf("trees.scattering.overrides[%d]: invalid zone, base, or hash selector", i)
		}
	}
	for _, t := range d.Types {
		if bases[t.Base] && !unconditional[t.Base] {
			return fmt.Errorf("trees.rules: missing fallback for base %q", t.Base)
		}
	}
	return nil
}

func validateTreeReferences(t *TreeDocument, o *ObjectDocument) error {
	bases := map[string]bool{}
	sprites := map[string]bool{}
	for _, obj := range o.Objects {
		if o.GroundProfiles[obj.Ground].Kind == "tree" {
			if obj.Width != 1 || obj.Depth != 1 {
				return fmt.Errorf("tree base %q must reserve one cell", obj.ID)
			}
			bases[obj.ID] = true
		}
	}
	for _, sp := range o.Sprites {
		sprites[sp.ID] = true
	}
	used := map[string]bool{}
	for _, def := range t.Types {
		if !bases[def.Base] {
			return fmt.Errorf("tree %q: unknown or nontree object base %q", def.ID, def.Base)
		}
		if !sprites[def.Sprite] {
			return fmt.Errorf("tree %q: unknown object sprite %q", def.ID, def.Sprite)
		}
		if def.LeafSprite != "" && !sprites[def.LeafSprite] {
			return fmt.Errorf("tree %q: unknown leaf_sprite %q", def.ID, def.LeafSprite)
		}
		used[def.Base] = true
	}
	for _, obj := range o.Objects {
		if bases[obj.ID] && !used[obj.ID] {
			return fmt.Errorf("tree base %q has no types", obj.ID)
		}
	}
	return nil
}

// Freeze pre-content-pack identity independently of future bundled defaults.
// This snapshot is only for reads of old saves and historic collision recovery.
//
//go:embed legacy/trees-9d70c09.v1.json
var historicTreeJSON []byte

var historicTreeDoc = sync.OnceValue(func() *TreeDocument {
	d := new(TreeDocument)
	if err := json.Unmarshal(historicTreeJSON, d); err != nil {
		panic(err)
	}
	if err := validateTrees(d); err != nil {
		panic(err)
	}
	return d
})

func LegacyTree(base string, col, row int, hash uint32) (TreeSpec, bool) {
	return historicTreeDoc().Choose(base, col, row, hash)
}
func LegacyTreeByID(id string) (TreeSpec, bool) { return historicTreeDoc().Lookup(id) }
