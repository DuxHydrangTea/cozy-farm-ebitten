package save

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"cozyfarm.local/golang/internal/farm"
)

const (
	DefaultFarmID    = "default"
	MaxFarmID        = 24
	farmsFolder      = "Farms-v1"
	namedPrefix      = "farm-"
	farmMarker       = "cozy-farm-go.profile"
	farmMarkerPrefix = "CozyFarmGolang named farm v1\n"
	maxFarmRows      = 32
	maxFarmScan      = 4096
)

// FarmProfile is advisory, bounded catalog metadata, not proof of a valid save.
type FarmProfile struct{ ID string }

var (
	ErrFarmDirty = errors.New("unsaved changes on the active Go farm")
	ErrFarmStale = errors.New("active Go farm progress changed since it was loaded")
)

type namedFarm struct {
	id  string
	key [16]byte
}

func (s Store) FarmID() string {
	if s.named.id == "" {
		return DefaultFarmID
	}
	return s.named.id
}

func namedPath(id string) string { return namedPrefix + id }

// ValidFarmID accepts the reserved default identity or a canonical named slug.
// No OS normalization (case folding, dots, spaces or Unicode) is accepted.
func ValidFarmID(id string) bool {
	if len(id) == 0 || len(id) > MaxFarmID || id == "main" {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

func distinctDir(parent *os.Root, name string) (*os.Root, error) {
	i, e := parent.Lstat(name)
	if e != nil {
		return nil, e
	}
	if !i.IsDir() || i.Mode()&os.ModeSymlink != 0 || i.Mode()&os.ModeIrregular != 0 {
		return nil, ErrProtected
	}
	r, e := parent.OpenRoot(name)
	if e != nil {
		return nil, e
	}
	f, e := r.Open(".")
	if e != nil {
		r.Close()
		return nil, e
	}
	opened, e := f.Stat()
	f.Close()
	if e != nil || !os.SameFile(i, opened) {
		r.Close()
		return nil, ErrProtected
	}
	return r, nil
}

func (s Store) namedCatalog(create bool) (*os.Root, error) {
	base, e := s.defaultRoot(create)
	if e != nil {
		return nil, e
	}
	defer base.Close()
	if create {
		if e = base.Mkdir(farmsFolder, 0700); e != nil && !errors.Is(e, os.ErrExist) {
			return nil, e
		}
	}
	return distinctDir(base, farmsFolder)
}

func (n namedFarm) marker() string {
	return farmMarkerPrefix + n.id + "\n" + hex.EncodeToString(n.key[:]) + "\n"
}

func namedMarker(r *os.Root, id string) (namedFarm, error) {
	info, e := r.Lstat(farmMarker)
	if e != nil {
		return namedFarm{}, e
	}
	exactSize := len(farmMarkerPrefix) + len(id) + 1 + 32 + 1
	if !info.Mode().IsRegular() || info.Size() != int64(exactSize) {
		return namedFarm{}, ErrProtected
	}
	f, e := r.Open(farmMarker)
	if e != nil {
		return namedFarm{}, e
	}
	defer f.Close()
	raw, e := readBounded(f, info)
	if e != nil {
		return namedFarm{}, e
	}
	prefix := farmMarkerPrefix + id + "\n"
	tail, ok := strings.CutPrefix(string(raw), prefix)
	if !ok || len(tail) != 33 || tail[32] != '\n' {
		return namedFarm{}, ErrProtected
	}
	n := namedFarm{id: id}
	if _, e = hex.Decode(n.key[:], []byte(tail[:32])); e != nil || n.key == [16]byte{} || n.marker() != string(raw) {
		return namedFarm{}, ErrProtected
	}
	return n, nil
}

// Farm selects an exact existing ID; selection never creates storage. Enforcing
// the marker again on each operation prevents using a removed/recreated farm
// with cached progress, backup evidence, or a prior writer identity.
func (s Store) Farm(id string) (Store, error) {
	s.named = namedFarm{}
	if !ValidFarmID(id) {
		return Store{}, ErrProtected
	}
	if id == DefaultFarmID {
		return s, nil
	}
	base, e := s.namedCatalog(false)
	if e != nil {
		return Store{}, e
	}
	defer base.Close()
	r, e := distinctDir(base, namedPath(id))
	if e != nil {
		return Store{}, e
	}
	defer r.Close()
	s.named, e = namedMarker(r, id)
	if errors.Is(e, os.ErrNotExist) {
		return Store{}, ErrProtected // Another directory is occupying this name.
	}
	return s, e
}

// CreateFarm reserves a new ID only. No progress, backup, options or photos are
// copied, loaded or written. A partial reservation after interruption is not a
// valid profile and is never destroyed, overwritten or claimed automatically.
func (s Store) CreateFarm(id string) (Store, error) {
	s.named = namedFarm{}
	if !ValidFarmID(id) || id == DefaultFarmID {
		return Store{}, ErrProtected
	}
	n := namedFarm{id: id}
	if _, e := rand.Read(n.key[:]); e != nil {
		return Store{}, e
	}
	if n.key == [16]byte{} {
		return Store{}, ErrProtected
	}
	base, e := s.namedCatalog(true)
	if e != nil {
		return Store{}, e
	}
	defer base.Close()
	if e = base.Mkdir(namedPath(id), 0700); e != nil {
		return Store{}, e
	}
	r, e := distinctDir(base, namedPath(id))
	if e != nil {
		return Store{}, e
	}
	defer r.Close()
	f, e := r.OpenFile(farmMarker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return Store{}, e
	}
	_, e = io.WriteString(f, n.marker())
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return Store{}, e
	}
	s.named = n
	return s, nil
}

// ListFarms never loads progress or scans outside the fixed Go-only namespace.
// A caller may also select an exact explicit name outside this advisory limit.
func (s Store) ListFarms() ([]FarmProfile, error) {
	rows := []FarmProfile{{ID: DefaultFarmID}}
	base, e := s.namedCatalog(false)
	if errors.Is(e, os.ErrNotExist) {
		return rows, nil
	}
	if e != nil {
		return rows, e
	}
	defer base.Close()
	f, e := base.Open(".")
	if e != nil {
		return rows, e
	}
	defer f.Close()
	entries, e := f.ReadDir(maxFarmScan)
	if e != nil && !errors.Is(e, io.EOF) {
		return rows, e
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		id, ok := strings.CutPrefix(entry.Name(), namedPrefix)
		if ok && entry.IsDir() && id != DefaultFarmID && ValidFarmID(id) {
			names = append(names, id)
		}
	}
	slices.Sort(names)
	for _, id := range names {
		r, e := distinctDir(base, namedPath(id))
		if e != nil {
			continue
		}
		_, e = namedMarker(r, id)
		r.Close()
		if e == nil {
			rows = append(rows, FarmProfile{ID: id})
			if len(rows) == maxFarmRows+1 {
				break
			}
		}
	}
	return rows, nil
}

func (s Store) namedRoot() (*os.Root, error) {
	base, e := s.namedCatalog(false)
	if e != nil {
		return nil, fmt.Errorf("%w: named catalog unavailable", ErrProtected)
	}
	defer base.Close()
	r, e := distinctDir(base, namedPath(s.named.id))
	if e != nil {
		return nil, fmt.Errorf("%w: named farm unavailable", ErrProtected)
	}
	n, e := namedMarker(r, s.named.id)
	if e != nil || n != s.named {
		r.Close()
		return nil, fmt.Errorf("%w: named farm identity changed", ErrProtected)
	}
	return r, nil
}

func (s Store) namedProgressPath() string {
	return filepath.Join(s.base, profileFolder, farmsFolder, namedPath(s.named.id), progressFile)
}

// SameFarmProgress ignores presentation and ordinary movement, not simulation
// or transactions. A newly capable State field defaults to being compared.
func SameFarmProgress(a, b farm.State) bool {
	ignore := func(v farm.State) farm.State {
		v.Player = farm.Vec{}
		v.Clock = 0
		v.Slot = 0
		v.Facing = 0
		v.Walking = false
		v.RosterRevision = 0
		v.ToolPin = 0
		v.BarCustom = false
		v.BarLayout = [9]int{}
		return v
	}
	return ignore(a) == ignore(b)
}
