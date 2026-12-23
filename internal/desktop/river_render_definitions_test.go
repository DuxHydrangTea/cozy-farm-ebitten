package desktop

import (
	rc "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
	"strings"
	"testing"
)

func TestRiverRenderContractUsesSuppliedRegistry(t *testing.T) {
	base, e := rc.Bundled()
	if e != nil {
		t.Fatal(e)
	}
	if e = CheckRiverRenderDefinitions(base); e != nil {
		t.Fatal(e)
	}
	existing := base.Objects.Sprites[0]
	existing.ID = "test.sprite"
	existing.Path = "Trees/Maple.PNG"
	base.Objects.Sprites = append(base.Objects.Sprites, existing)
	sources, e := riverRenderSources(base)
	if e != nil {
		t.Fatal(e)
	}
	if sources[len(sources)-1].name != existing.Path {
		t.Fatalf("changed case or extension: %q", sources[len(sources)-1].name)
	}
	last := len(base.Objects.Sprites) - 1
	base.Objects.Sprites[last].ID = "water"
	if e = CheckRiverRenderDefinitions(base); e == nil || !strings.Contains(e.Error(), "water") {
		t.Fatalf("reserved renderer key: %v", e)
	}
	base.Objects.Sprites[last] = existing
	base.Objects.Objects[r.Bloom].Sprite = "test.sprite"
	base.Objects.Sprites[last].Source = [4]int{0, 0, 8, 8}
	if e = CheckRiverRenderDefinitions(base); e == nil || !strings.Contains(e.Error(), "test.sprite") {
		t.Fatalf("unusable authored Bloom sprite in supplied registry: %v", e)
	}
}
