package save

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"cozyfarm.local/golang/internal/farm"
)

const optionsFile = "go-options-v1.json"
const optionsMax = 4096

// Preferences deliberately live outside progress, as in the original game's settings store.
type Preferences struct {
	ReducedMotion bool   `json:"reduced_motion"`
	Overview      bool   `json:"overview"`
	HighContrast  bool   `json:"high_contrast"`
	Diagnostics   bool   `json:"diagnostics"`
	BarCustom     bool   `json:"bar_custom"`
	BarLayout     [9]int `json:"bar_layout"`
	Vietnamese    bool   `json:"vietnamese_ui"`
}
type prefsEnvelope struct {
	Version int         `json:"go_options_version"`
	Prefs   Preferences `json:"preferences"`
}

func (p Preferences) normalize() (Preferences, error) {
	for _, i := range p.BarLayout {
		if i < 0 || i >= farm.NumItems {
			return Preferences{}, bad("options hotbar item")
		}
	}
	if !p.BarCustom {
		p.BarLayout = [9]int{}
		return p, nil
	}
	if p.BarLayout[0] != farm.Hands {
		return Preferences{}, bad("options hands slot")
	}
	// Original hotbar accepts fertilizer, sowing seed or fodder, including duplicated bindings.
	for _, i := range p.BarLayout[1:] {
		if i == farm.Fertilizer || farm.SeedCrop(i) != 0 {
			continue
		}
		switch i {
		case farm.Wheat, farm.Berry, farm.Melon, farm.Pumpkin, farm.SnowTurnip, farm.Sunflower, farm.MoonPlum:
		default:
			return Preferences{}, bad("ineligible hotbar item")
		}
	}
	return p, nil
}
func prefsBytes(p Preferences) ([]byte, error) {
	p, e := p.normalize()
	if e != nil {
		return nil, e
	}
	return json.MarshalIndent(prefsEnvelope{1, p}, "", "  ")
}
func decodePrefs(b []byte) (Preferences, error) {
	if len(b) == 0 || len(b) > optionsMax {
		return Preferences{}, bad("options size")
	}
	v, e := tree(b)
	if e != nil {
		return Preferences{}, e
	}
	m, ok := v.(map[string]any)
	if !ok {
		return Preferences{}, bad("options envelope")
	}
	n, ok := m["go_options_version"].(json.Number)
	if !ok {
		return Preferences{}, bad("options version")
	}
	ver, e := n.Int64()
	if e != nil || ver < 1 {
		return Preferences{}, bad("options version")
	}
	if ver != 1 {
		return Preferences{}, ErrVersion
	}
	template, _ := prefsBytes(Preferences{})
	shape, _ := tree(template)
	if !sameShape(shape, v) {
		return Preferences{}, bad("options schema")
	}
	var payload prefsEnvelope
	if e = json.Unmarshal(b, &payload); e != nil {
		return Preferences{}, bad("options values")
	}
	return payload.Prefs.normalize()
}
func (s Store) preferencesPath() string { return filepath.Join(s.base, profileFolder, optionsFile) }
func (s Store) optionRevision(b []byte) Revision {
	r := Revision{path: s.preferencesPath(), exists: b != nil}
	if b != nil {
		r.digest = sha256.Sum256(b)
	}
	return r
}
func readPrefsAt(r *os.Root) ([]byte, error) {
	i, e := r.Lstat(optionsFile)
	if e != nil {
		return nil, e
	}
	if !i.Mode().IsRegular() || i.Size() < 1 || i.Size() > optionsMax {
		return nil, ErrProtected
	}
	f, e := r.Open(optionsFile)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	return readBounded(f, i)
}

// ObservePreferences is read-only. A missing file yields a usable create-only stamp.
func (s Store) ObservePreferences() (Preferences, Revision, error) {
	r, e := s.root(false)
	if e != nil {
		if errors.Is(e, os.ErrNotExist) {
			return Preferences{}, s.optionRevision(nil), e
		}
		return Preferences{}, Revision{}, e
	}
	defer r.Close()
	b, e := readPrefsAt(r)
	if e != nil {
		if errors.Is(e, os.ErrNotExist) {
			return Preferences{}, s.optionRevision(nil), e
		}
		return Preferences{}, Revision{}, e
	}
	p, e := decodePrefs(b)
	if e != nil {
		return Preferences{}, Revision{}, e
	}
	return p, s.optionRevision(b), nil
}

// SavePreferences is explicit and checks the last observed profile revision under the writer lease.
// It never writes the progress file, and never rewrites a semantically unchanged setting.
func (s Store) SavePreferences(p Preferences, expected *Revision) error {
	if expected == nil || expected.path != s.preferencesPath() {
		return ErrProtected
	}
	target, e := p.normalize()
	if e != nil {
		return e
	}
	b, e := prefsBytes(target)
	if e != nil {
		return e
	}
	r, e := s.root(true)
	if e != nil {
		return e
	}
	defer r.Close()
	release, e := acquireWriter(r)
	if e != nil {
		return e
	}
	defer release()
	old, e := readPrefsAt(r)
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	if *expected != s.optionRevision(old) {
		return ErrProtected
	}
	if e == nil {
		current, e := decodePrefs(old)
		if e != nil {
			return e
		}
		if current == target || bytes.Equal(old, b) {
			return nil
		}
	}
	if e = replace(r, optionsFile, b); e != nil {
		return e
	}
	*expected = s.optionRevision(b)
	return nil
}
