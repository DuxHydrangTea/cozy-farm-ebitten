package rivercontent

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type registryTestSchema struct {
	Version int     `json:"version"`
	Shape   [4]int  `json:"shape"`
	Opt     *[2]int `json:"opt,omitempty"`
	Parts   map[string]struct {
		Source [2]int `json:"source"`
	} `json:"parts,omitempty"`
}

func TestRegistryStrictWireSchema(t *testing.T) {
	ok := `{"shape":[-3,-2,3,0],"version":1,"parts":{"a":{"source":[0,0]}}}`
	var cfg registryTestSchema
	if e := decodeDocument([]byte(ok), &cfg); e != nil {
		t.Fatal(e)
	}
	tests := map[string]string{
		`{"version":1}`:                                          "shape",
		`{"shape":[1,2,3,4]}`:                                    "version",
		`{"Version":1,"shape":[1,2,3,4]}`:                        "unknown",
		`{"version":1,"shape":[1,2,3,4],"shape":[1,2,3,4]}`:      "duplicate",
		`{"version":1,"shape":[1,2,3,4],"\u0073hape":[1,2,3,4]}`: "duplicate",
		`{"version":1,"shape":[1,2,3,4],"parts":{"a":{"source":[0,0],"source":[0,0]}}}`: "duplicate",
		`{"version":1,"shape":[1,2]}`:                                        "exactly 4",
		`{"version":1,"shape":[1,2,3,4,5]}`:                                  "exactly 4",
		`{"version":1,"shape":[1,2,3,4],"opt":[1]}`:                          "exactly 2",
		`{"version":1,"shape":[1,2,3,4],"parts":{"a":{"Source":[1,2]}}}`:     "unknown",
		`{"version":1,"shape":[1,2,3,4],"parts":{"bad":{"source":[0,0,0]}}}`: "exactly 2",
		`{"version":1,"shape":[1,2,3,4]}{}`:                                  "trailing",
		`{"version":1,"shape":null}`:                                         "null",
		`{"version":1,"shape":[1,1e60,3,4]}`:                                 "cannot",
		`{"version":"1","shape":[1,2,3,4]}`:                                  "version",
		`{"version":2,"shape":[1,2,3,4]}`:                                    "unsupported",
		`{"version":1,"shape":[0,1,2,3],"oops":0}`:                           "unknown",
		string([]byte{0xff, 0}):                                              "UTF-8",
	}
	for input, msg := range tests {
		var item registryTestSchema
		if e := decodeDocument([]byte(input), &item); e == nil || !strings.Contains(e.Error(), msg) {
			t.Errorf("invalid input accepted or unexplained: %q: %v", input, e)
		}
	}
}

func TestRegistryRejectsNonportablePathsAndIDs(t *testing.T) {
	for _, v := range []string{"../outside.png", "/abs/a.png", `C:\file.png`, "C:/bad", "//host/unc/a", "CON.png", "a/LPT9.png", "a/COM¹.png", "a/NUL .txt", "foo/./a.png", "a/file.png:stream", "a/..", "a/FILE.png.", "a/b?", "a/son\u0000.png", "a\\b.png", "."} {
		if validAssetPath(v) {
			t.Errorf("accepted unsafe path %q", v)
		}
	}
	for _, v := range []string{"Trees/Medium_Oak_Tree.png", "Outdoor decoration/Bench 1.png", "Cây/sồi.png"} {
		if !validAssetPath(v) {
			t.Errorf("bad rejection %q", v)
		}
	}
	for _, v := range []string{"", "../a", "a..b", "1tree", "tree a", "tree/elm", "MAPLE", "\na"} {
		if validID(v) {
			t.Errorf("accepted unstable ID: %q", v)
		}
	}
	if !validID("tree.maple-v2_a") {
		t.Fatal("valid species ID rejected")
	}
}

func testDocuments(t *testing.T, dir string) {
	t.Helper()
	for _, name := range filenames {
		b, e := bundledDocs.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
}
func editDocument(t *testing.T, dir, name string, fn func(map[string]any)) {
	t.Helper()
	p := filepath.Join(dir, name)
	b, e := os.ReadFile(p)
	if e != nil {
		t.Fatal(e)
	}
	var doc map[string]any
	if e = json.Unmarshal(b, &doc); e != nil {
		t.Fatal(e)
	}
	fn(doc)
	b, e = json.MarshalIndent(doc, "  ", "\t")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
}

func TestRiverContentCanonicalIdentityAndActivation(t *testing.T) {
	original := active.Load()
	t.Cleanup(func() { active.Store(original) })
	a, e := Bundled()
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	testDocuments(t, dir)
	for _, name := range filenames {
		editDocument(t, dir, name, func(map[string]any) {})
	}
	b, e := LoadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	if len(a.Digest()) != 64 || b.Digest() != a.Digest() {
		t.Fatal("formatting or sorted object keys changed identity", a.Digest(), b.Digest())
	}
	if e = Activate(b); e != nil {
		t.Fatal(e)
	}
	old := Active()
	name := old.Objects.Objects[0].Name
	b.Objects.Objects[0].Name = name + " changed after loading"
	if old.Objects.Objects[0].Name != name || Activate(b) == nil || Active() != old {
		t.Fatal("activation exposed mutable input or silently installed changed data")
	}
	if Activate(nil) == nil || Activate(new(Registry)) == nil || Active() != old {
		t.Fatal("accepted a partial or forged registry")
	}
	editDocument(t, dir, filenames[0], func(d map[string]any) {
		obj := d["objects"].([]any)[0].(map[string]any)
		obj["name"] = name + " authored"
	})
	edited, e := LoadDir(dir)
	if e != nil {
		t.Fatal(e)
	}
	if edited.Digest() == a.Digest() || Active() != old {
		t.Fatal("authored edit has no identity or LoadDir activated it")
	}
	if e = Activate(edited); e != nil {
		t.Fatal(e)
	}
	if Active().Digest() != edited.Digest() || Active().Objects.Objects[0].Name != name+" authored" {
		t.Fatal("selected content missing after activation")
	}
}

func TestRegistryInvalidDirectoryDoesNotReplaceSelectedContent(t *testing.T) {
	before := Active()
	dir := t.TempDir()
	if _, e := LoadDir(dir); e == nil || !strings.Contains(e.Error(), "objects.v1.json") {
		t.Fatal("missing config did not fail", e)
	}
	testDocuments(t, dir)
	editDocument(t, dir, filenames[0], func(d map[string]any) { delete(d["objects"].([]any)[0].(map[string]any), "slot") })
	if _, e := LoadDir(dir); e == nil || !strings.Contains(e.Error(), "slot") {
		t.Fatal("missing stable slot silently became zero", e)
	}
	testDocuments(t, dir)
	editDocument(t, dir, filenames[1], func(d map[string]any) { d["types"].([]any)[0].(map[string]any)["sprite"] = "nonexistent-atlas-id" })
	if _, e := LoadDir(dir); e == nil || !strings.Contains(e.Error(), "trees.v1.json") {
		t.Fatal("unresolved tree sprite silently loaded", e)
	}
	testDocuments(t, dir)
	if e := os.WriteFile(filepath.Join(dir, filenames[2]), bytes.Repeat([]byte{' '}, maxDocBytes+1), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := LoadDir(dir); e == nil || !strings.Contains(e.Error(), "at most") {
		t.Fatal("oversized document accepted", e)
	}
	if Active() != before {
		t.Fatal("failed load published part of the registry")
	}
}

func TestRegistryDoesNotFollowOutsideSymlink(t *testing.T) {
	dir, out := t.TempDir(), t.TempDir()
	testDocuments(t, dir)
	testDocuments(t, out)
	target := filepath.Join(dir, filenames[2])
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(out, filenames[2]), target); err != nil {
		t.Skip("OS does not permit creating test symlinks:", err)
	}
	if _, err := LoadDir(dir); err == nil {
		t.Fatal("followed config symlink outside the selected directory")
	}
}

func TestRegistryRejectsPlayerSoleBlockingGate(t *testing.T) {
	dir := t.TempDir()
	testDocuments(t, dir)
	editDocument(t, dir, "terrain.v1.json", func(doc map[string]any) {
		// Valid 12-by-4 sole, but its sides now reach the hinge of a centered gate.
		sole := doc["player_sole"].(map[string]any)
		sole["left"], sole["right"], sole["bottom"] = -6, 6, 2
	})
	r, err := LoadDir(dir)
	if r != nil || err == nil {
		t.Fatalf("unwalkable configured gate accepted: %v", err)
	}
	for _, want := range []string{"objects.v1.json", "terrain.v1.json", "gate.", "overlaps terrain.player_sole"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("unhelpful gate/sole error: %v", err)
		}
	}
}
