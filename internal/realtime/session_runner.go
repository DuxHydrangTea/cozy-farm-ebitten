package realtime

import (
	"errors"
	"time"
)

// ErrSessionChanged signals a stale or replaced state. Reset explicitly after
// loading a different save or resolving a save conflict; never replay a chunk
// against an older cursor by accident.
var ErrSessionChanged = errors.New("realtime session cursor changed")

// SessionProgress is read-only UI metadata. It reports the remaining calendar
// minutes toward the current observation, not an estimate of processor time.
// A failed commit reports the *unapplied* work as still remaining.
type SessionProgress struct {
	TargetUnix       int64
	AppliedUnix      int64
	RemainingMinutes int
	ClockBackwards   bool
}

// SessionRunner processes at most one bounded clock chunk per call. The host
// may call Step before input, even in menus, after browser visibility returns,
// or after system sleep. A long catch-up pins a UTC observation so progress is
// stable until that observation is fully reconciled. A rollback truncates an
// outstanding observation before more work can be granted.
//
// This type never owns game state, a database revision, rendering or a goroutine.
// The callback MUST apply production and cursor to a candidate, validate it,
// and atomically commit both (or return an error with neither installed).
// A successful callback also installs the committed cursor in the caller's
// live state. A change of save/session requires Reset.
type SessionRunner struct {
	source      ClockSource
	maxMinutes  int
	target      time.Time
	pinned      bool
	expected    Cursor
	hasExpected bool
}

func NewSessionRunner(source ClockSource, maxMinutes int) (*SessionRunner, error) {
	if source == nil || maxMinutes <= 0 {
		return nil, ErrInvalidClock
	}
	return &SessionRunner{source: source, maxMinutes: maxMinutes}, nil
}

// Reset discards transient planning state only. It does not alter the durable
// cursor. The caller must reread storage before resetting after a conflict.
func (r *SessionRunner) Reset() {
	r.pinned = false
	r.hasExpected = false
	r.target = time.Time{}
	r.expected = Cursor{}
}

func (r *SessionRunner) Step(current Cursor, applyAndCommit func(Chunk) error) (SessionProgress, error) {
	status := SessionProgress{AppliedUnix: current.AppliedUnix}
	if r == nil || r.source == nil || r.maxMinutes <= 0 || applyAndCommit == nil {
		return status, ErrInvalidClock
	}
	if r.hasExpected && current != r.expected {
		return status, ErrSessionChanged
	}
	// Remember the input cursor even on a failed commit, so an unannounced
	// replacement cannot be mistaken for a retry of this session.
	r.expected, r.hasExpected = current, true
	now := r.source.Now()
	if !r.pinned || now.Unix() < r.target.Unix() {
		r.target, r.pinned = now, true
	}
	status.TargetUnix = r.target.Unix()
	chunk, err := current.Plan(r.target, r.maxMinutes)
	if err != nil {
		return status, err
	}
	status.ClockBackwards = chunk.ClockBackwards
	if chunk.ClockBackwards {
		r.pinned = false
		return status, nil
	}
	status.RemainingMinutes = chunk.Minutes + chunk.RemainingMinutes
	// Seconds within a minute can still matter (for example a timed fishing
	// action). Do not discard changed cursors just because Minutes is zero.
	if chunk.After != chunk.Before {
		if err := applyAndCommit(chunk); err != nil {
			return status, err
		}
		r.expected = chunk.After
	}
	status.AppliedUnix = chunk.After.AppliedUnix
	status.RemainingMinutes = chunk.RemainingMinutes
	if chunk.RemainingMinutes == 0 {
		r.pinned = false
	}
	return status, nil
}
