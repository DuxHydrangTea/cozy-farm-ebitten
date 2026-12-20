package save

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
)

const backupProgress = progressFile + ".bak"

// HealthStatus classifies only the two fixed, Go-owned progress files.
type HealthStatus uint8

const (
	HealthMissing HealthStatus = iota
	HealthOK
	HealthInvalid
	HealthUnsupported
	HealthProtected
)

var ErrReviewStale = errors.New("Go progress or backup changed since review")

type SaveSummary struct {
	Status                                  HealthStatus
	Bytes                                   int
	Day, Level, Coins, Area, Plots, Animals int
	Clock                                   float64
}

type BackupReview struct {
	Primary, Backup SaveSummary
	Same            bool
	witness         healthWitness
}

type healthWitness struct {
	path                        string
	primary, backup             Revision
	primaryStatus, backupStatus HealthStatus
}

type Recovery struct {
	Snapshot Snapshot
	Revision Revision
	// Archived is a new basename in the private Go profile, or empty if
	// there was no previous primary. The reviewed .bak is never modified.
	Archived string
}

func (v BackupReview) CanRestore() bool {
	return v.Backup.Status == HealthOK && !v.Same &&
		(v.Primary.Status == HealthOK || v.Primary.Status == HealthMissing || v.Primary.Status == HealthInvalid)
}

type healthEntry struct {
	summary  SaveSummary
	bytes    []byte
	snapshot Snapshot
}

func healthReadFile(r *os.Root, name string) ([]byte, error) {
	i, e := r.Lstat(name)
	if e != nil {
		return nil, e
	}
	if !i.Mode().IsRegular() || i.Size() < 0 || i.Size() > maxBytes {
		return nil, ErrProtected
	}
	f, e := r.Open(name)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	if i.Size() != 0 {
		return readBounded(f, i)
	}
	// Unlike normal Load, health may preserve a completely truncated
	// primary verbatim. Read one byte to detect a concurrent change.
	a, e := f.Stat()
	if e != nil {
		return nil, e
	}
	if !a.Mode().IsRegular() || !os.SameFile(i, a) || a.Size() != 0 {
		return nil, ErrProtected
	}
	b, e := io.ReadAll(io.LimitReader(f, 1))
	if e != nil {
		return nil, e
	}
	if len(b) != 0 {
		return nil, ErrProtected
	}
	return []byte{}, nil
}

func healthEntryAt(r *os.Root, name string) healthEntry {
	b, e := healthReadFile(r, name)
	if errors.Is(e, os.ErrNotExist) {
		return healthEntry{summary: SaveSummary{Status: HealthMissing}}
	}
	if e != nil {
		return healthEntry{summary: SaveSummary{Status: HealthProtected}}
	}
	a := healthEntry{bytes: b, summary: SaveSummary{Status: HealthInvalid, Bytes: len(b)}}
	a.snapshot, e = decodeNative(b)
	if errors.Is(e, ErrVersion) {
		a.summary.Status = HealthUnsupported
		return a
	}
	if e != nil {
		return a
	}
	v := a.snapshot
	a.summary.Status, a.summary.Day, a.summary.Level, a.summary.Coins, a.summary.Area, a.summary.Clock = HealthOK, v.Day, v.Level, v.Coins, v.Area, v.Clock
	for _, p := range v.Plots {
		if p.Crop > 0 {
			a.summary.Plots++
		}
	}
	for _, p := range v.Animals {
		if p.Kind > 0 {
			a.summary.Animals++
		}
	}
	return a
}

func (s Store) healthPair(r *os.Root) (BackupReview, healthEntry, healthEntry) {
	main, bak := healthEntryAt(r, progressFile), healthEntryAt(r, backupProgress)
	cur, back := s.revision(main.bytes), s.revision(bak.bytes)
	same := main.summary.Status == HealthOK && bak.summary.Status == HealthOK && cur == back
	v := BackupReview{Primary: main.summary, Backup: bak.summary, Same: same,
		witness: healthWitness{path: s.Path(), primary: cur, backup: back, primaryStatus: main.summary.Status, backupStatus: bak.summary.Status}}
	return v, main, bak
}

// Health reads only the known Go-owned files; it never creates directories,
// leases, archives or backup files. The returned summary is not a write.
func (s Store) Health() (BackupReview, error) {
	r, e := s.root(false)
	if errors.Is(e, os.ErrNotExist) {
		return BackupReview{witness: healthWitness{path: s.Path()}}, nil
	}
	if e != nil {
		return BackupReview{}, e
	}
	defer r.Close()
	v, _, _ := s.healthPair(r)
	return v, nil
}

func preserveRecoveryPrimary(r *os.Root, data []byte) (string, error) {
	var random [16]byte
	if _, e := rand.Read(random[:]); e != nil {
		return "", e
	}
	name := "pre-recovery-" + hex.EncodeToString(random[:]) + ".keep"
	f, e := r.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return "", e
	}
	n, e := f.Write(data)
	if e == nil && n != len(data) {
		e = io.ErrShortWrite
	}
	if e == nil {
		e = f.Sync()
	}
	if x := f.Close(); e == nil {
		e = x
	}
	if e != nil {
		// Only this exclusive, newly-owned archive path may be removed.
		_ = r.Remove(name)
		return "", e
	}
	return name, nil
}

type healthPublisher func(*os.Root, string, []byte) error

// RestoreBackup is the explicit second step after a displayed Go-only review.
// It holds the same writer lease as regular save, revalidates both exact
// files, and atomically installs the already-validated backup bytes without
// altering the backup or discarding any previously readable primary bytes.
func (s Store) RestoreBackup(review BackupReview) (Recovery, error) {
	return s.restoreBackup(review, replace)
}

func (s Store) restoreBackup(review BackupReview, publish healthPublisher) (Recovery, error) {
	if !review.CanRestore() || review.witness.path != s.Path() {
		return Recovery{}, ErrProtected
	}
	r, e := s.root(false)
	if errors.Is(e, os.ErrNotExist) {
		return Recovery{}, fmt.Errorf("%w: %w", ErrProtected, ErrReviewStale)
	}
	if e != nil {
		return Recovery{}, e
	}
	defer r.Close()
	release, e := acquireWriter(r)
	if e != nil {
		return Recovery{}, e
	}
	defer release()
	live, old, bak := s.healthPair(r)
	if live != review || !live.CanRestore() {
		return Recovery{}, fmt.Errorf("%w: %w", ErrProtected, ErrReviewStale)
	}
	// Confirm the gameplay adapter can read the result before committing.
	if _, e = bak.snapshot.Farm(); e != nil {
		return Recovery{}, e
	}
	var done Recovery
	if old.bytes != nil {
		done.Archived, e = preserveRecoveryPrimary(r, old.bytes)
		if e != nil {
			return Recovery{}, e
		}
	}
	latest, _, _ := s.healthPair(r)
	if latest != live {
		return done, fmt.Errorf("%w: %w", ErrProtected, ErrReviewStale)
	}
	if e = publish(r, progressFile, bak.bytes); e != nil {
		// Primary and backup were not altered when the atomic publish failed.
		// Keep the successfully flushed archive as an extra recovery copy.
		return done, e
	}
	done.Snapshot, done.Revision = bak.snapshot, s.revision(bak.bytes)
	return done, nil
}
