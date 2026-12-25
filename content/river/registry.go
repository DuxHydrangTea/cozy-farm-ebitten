// Package rivercontent loads the River simulation and render registry without a
// window, GPU, art decoder, or network. A process selects its registry before
// creating any worlds. Stored object identities are independent of the digest.
package rivercontent

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

const SchemaVersion = 1
const maxDocBytes = 2 << 20
const maxDepth = 48
const maxTokens = 256 << 10

//go:embed objects.v1.json trees.v1.json terrain.v1.json town.v1.json town-life.v1.json town-animals.v1.json interior.v1.json
var bundledDocs embed.FS

var filenames = [...]string{"objects.v1.json", "trees.v1.json", "terrain.v1.json", "town.v1.json", "town-life.v1.json", "town-animals.v1.json", "interior.v1.json"}

// Registry is one coherent, validated snapshot. Its documents and their slices
// and maps are borrowed read-only. LoadDir/Bundled return independent versions;
// Activate publishes a fresh copy, never the caller's mutable input.
type Registry struct {
	Objects     ObjectDocument
	Trees       TreeDocument
	Terrain     TerrainSpec
	Town        TownSpec
	TownLife    TownLifeDocument
	TownAnimals *TownAnimals
	Interior    *InteriorDocument
	digest      string
	source      [len(filenames)][]byte
}

// Digest identifies parsed, versioned gameplay AND art definitions. Whitespace,
// object member order and the working directory have no effect. Array order is
// retained, as it can matter for deterministic rule priority.
func (r *Registry) Digest() string {
	if r == nil {
		return ""
	}
	return r.digest
}

func (r *Registry) contentDigest() (string, error) {
	wire := struct {
		Domain      string            `json:"domain"`
		Schema      int               `json:"schema"`
		Objects     ObjectDocument    `json:"objects"`
		Trees       TreeDocument      `json:"trees"`
		Terrain     TerrainSpec       `json:"terrain"`
		Town        TownSpec          `json:"town"`
		TownLife    TownLifeDocument  `json:"town_life"`
		TownAnimals *TownAnimals      `json:"town_animals,omitempty"`
		Interior    *InteriorDocument `json:"interior,omitempty"`
	}{"cozyfarm.river.content", SchemaVersion, r.Objects, r.Trees, r.Terrain, r.Town, r.TownLife, r.TownAnimals, r.Interior}
	b, err := json.Marshal(wire)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

var errNoTownAnimals = errors.New("town animal companion absent")

var errLegacyTownLife = errors.New("town life companion absent from earlier layout")

func readDocs(open func(string) (fs.File, error)) (*Registry, error) {
	var docs [len(filenames)][]byte
	for i, name := range filenames {
		f, err := open(name)
		if i == 5 && errors.Is(err, errNoTownAnimals) {
			continue
		}
		if i == 4 && errors.Is(err, errLegacyTownLife) {
			docs[i] = []byte(`{"version":1,"routines":[]}`)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("river content %s: %w", name, err)
		}
		st, e := f.Stat()
		if e != nil {
			f.Close()
			return nil, fmt.Errorf("river content %s: %w", name, e)
		}
		if !st.Mode().IsRegular() || st.Size() <= 0 || st.Size() > maxDocBytes {
			f.Close()
			return nil, fmt.Errorf("river content %s: expected nonempty regular JSON file of at most %d bytes", name, maxDocBytes)
		}
		b, e := io.ReadAll(io.LimitReader(f, maxDocBytes+1))
		ce := f.Close()
		if e != nil {
			return nil, fmt.Errorf("river content %s: %w", name, e)
		}
		if ce != nil {
			return nil, fmt.Errorf("river content %s: %w", name, ce)
		}
		if len(b) > maxDocBytes {
			return nil, fmt.Errorf("river content %s: exceeds %d bytes", name, maxDocBytes)
		}
		docs[i] = b
	}
	return decodeDocs(docs)
}

func decodeDocs(docs [len(filenames)][]byte) (*Registry, error) {
	r := &Registry{source: docs}
	for i, target := range []any{&r.Objects, &r.Trees, &r.Terrain, &r.Town, &r.TownLife} {
		if e := decodeDocument(docs[i], target); e != nil {
			return nil, fmt.Errorf("river content %s: %w", filenames[i], e)
		}
	}
	if e := validateObjects(&r.Objects); e != nil {
		return nil, fmt.Errorf("river content %s: %w", filenames[0], e)
	}
	if e := validateTrees(&r.Trees); e != nil {
		return nil, fmt.Errorf("river content %s: %w", filenames[1], e)
	}
	if e := validateTerrain(&r.Terrain); e != nil {
		return nil, fmt.Errorf("river content %s: %w", filenames[2], e)
	}
	if e := validateGateSole(&r.Objects, r.Terrain.PlayerSole); e != nil {
		return nil, fmt.Errorf("river content %s and %s: %w", filenames[0], filenames[2], e)
	}
	if e := validateTreeReferences(&r.Trees, &r.Objects); e != nil {
		return nil, fmt.Errorf("river content %s ↔ %s: %w", filenames[1], filenames[0], e)
	}
	if e := validateTown(&r.Town, &r.Objects, r.Terrain.PlayerSole); e != nil {
		return nil, fmt.Errorf("river content %s: %w", filenames[3], e)
	}
	if e := validateTownLife(&r.TownLife, &r.Town, r.Terrain.PlayerSole); e != nil {
		return nil, fmt.Errorf("river content %s: %w", filenames[4], e)
	}
	if docs[5] != nil {
		r.TownAnimals = new(TownAnimals)
		if err := decodeDocument(docs[5], r.TownAnimals); err != nil {
			return nil, fmt.Errorf("%s: %w", filenames[5], err)
		}
		if err := validateAnimals(r.TownAnimals, &r.Town); err != nil {
			return nil, fmt.Errorf("%s: %w", filenames[5], err)
		}
	}
	if docs[6] != nil {
		doc := new(InteriorDocument)
		if err := decodeDocument(docs[6], doc); err != nil {
			return nil, fmt.Errorf("%s: %w", filenames[6], err)
		}
		if err := validateInterior(doc, r.Terrain.PlayerSole); err != nil {
			return nil, fmt.Errorf("%s: %w", filenames[6], err)
		}
		if doc.Room != nil {
			r.Interior = doc
		}
	}
	var e error
	r.digest, e = r.contentDigest()
	return r, e
}

// LoadDir loads the complete pack or returns an error, without changing the
// active registry. File opens stay rooted, including through symlinks/junctions.
// Never silently fall back to defaults for a user-selected invalid directory.
func LoadDir(dir string) (*Registry, error) {
	if dir == "" {
		return nil, errors.New("river content: empty directory")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("river content directory %q: %w", dir, err)
	}
	defer root.Close()
	return readDocs(func(name string) (fs.File, error) {
		// Previous v1 packs had three documents. Only genuine absence opts in
		// to the shipped scene. A broken symlink, unreadable or invalid authored
		// town must be reported instead of silently replacing the author's work.
		if name == filenames[3] {
			if _, e := root.Lstat(name); errors.Is(e, fs.ErrNotExist) {
				return bundledDocs.Open(name)
			} else if e != nil {
				return nil, e
			}
		}
		if name == filenames[4] {
			if _, e := root.Lstat(name); errors.Is(e, fs.ErrNotExist) {
				// Three-file packs receive the whole bundled town. Existing authored
				// towns keep their own static cast until they opt in to a life schedule.
				if _, te := root.Lstat(filenames[3]); errors.Is(te, fs.ErrNotExist) {
					return bundledDocs.Open(name)
				} else if te != nil {
					return nil, te
				}
				return nil, errLegacyTownLife
			} else if e != nil {
				return nil, e
			}
		}
		if name == filenames[5] {
			if _, e := root.Lstat(name); errors.Is(e, fs.ErrNotExist) {
				// A real three-document pack opts into the complete bundled town; a
				// custom town never receives animals with coordinates authored for ours.
				if _, te := root.Lstat(filenames[3]); errors.Is(te, fs.ErrNotExist) {
					return bundledDocs.Open(name)
				} else if te != nil {
					return nil, te
				}
				return nil, errNoTownAnimals
			} else if e != nil {
				return nil, e
			}
		}
		if name == filenames[6] {
			if _, e := root.Lstat(name); errors.Is(e, fs.ErrNotExist) {
				return bundledDocs.Open(name)
			} else if e != nil {
				return nil, e
			}
		}
		return root.Open(name)
	})
}

// Bundled returns a fresh snapshot of the shipped documents.
func Bundled() (*Registry, error) { return readDocs(bundledDocs.Open) }

var active atomic.Pointer[Registry]
var first = sync.OnceValue(func() *Registry {
	r, e := Bundled()
	if e != nil {
		panic(fmt.Sprintf("invalid built-in River registry: %v", e))
	}
	return r
})

// Active returns the process snapshot, read-only. The shipped documents are
// the default even for headless consumers that have no asset directory.
func Active() *Registry {
	if r := active.Load(); r != nil {
		return r
	}
	active.CompareAndSwap(nil, first())
	return active.Load()
}

// Activate is a startup operation, not an in-world editor. Build fresh derived
// lookups from privately retained validated source bytes before publication.
func Activate(r *Registry) error {
	if r == nil || r.digest == "" {
		return errors.New("river content: expected a validated registry")
	}
	d, e := r.contentDigest()
	if e != nil {
		return fmt.Errorf("river content: cannot verify registry: %w", e)
	}
	if d != r.digest {
		return errors.New("river content: registry changed after validation; reload its JSON directory")
	}
	frozen, e := decodeDocs(r.source)
	if e != nil {
		return e
	}
	if frozen.digest != d {
		return errors.New("river content: source and registry disagree")
	}
	active.Store(frozen)
	return nil
}

func validID(s string) bool {
	if len(s) == 0 || len(s) > 80 || s[0] < 'a' || s[0] > 'z' || strings.Contains(s, "..") {
		return false
	}
	for _, c := range s {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// Assets are portable, slash-separated paths relative to the selected art
// root. No Windows device names, drive/ADS forms, shell or control characters.
func validAssetPath(s string) bool {
	if len(s) == 0 || len(s) > 512 || !fs.ValidPath(s) || s == "." || strings.ContainsAny(s, `\:<>|"?*`) {
		return false
	}
	for _, c := range s {
		if unicode.IsControl(c) {
			return false
		}
	}
	for _, p := range strings.Split(s, "/") {
		if len(p) > 180 || strings.HasSuffix(p, ".") || strings.HasSuffix(p, " ") {
			return false
		}
		base, _, _ := strings.Cut(p, ".")
		base = strings.ToUpper(strings.TrimRight(base, " "))
		switch base {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$", "CLOCK$":
			return false
		}
		if strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT") {
			tail := []rune(base[3:])
			if len(tail) == 1 && strings.ContainsRune("0123456789¹²³", tail[0]) {
				return false
			}
		}
	}
	return true
}

// The standard decoder alone accepts duplicate keys, case-folded member
// names and the wrong length for fixed Go arrays. Configuration is an authored
// protocol: reject those (at the original JSON location) before decoding.
type fieldInfo struct {
	typ      reflect.Type
	required bool
}

var fieldCache sync.Map // reflect.Type -> map[string]fieldInfo
func fields(t reflect.Type) map[string]fieldInfo {
	if v, ok := fieldCache.Load(t); ok {
		return v.(map[string]fieldInfo)
	}
	m := map[string]fieldInfo{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		m[name] = fieldInfo{f.Type, !strings.Contains(","+options+",", ",omitempty,") || f.Tag.Get("required") == "true"}
	}
	fieldCache.Store(t, m)
	return m
}

var unmarshalerType = reflect.TypeFor[json.Unmarshaler]()

func decodeDocument(b []byte, target any) error {
	if len(b) == 0 || len(b) > maxDocBytes || !utf8.Valid(b) {
		return errors.New("invalid UTF-8, empty, or oversized JSON document")
	}
	typ := reflect.TypeOf(target)
	if typ == nil || typ.Kind() != reflect.Pointer || typ.Elem().Kind() != reflect.Struct {
		return errors.New("schema must be a struct pointer")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	n := 0
	if err := value(dec, typ.Elem(), "$", 0, &n); err != nil {
		return err
	}
	if _, e := dec.Token(); e != io.EOF {
		if e == nil {
			return errors.New("unexpected trailing JSON value")
		}
		return fmt.Errorf("trailing data: %w", e)
	}
	dec = json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if e := dec.Decode(target); e != nil {
		return e
	}
	return nil
}

func value(d *json.Decoder, t reflect.Type, path string, depth int, n *int) error {
	*n++
	if depth > maxDepth || *n > maxTokens {
		return fmt.Errorf("%s: JSON complexity limit exceeded", path)
	}
	tok, err := d.Token()
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	// A missing optional member is supported. Explicit null is not a typed
	// number, string, vector or nested definition.
	if path == "$.version" {
		no, ok := tok.(json.Number)
		if !ok || no.String() != "1" {
			return fmt.Errorf("$.version: unsupported schema version %v (expected integer %d)", tok, SchemaVersion)
		}
	}
	if tok == nil {
		return fmt.Errorf("%s: null is not a content definition", path)
	}
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t != nil && reflect.PointerTo(t).Implements(unmarshalerType) {
		t = nil
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		var known map[string]fieldInfo
		var mapElem reflect.Type
		if t != nil {
			if t.Kind() == reflect.Struct {
				known = fields(t)
			} else if t.Kind() == reflect.Map {
				mapElem = t.Elem()
			} else if t.Kind() != reflect.Interface {
				return fmt.Errorf("%s: unexpected object for %s", path, t)
			}
		}
		seen := map[string]bool{}
		for d.More() {
			k, e := d.Token()
			if e != nil {
				return fmt.Errorf("%s: %w", path, e)
			}
			key, ok := k.(string)
			if !ok {
				return fmt.Errorf("%s: expected a member name", path)
			}
			if len(key) > 256 {
				return fmt.Errorf("%s: oversized member name", path)
			}
			if seen[key] {
				return fmt.Errorf("%s: duplicate member %q", path, key)
			}
			seen[key] = true
			next := mapElem
			if known != nil {
				f, yes := known[key]
				if !yes {
					return fmt.Errorf("%s: unknown member %q (names are case-sensitive)", path, key)
				}
				next = f.typ
			}
			if e = value(d, next, path+"."+key, depth+1, n); e != nil {
				return e
			}
		}
		if path == "$" && !seen["version"] {
			return errors.New("$.version: required schema version missing")
		}
		for name, f := range known {
			if f.required && !seen[name] {
				return fmt.Errorf("%s.%s: required member missing", path, name)
			}
		}
	case '[':
		var elem reflect.Type
		size := -1
		if t != nil {
			switch t.Kind() {
			case reflect.Array:
				size = t.Len()
				elem = t.Elem()
			case reflect.Slice:
				elem = t.Elem()
			case reflect.Interface:
			default:
				return fmt.Errorf("%s: unexpected array for %s", path, t)
			}
		}
		i := 0
		for d.More() {
			if size >= 0 && i >= size {
				return fmt.Errorf("%s: expected exactly %d entries", path, size)
			}
			if e := value(d, elem, fmt.Sprintf("%s[%d]", path, i), depth+1, n); e != nil {
				return e
			}
			i++
		}
		if size >= 0 && i != size {
			return fmt.Errorf("%s: expected exactly %d entries, got %d", path, size, i)
		}
	default:
		return fmt.Errorf("%s: unexpected delimiter %q", path, delim)
	}
	if _, e := d.Token(); e != nil {
		return fmt.Errorf("%s: %w", path, e)
	}
	return nil
}
