package rivercontent

import (
	"strings"
	"testing"
)

func TestTownFrameDefaultsAndLegacyArtGuard(t *testing.T) {
	dir := t.TempDir()
	testDocuments(t, dir)
	const town = "town.v1.json"
	mod, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(mod.Town.Frames) != 2 {
		t.Fatal("only the cottage and direction sign should change", mod.Town.Frames)
	}
	expect := map[string]TownFrame{
		"shed": {Sprite: "shed", IfAsset: "Buildings/Buildings/Unique_Buildings/Shed/Shed_Base_Red.png", Source: [4]int{13, 6, 70, 93}, DrawOffset: [2]int{0, 1}},
		"sign": {Sprite: "sign", IfAsset: "Outdoor decoration/Signs.png", Source: [4]int{0, 16, 16, 32}},
	}
	for _, f := range mod.Town.Frames {
		if expect[f.Sprite] != f {
			t.Fatal("not the measured local frame", f)
		}
	}
	editDocument(t, dir, town, func(x map[string]any) { delete(x, "frames") })
	old, err := LoadDir(dir)
	if err != nil || len(old.Town.Frames) != 0 || old.Digest() == mod.Digest() {
		t.Fatal("explicit older town must retain its original crops and identity", err)
	}
	// A preregistered, renamed artist sprite is legal in an explicit old town;
	// no built-in frame is allowed to look the sprite up or resize it by name.
	editDocument(t, dir, "objects.v1.json", func(x map[string]any) {
		for _, s := range x["sprites"].([]any) {
			v := s.(map[string]any)
			if v["id"] == "sign" {
				v["id"] = "author-sign"
				v["path"] = "Custom/AuthorSign.png"
			}
		}
		for _, o := range x["objects"].([]any) {
			v := o.(map[string]any)
			if v["sprite"] == "sign" {
				v["sprite"] = "author-sign"
			}
		}
	})
	editDocument(t, dir, town, func(x map[string]any) {
		for _, raw := range x["fixtures"].([]any) {
			v := raw.(map[string]any)
			if v["sprite"] == "sign" {
				v["sprite"] = "author-sign"
			}
		}
	})
	oldRenamed, err := LoadDir(dir)
	if err != nil || len(oldRenamed.Town.Frames) != 0 {
		t.Fatal("renamed old reference", err)
	}
	testDocuments(t, dir)
	// Fixture physics would not fit this tiny frame. With a different source
	// PNG the guard is inactive and we must keep the actual registered art.
	editDocument(t, dir, town, func(x map[string]any) {
		f := x["frames"].([]any)[1].(map[string]any)
		f["source"] = []int{0, 0, 1, 1}
		x["fixtures"] = append(x["fixtures"].([]any), map[string]any{"id": "qa-sign-registration", "name": "Sign", "sprite": "sign", "cell": []int{1, 1}, "solid": []int{-2, 1, 3, 7}, "service": "none"})
	})
	if r, e := LoadDir(dir); r != nil || e == nil || !strings.Contains(e.Error(), "town.frames") {
		t.Fatalf("detached active collider not caught: %v", e)
	}
	editDocument(t, dir, "objects.v1.json", func(x map[string]any) {
		for _, s := range x["sprites"].([]any) {
			v := s.(map[string]any)
			if v["id"] == "sign" {
				v["path"] = "Custom/Repaint.png"
			}
		}
	})
	custom, e := LoadDir(dir)
	if e != nil || custom.Digest() == mod.Digest() {
		t.Fatal("wrong PNG must retain its original, independently valid crop", e)
	}
}

func TestTownFrameRejectsBadAuthorship(t *testing.T) {
	frame := func(x map[string]any) map[string]any { return x["frames"].([]any)[0].(map[string]any) }
	for title, mutate := range map[string]func(map[string]any){
		"bad route":          func(x map[string]any) { frame(x)["if_asset"] = "../outside.png" },
		"non PNG":            func(x map[string]any) { frame(x)["if_asset"] = "Sprites/house.jpg" },
		"missing texture ID": func(x map[string]any) { frame(x)["sprite"] = "absent-object" },
		"duplicate":          func(x map[string]any) { x["frames"] = append(x["frames"].([]any), frame(x)) },
		"too many": func(x map[string]any) {
			a := make([]any, 65)
			for i := range a {
				a[i] = frame(x)
			}
			x["frames"] = a
		},
		"bad crop":                  func(x map[string]any) { frame(x)["source"] = []int{2047, 0, 93, 93} },
		"zero size":                 func(x map[string]any) { frame(x)["source"] = []int{0, 0, 0, 1} },
		"wrong dims":                func(x map[string]any) { frame(x)["source"] = []int{3, 5} },
		"invalid offset":            func(x map[string]any) { frame(x)["draw_offset"] = []int{0, 17} },
		"missing explicit origin":   func(x map[string]any) { delete(frame(x), "draw_offset") },
		"null rather than omission": func(x map[string]any) { x["frames"] = nil },
	} {
		t.Run(title, func(t *testing.T) {
			dir := t.TempDir()
			testDocuments(t, dir)
			editDocument(t, dir, "town.v1.json", mutate)
			r, e := LoadDir(dir)
			if r != nil || e == nil || !strings.Contains(e.Error(), "frames") {
				t.Fatalf("invalid frame accepted or too vague: %v", e)
			}
		})
	}
}
