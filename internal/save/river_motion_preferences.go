package save

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// River UI preferences are independent of Classic options and River saves.
// Keep a separate fixed filename and observed revision to prevent accidental
// writes to a progress file or an unrecognized future version.
const riverMotionOptionsFile = "river-ui-options-v1.json"
const riverMotionOptionsMax = 256

type RiverMotionPreferences struct {
	ReducedMotion bool
}

func riverMotionBytes(p RiverMotionPreferences) []byte {
	b, _ := json.Marshal(struct {
		Version int  `json:"river_ui_options_version"`
		Reduced bool `json:"reduced_motion"`
	}{1, p.ReducedMotion})
	return b
}

func decodeRiverMotion(b []byte) (RiverMotionPreferences, error) {
	if len(b) == 0 || len(b) > riverMotionOptionsMax {
		return RiverMotionPreferences{}, bad("River UI options size")
	}
	v, e := tree(b)
	if e != nil {
		return RiverMotionPreferences{}, e
	}
	m, ok := v.(map[string]any)
	if !ok || len(m) != 2 {
		return RiverMotionPreferences{}, bad("River UI options shape")
	}
	n, ok := m["river_ui_options_version"].(json.Number)
	if !ok {
		return RiverMotionPreferences{}, bad("River UI options version")
	}
	ver, e := n.Int64()
	if e != nil || ver < 1 {
		return RiverMotionPreferences{}, bad("River UI options version")
	}
	if ver != 1 {
		return RiverMotionPreferences{}, ErrVersion
	}
	reduced, ok := m["reduced_motion"].(bool)
	if !ok {
		return RiverMotionPreferences{}, bad("River UI options value")
	}
	return RiverMotionPreferences{ReducedMotion: reduced}, nil
}

func (s Store) riverMotionRevision(b []byte) Revision {
	r := Revision{path: filepath.Join(s.base, profileFolder, riverMotionOptionsFile), exists: b != nil}
	if b != nil {
		r.digest = sha256.Sum256(b)
	}
	return r
}

func readRiverMotionAt(r *os.Root) ([]byte, error) {
	i, e := r.Lstat(riverMotionOptionsFile)
	if e != nil {
		return nil, e
	}
	if !i.Mode().IsRegular() || i.Size() <= 0 || i.Size() > riverMotionOptionsMax {
		return nil, ErrProtected
	}
	f, e := r.Open(riverMotionOptionsFile)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	return readBounded(f, i)
}

// ObserveRiverMotion is read-only: absent settings produce a create-only
// revision, malformed/foreign settings yield no writable revision. River
// currently has one default profile; do not cross into a named Classic farm.
func (s Store) ObserveRiverMotion() (RiverMotionPreferences, Revision, error) {
	if s.named.id != "" {
		return RiverMotionPreferences{}, Revision{}, ErrProtected
	}
	r, e := s.defaultRoot(false)
	if e != nil {
		if errors.Is(e, os.ErrNotExist) {
			return RiverMotionPreferences{}, s.riverMotionRevision(nil), e
		}
		return RiverMotionPreferences{}, Revision{}, e
	}
	defer r.Close()
	b, e := readRiverMotionAt(r)
	if e != nil {
		if errors.Is(e, os.ErrNotExist) {
			return RiverMotionPreferences{}, s.riverMotionRevision(nil), e
		}
		return RiverMotionPreferences{}, Revision{}, e
	}
	p, e := decodeRiverMotion(b)
	if e != nil {
		return RiverMotionPreferences{}, Revision{}, e
	}
	return p, s.riverMotionRevision(b), nil
}

// SaveRiverMotion is explicit, observed, and atomic. It never calls a River
// progress writer. No-op saves do not rewrite valid externally formatted data.
func (s Store) SaveRiverMotion(p RiverMotionPreferences, expected *Revision) error {
	if s.named.id != "" || expected == nil || expected.path != s.riverMotionRevision(nil).path {
		return ErrProtected
	}
	r, e := s.defaultRoot(true)
	if e != nil {
		return e
	}
	defer r.Close()
	unlock, e := acquireWriter(r)
	if e != nil {
		return e
	}
	defer unlock()
	old, e := readRiverMotionAt(r)
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	if *expected != s.riverMotionRevision(old) {
		return ErrProtected
	}
	if e == nil {
		current, e := decodeRiverMotion(old)
		if e != nil {
			return e
		}
		if current == p {
			return nil
		}
	}
	b := riverMotionBytes(p)
	if e = replace(r, riverMotionOptionsFile, b); e != nil {
		return e
	}
	*expected = s.riverMotionRevision(b)
	return nil
}
