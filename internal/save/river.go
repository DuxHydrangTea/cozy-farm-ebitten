package save

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"cozyfarm.local/golang/internal/world/river"
)

var ErrRiverSaveConflict = errors.New("River progress changed since it was loaded")

const riverLegacySuffix = ".pre-farm-economy.bak"
const riverRealtimeSuffix = ".pre-realtime-v10.bak"
const riverLivestockSuffix = ".pre-livestock-v11.bak"
const riverUnitEconomySuffix = ".pre-unit-economy-v12.bak"
const preUnitEconomyVersion = 12 // river.UnitEconomySaveVersion
const preLivestockVersion = 11   // river.LivestockSaveVersion
const preRealtimeVersion = 10    // river.RealtimeSaveVersion

// RiverRevision is tied to one absolute save path and the raw bytes observed
// there, before any in-memory migration. Its zero value cannot authorize a save.
type RiverRevision struct {
	path   string
	exists bool
	digest [sha256.Size]byte
}

func riverSavePath(path string) (string, error) {
	if path == "" {
		return "", ErrProtected
	}
	full, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if filepath.Dir(full) == full {
		return "", ErrProtected
	}
	return full, nil
}

func riverRevision(path string, raw []byte) RiverRevision {
	if raw == nil {
		return RiverRevision{path: path}
	}
	return RiverRevision{path: path, exists: true, digest: sha256.Sum256(raw)}
}

func riverWriterName(name string) string { return "." + name + ".write.lock" }

// OpenRiver loads a disposable or read-only River snapshot.
func OpenRiver(path string) (*river.State, error) {
	s, _, err := OpenRiverObserved(path)
	return s, err
}

// OpenRiverObserved loads a snapshot and identifies the exact primary version
// that was read. A genuinely new slot opens as a new farm with a missing token.
func OpenRiverObserved(path string) (*river.State, RiverRevision, error) {
	return openRiverObserved(path, false)
}

func openRiverObserved(path string, report bool) (*river.State, RiverRevision, error) {
	path, err := riverSavePath(path)
	if err != nil {
		return failedRiverOpen(report, nil, "", riverPlayReadFailure(err), err)
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if errors.Is(err, os.ErrNotExist) {
		return river.New(), riverRevision(path, nil), nil
	}
	if err != nil {
		return failedRiverOpen(report, nil, "", riverPlayReadFailure(err), err)
	}
	defer root.Close()
	name := filepath.Base(path)
	b, err := readRiverAt(root, name)
	if errors.Is(err, os.ErrNotExist) {
		if err := checkRiverBackupForMissingPrimary(root, name); err != nil {
			return failedRiverOpen(report, root, name, riverPlayMissing, err)
		}
		return river.New(), riverRevision(path, nil), nil
	}
	if err != nil {
		return failedRiverOpen(report, root, name, riverPlayReadFailure(err), err)
	}
	s, err := decodeRiver(b)
	if err != nil {
		return failedRiverOpen(report, root, name, riverPlayInvalid, err)
	}
	return s, riverRevision(path, b), nil
}

func decodeRiver(b []byte) (*river.State, error) {
	var s river.State
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	s.MigrateFarm()
	if err := s.ValidateLoaded(); err != nil {
		return nil, err
	}
	return &s, nil
}

// SaveRiver is an unconditional writer for isolated fixtures and the native
// probe. Gameplay must use SaveRiverObserved with its startup revision.
func SaveRiver(path string, s *river.State) error {
	return saveRiver(path, s, nil)
}

// SaveRiverObserved refuses to change a slot that has been written, created, or
// deleted by another cooperating session. Only a successful publish advances
// the session token; callers must explicitly open/reload to obtain a new one.
func SaveRiverObserved(path string, s *river.State, observed *RiverRevision) error {
	if observed == nil || observed.path == "" {
		return ErrProtected
	}
	return saveRiver(path, s, observed)
}

func saveRiver(path string, s *river.State, observed *RiverRevision) error {
	path, err := riverSavePath(path)
	if err != nil {
		return err
	}
	if observed != nil && path != observed.path {
		return ErrProtected
	}
	if err := s.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir, name := filepath.Dir(path), filepath.Base(path)
	if observed == nil || !observed.exists {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
	}
	root, err := os.OpenRoot(dir)
	if errors.Is(err, os.ErrNotExist) && observed != nil && observed.exists {
		return ErrRiverSaveConflict
	}
	if err != nil {
		return err
	}
	defer root.Close()

	release, err := acquireWriterNamed(root, riverWriterName(name))
	if err != nil {
		return err
	}
	defer release()
	old, err := readRiverAt(root, name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		if observed != nil && errors.Is(err, ErrProtected) {
			return fmt.Errorf("%w: %w", ErrRiverSaveConflict, err)
		}
		return err
	}
	if observed != nil && riverRevision(path, old) != *observed {
		return ErrRiverSaveConflict
	}
	if errors.Is(err, os.ErrNotExist) {
		if err := checkRiverBackupForMissingPrimary(root, name); err != nil {
			if observed != nil {
				return fmt.Errorf("%w: %w", ErrRiverSaveConflict, err)
			}
			return err
		}
	}
	realtimeBackup, err := needRealtimeBackup(old, s.Version)
	if err != nil {
		return err
	}
	livestockBackup, err := needLivestockBackup(old, s.Version)
	if err != nil {
		return err
	}
	unitBackup, err := needUnitEconomyBackup(old, s.Version)
	if err != nil {
		return err
	}
	if unitBackup {
		if err = checkExactRiverBackup(root, name+riverUnitEconomySuffix, old); err != nil {
			return err
		}
	}
	if livestockBackup {
		if err = checkExactRiverBackup(root, name+riverLivestockSuffix, old); err != nil {
			return err
		}
	}
	if realtimeBackup {
		if err := checkRealtimeBackup(root, name, old); err != nil {
			return err
		}
	}
	if s.LegacyEconomyLoaded && old != nil {
		if err := backupLegacyRiver(root, name, old); err != nil {
			return err
		}
	}
	if realtimeBackup {
		if err := backupRealtimeRiver(root, name, old); err != nil {
			return err
		}
	}
	if livestockBackup {
		if err := writeExactRiverBackup(root, name+riverLivestockSuffix, old); err != nil {
			return err
		}
	}
	if unitBackup {
		if err := writeExactRiverBackup(root, name+riverUnitEconomySuffix, old); err != nil {
			return err
		}
	}
	if err := replace(root, name, data); err != nil {
		return err
	}
	s.LegacyEconomyLoaded = false
	if observed != nil {
		*observed = riverRevision(path, data)
	}
	return nil
}

func checkRiverBackupForMissingPrimary(root *os.Root, name string) error {
	for _, suffix := range []string{riverLegacySuffix, riverRealtimeSuffix, riverLivestockSuffix, riverUnitEconomySuffix} {
		if _, err := root.Lstat(name + suffix); !errors.Is(err, os.ErrNotExist) {
			if err != nil {
				return err
			}
			return fmt.Errorf("%w: River progress missing but migration backup exists", ErrProtected)
		}
	}
	return nil
}

// River saves are larger than Classic's 128 KiB import cap even at startup.
// Read the rooted regular file with the same size compatibility as older River saves.
func readRiverAt(root *os.Root, name string) ([]byte, error) {
	return readRiverAtLimited(root, name, 0)
}

// Ordinary River reads retain their existing size compatibility. The optional
// diagnostic backup probe can bound work and report an unverified result.
func readRiverAtLimited(root *os.Root, name string, limit int64) ([]byte, error) {
	before, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, ErrProtected
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || !os.SameFile(before, info) {
		return nil, ErrProtected
	}
	var reader io.Reader = f
	if limit > 0 {
		if info.Size() > limit {
			return nil, errRiverBackupTooLarge
		}
		reader = io.LimitReader(f, limit+1)
	}
	raw, err := io.ReadAll(reader)
	if err == nil && limit > 0 && int64(len(raw)) > limit {
		return nil, errRiverBackupTooLarge
	}
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) != info.Size() {
		return nil, ErrProtected
	}
	return raw, nil
}

// Use the raw bytes already verified under the writer lease. Never rotate or
// clobber an existing migration backup on subsequent writes.
func backupLegacyRiver(root *os.Root, name string, raw []byte) error {
	var version struct {
		E json.RawMessage `json:"farmEconomy"`
	}
	if err := json.Unmarshal(raw, &version); err != nil {
		return err
	}
	if len(version.E) > 0 && string(version.E) != "null" {
		return nil
	}
	dst := name + riverLegacySuffix
	f, err := root.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		// An interrupted backup is not recoverable. Keep the primary
		// untouched if a prior backup cannot open as a River snapshot.
		backup, err := readRiverAt(root, dst)
		if err != nil {
			return fmt.Errorf("%w: River migration backup: %w", ErrProtected, err)
		}
		if _, err := decodeRiver(backup); err != nil {
			return fmt.Errorf("%w: River migration backup: %w", ErrProtected, err)
		}
		return nil
	}
	if err != nil {
		return err
	}
	n, err := f.Write(raw)
	if err == nil && n != len(raw) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(dst)
	}
	return err
}

// Inspect the actual persisted version, not the migrated in-memory snapshot.
// Existing legacy primary must decode before it can be archived or replaced.
func needRealtimeBackup(raw []byte, nextVersion int) (bool, error) {
	if raw == nil || nextVersion < preRealtimeVersion {
		return false, nil
	}
	var v struct{ Version int }
	if err := json.Unmarshal(raw, &v); err != nil {
		return false, fmt.Errorf("%w: invalid pre-realtime primary: %v", ErrProtected, err)
	}
	if v.Version >= preRealtimeVersion {
		return false, nil
	}
	if _, err := decodeRiver(raw); err != nil {
		return false, fmt.Errorf("%w: invalid pre-realtime primary: %v", ErrProtected, err)
	}
	return true, nil
}

func checkRealtimeBackup(root *os.Root, name string, raw []byte) error {
	backup, err := readRiverAt(root, name+riverRealtimeSuffix)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !bytes.Equal(backup, raw) {
		return fmt.Errorf("%w: pre-realtime backup differs from current legacy primary", ErrProtected)
	}
	return nil
}

// Back up the exact observed bytes before publishing V10. The writer lease
// covers this exclusive creation and the primary replacement. An identical
// prior backup is a safe interrupted-publish retry, never a reason to rotate.
func backupRealtimeRiver(root *os.Root, name string, raw []byte) error {
	dst := name + riverRealtimeSuffix
	f, err := root.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return checkRealtimeBackup(root, name, raw)
	}
	if err != nil {
		return err
	}
	n, err := f.Write(raw)
	if err == nil && n != len(raw) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = root.Remove(dst)
	}
	return err
}
