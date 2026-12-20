package save

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const profileFolder = "CozyFarmGolang"
const progressFile = "go-progress-v1.json"
const writerLock = "profile-write.lock"

// Store only writes fixed names in its private namespace, never the selected import path or cwd.
type Store struct {
	base  string
	named namedFarm
}

func OpenStore(base string) (Store, error) {
	if base == "" {
		var err error
		base, err = os.UserConfigDir()
		if err != nil {
			return Store{}, err
		}
	}
	if !filepath.IsAbs(base) {
		return Store{}, fmt.Errorf("profile base must be absolute")
	}
	return Store{base: filepath.Clean(base)}, nil
}
func (s Store) Path() string {
	if s.named.id != "" {
		return s.namedProgressPath()
	}
	return filepath.Join(s.base, profileFolder, progressFile)
}
func safeBase(base string) error {
	if base == "" || !filepath.IsAbs(base) {
		return bad("uninitialized profile")
	}
	// Walk ancestors read-only; never descend through a symlink into an Odin checkout.
	for p := base; ; p = filepath.Dir(p) {
		if i, e := os.Lstat(p); e != nil {
			return e
		} else if !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
			return ErrProtected
		}
		// No contents of the Odin checkout are opened. This guard works if the project is renamed.
		if f, e := os.Lstat(filepath.Join(p, "main.odin")); e == nil && f.Mode().IsRegular() {
			if d, x := os.Lstat(filepath.Join(p, "src", "cozy_farm")); x == nil && d.IsDir() {
				return ErrProtected
			}
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	return nil
}
func (s Store) root(create bool) (*os.Root, error) {
	if s.named.id != "" {
		return s.namedRoot()
	}
	return s.defaultRoot(create)
}
func (s Store) defaultRoot(create bool) (*os.Root, error) {
	if e := safeBase(s.base); e != nil {
		return nil, e
	}
	b, e := os.OpenRoot(s.base)
	if e != nil {
		return nil, e
	}
	defer b.Close()
	i, e := b.Lstat(profileFolder)
	if os.IsNotExist(e) && create {
		if x := b.Mkdir(profileFolder, 0700); x != nil && !os.IsExist(x) {
			return nil, x
		}
		i, e = b.Lstat(profileFolder)
	}
	if e != nil {
		return nil, e
	}
	if !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
		return nil, ErrProtected
	}
	return distinctDir(b, profileFolder)
}
func readBounded(f *os.File, before os.FileInfo) ([]byte, error) {
	after, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if !after.Mode().IsRegular() || !os.SameFile(before, after) {
		return nil, ErrProtected
	}
	if after.Size() <= 0 || after.Size() > maxBytes {
		return nil, bad("size")
	}
	b, e := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if e != nil {
		return nil, e
	}
	if int64(len(b)) != after.Size() || len(b) > maxBytes {
		return nil, bad("file changed or oversized")
	}
	return b, nil
}

// ImportOdin is read-only and only opens the one explicitly named regular file.
func ImportOdin(path string) (Snapshot, error) {
	i, e := os.Lstat(path)
	if e != nil {
		return Snapshot{}, e
	}
	if !i.Mode().IsRegular() {
		return Snapshot{}, ErrProtected
	}
	f, e := os.Open(path)
	if e != nil {
		return Snapshot{}, e
	}
	defer f.Close()
	b, e := readBounded(f, i)
	if e != nil {
		return Snapshot{}, e
	}
	return DecodeOdin(b)
}
func readAt(r *os.Root, name string) ([]byte, error) {
	i, e := r.Lstat(name)
	if e != nil {
		return nil, e
	}
	if !i.Mode().IsRegular() {
		return nil, ErrProtected
	}
	f, e := r.Open(name)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	return readBounded(f, i)
}

// Revision belongs to one Go profile. Its zero value never authorizes a write.
type Revision struct {
	path     string
	exists   bool
	digest   [sha256.Size]byte
	identity [16]byte
}

func (s Store) revision(b []byte) Revision {
	r := Revision{path: s.Path(), exists: b != nil, identity: s.named.key}
	if b != nil {
		r.digest = sha256.Sum256(b)
	}
	return r
}

// Observe reads a validated snapshot and its exact on-disk revision without writing.
// Missing files return os.ErrNotExist and a valid "missing" revision for create-only saves.
func (s Store) Observe() (Snapshot, Revision, error) {
	r, e := s.root(false)
	if e != nil {
		if errors.Is(e, os.ErrNotExist) {
			return Snapshot{}, s.revision(nil), e
		}
		return Snapshot{}, Revision{}, e
	}
	defer r.Close()
	b, e := readAt(r, progressFile)
	if e != nil {
		if errors.Is(e, os.ErrNotExist) {
			return Snapshot{}, s.revision(nil), e
		}
		return Snapshot{}, Revision{}, e
	}
	v, e := decodeNative(b)
	if e != nil {
		return Snapshot{}, Revision{}, e
	}
	return v, s.revision(b), nil
}
func (s Store) Load() (Snapshot, error) {
	v, _, e := s.Observe()
	return v, e
}

func replace(r *os.Root, name string, data []byte) error {
	var u [16]byte
	if _, e := rand.Read(u[:]); e != nil {
		return e
	}
	tmp := "stage-" + hex.EncodeToString(u[:]) + ".tmp"
	f, e := r.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	defer r.Remove(tmp)
	n, e := f.Write(data)
	if e == nil && n != len(data) {
		e = io.ErrShortWrite
	}
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	return r.Rename(tmp, name)
}
func (s Store) Save(v Snapshot) error { return s.write(v, false, nil) }

// SaveNew refuses an existing profile including invalid or newer data; used by explicit import.
func (s Store) SaveNew(v Snapshot) error { return s.write(v, true, nil) }

// SaveObserved fails closed if another cooperating session changed, created, or
// removed the profile since it was read. Call Observe again to explicitly reload.
func (s Store) SaveObserved(v Snapshot, observed *Revision) error {
	if observed == nil || observed.path != s.Path() {
		return ErrProtected
	}
	return s.write(v, false, observed)
}
func (s Store) write(v Snapshot, newOnly bool, observed *Revision) error {
	data, e := encodeNative(v)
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
	old, e := readAt(r, progressFile)
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return fmt.Errorf("%w: %w", ErrProtected, e)
	}
	// A missing primary beside an existing backup is a recovery case, not a fresh farm.
	// Check again under the lease to cover backup changes after startup.
	if errors.Is(e, os.ErrNotExist) {
		if _, backupErr := r.Lstat(progressFile + ".bak"); !errors.Is(backupErr, os.ErrNotExist) {
			return fmt.Errorf("%w: progress missing but backup may exist; inspect recovery first", ErrProtected)
		}
	}
	if observed != nil && *observed != s.revision(old) {
		return fmt.Errorf("%w: progress changed since it was read; reload to continue", ErrProtected)
	}
	if e == nil {
		if newOnly {
			return os.ErrExist
		}
		if _, e = decodeNative(old); e != nil {
			return fmt.Errorf("%w: %w", ErrProtected, e)
		}
		if string(old) == string(data) {
			return nil
		}
		bak, be := readAt(r, progressFile+".bak")
		if be == nil {
			if _, be = decodeNative(bak); be != nil {
				return fmt.Errorf("%w: backup: %w", ErrProtected, be)
			}
		} else if !errors.Is(be, os.ErrNotExist) {
			return fmt.Errorf("%w: backup: %w", ErrProtected, be)
		}
		if e = replace(r, progressFile+".bak", old); e != nil {
			return e
		}
	}
	if e = replace(r, progressFile, data); e != nil {
		return e
	}
	if observed != nil {
		*observed = s.revision(data)
	}
	return nil
}
