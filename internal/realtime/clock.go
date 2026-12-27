// Package realtime maps trusted UTC observations onto River's existing logical
// minute/care-day clock. It is deliberately independent of rendering, storage
// and production rules. The caller owns atomic state+cursor commits.
package realtime

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

const (
	MinutesPerDay = 1440
	DawnMinute    = 360
	// River uses int minutes on both native and 32-bit WASM and some timer
	// validation uses MaxInt32. Reserve the final minute.
	MaxLogicalMinute = math.MaxInt32 - 1
	maxUnixSecond    = int64(253402300799) // 9999-12-31 23:59:59 UTC
)

var ErrInvalidClock = errors.New("invalid realtime clock")

// ClockSource may be implemented by the local OS, a deterministic QA clock or
// a server-authoritative adapter later. No game rule reads time.Now directly.
type ClockSource interface {
	Now() time.Time
}

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now().UTC() }

// FakeClock is a thread-safe manual clock. Rewind is intentional for QA.
type FakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func NewFakeClock(now time.Time) *FakeClock { return &FakeClock{now: now.UTC()} }

func (f *FakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *FakeClock) Set(now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = now.UTC()
}

func (f *FakeClock) Advance(d time.Duration) time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d).UTC()
	return f.now
}

// FarmZone is a persisted fixed UTC offset, not the current OS timezone.
// V1 intentionally has no daylight-saving transitions. Vietnam has UTC+07.
type FarmZone struct {
	Name          string `json:"name"`
	OffsetMinutes int    `json:"offsetMinutes"`
}

var Vietnam = FarmZone{Name: "Asia/Ho_Chi_Minh", OffsetMinutes: 420}

func (z FarmZone) Validate() error {
	if z.Name == "" || len(z.Name) > 64 || strings.TrimSpace(z.Name) != z.Name ||
		z.OffsetMinutes < -14*60 || z.OffsetMinutes > 14*60 {
		return fmt.Errorf("%w: farm timezone", ErrInvalidClock)
	}
	switch z.Name {
	case "Asia/Ho_Chi_Minh":
		if z.OffsetMinutes != 420 {
			return fmt.Errorf("%w: Vietnam offset", ErrInvalidClock)
		}
	case "UTC":
		if z.OffsetMinutes != 0 {
			return fmt.Errorf("%w: UTC offset", ErrInvalidClock)
		}
	}
	return nil
}

func (z FarmZone) Local(t time.Time) (time.Time, error) {
	if err := z.Validate(); err != nil {
		return time.Time{}, err
	}
	return t.In(time.FixedZone(z.Name, z.OffsetMinutes*60)), nil
}

// Cursor is the durable clock state. AnchorUnix and AppliedUnix are whole
// UTC seconds, never local/Unix minutes; AnchorUnix is a minute boundary.
// AnchorMinute is a *logical* River minute. AppliedUnix includes the observed
// seconds after the last settled minute, so a backward clock cannot replay
// them and partial minutes survive restart.
type Cursor struct {
	AnchorUnix   int64    `json:"anchorUnix"`
	AnchorMinute int      `json:"anchorMinute"`
	AppliedUnix  int64    `json:"appliedUnix"`
	Zone         FarmZone `json:"zone"`
}

// Migration describes explicit changes to a legacy logical clock. The
// migration owner must rebase dependent timers/ledgers and preserve sentinels;
// this package neither settles dawn nor mutates a farm.
type Migration struct {
	OldMinute    int
	NewMinute    int
	MinuteShift  int
	CareDayShift int
}

// CareDay matches River's zero-based 06:00 boundary including day -1.
func CareDay(minute int) int {
	if minute < DawnMinute {
		return -1
	}
	return (minute - DawnMinute) / MinutesPerDay
}

func validUnix(s int64) bool { return s >= 0 && s <= maxUnixSecond }

func minuteOfDay(unixSecond int64, zone FarmZone) int {
	n := (unixSecond/60 + int64(zone.OffsetMinutes)) % MinutesPerDay
	if n < 0 {
		n += MinutesPerDay
	}
	return int(n)
}

// NewCursor aligns the old care-day to the farm's wall-clock minute at
// migration. No elapsed time before this instant is granted. Legacy care-day
// -1 cannot be represented at or after 06:00 using a nonnegative minute; in
// that sole case the caller receives CareDayShift=1 for explicit migration.
func NewCursor(legacyMinute int, now time.Time, zone FarmZone) (Cursor, Migration, error) {
	var zero Cursor
	var noMigration Migration
	if legacyMinute < 0 || legacyMinute > MaxLogicalMinute || !validUnix(now.Unix()) {
		return zero, noMigration, fmt.Errorf("%w: migration source", ErrInvalidClock)
	}
	if err := zone.Validate(); err != nil {
		return zero, noMigration, err
	}
	day := CareDay(legacyMinute)
	clockMinute := minuteOfDay(now.Unix(), zone)
	sinceDawn := (clockMinute - DawnMinute + MinutesPerDay) % MinutesPerDay
	// Use int64 before validating so a malicious or near-limit save cannot
	// wrap a WASM int while trying to preserve its care-day.
	logical := int64(day)*MinutesPerDay + DawnMinute + int64(sinceDawn)
	if logical < 0 {
		logical += MinutesPerDay
	}
	if logical > MaxLogicalMinute {
		return zero, noMigration, fmt.Errorf("%w: migrated logical minute out of range", ErrInvalidClock)
	}
	c := Cursor{
		AnchorUnix:   now.Unix() - now.Unix()%60,
		AnchorMinute: int(logical),
		AppliedUnix:  now.Unix(),
		Zone:         zone,
	}
	if err := c.Validate(); err != nil {
		return zero, noMigration, err
	}
	m := Migration{
		OldMinute: legacyMinute, NewMinute: int(logical),
		MinuteShift: int(logical) - legacyMinute, CareDayShift: CareDay(int(logical)) - day,
	}
	return c, m, nil
}

// Validate rejects corrupt anchors, mismatched local time and impossible
// logical ranges. Persisted fields may be supplied by an untrusted save.
func (c Cursor) Validate() error {
	_, err := c.LogicalMinute()
	return err
}

// LogicalMinute reconstructs the applied minute; no clock read or mutation.
func (c Cursor) LogicalMinute() (int, error) {
	if err := c.Zone.Validate(); err != nil {
		return 0, err
	}
	if !validUnix(c.AnchorUnix) || c.AnchorUnix%60 != 0 ||
		!validUnix(c.AppliedUnix) || c.AppliedUnix < c.AnchorUnix ||
		c.AnchorMinute < 0 || c.AnchorMinute > MaxLogicalMinute ||
		c.AnchorMinute%MinutesPerDay != minuteOfDay(c.AnchorUnix, c.Zone) {
		return 0, fmt.Errorf("%w: cursor anchor", ErrInvalidClock)
	}
	return c.minuteAt(c.AppliedUnix)
}

func (c Cursor) minuteAt(unix int64) (int, error) {
	if !validUnix(unix) || unix < c.AnchorUnix {
		return 0, fmt.Errorf("%w: UTC instant", ErrInvalidClock)
	}
	m := int64(c.AnchorMinute) + (unix-c.AnchorUnix)/60
	if m < 0 || m > MaxLogicalMinute {
		return 0, fmt.Errorf("%w: logical minute overflow", ErrInvalidClock)
	}
	return int(m), nil
}

// ValidateStateMinute is the save/transaction invariant: the cursor and
// entire settled River state must have been persisted together.
func (c Cursor) ValidateStateMinute(stateMinute int) error {
	m, err := c.LogicalMinute()
	if err != nil {
		return err
	}
	if m != stateMinute {
		return fmt.Errorf("%w: cursor/state minute mismatch", ErrInvalidClock)
	}
	return nil
}

// AppliedLocalTime is the displayed settled wall time. It does not move
// backward during an RTC correction; the caller may also show a warning.
func (c Cursor) AppliedLocalTime() (time.Time, error) {
	if err := c.Validate(); err != nil {
		return time.Time{}, err
	}
	return c.Zone.Local(time.Unix(c.AppliedUnix, 0).UTC())
}

// Chunk is a pure plan. The caller MUST apply Minutes to a candidate farm,
// validate it against After, and commit both atomically using the observed
// revision. On a failed commit, discard the candidate and replan from the
// last committed state; never persist only After or only production changes.
type Chunk struct {
	Before           Cursor
	After            Cursor
	Minutes          int
	RemainingMinutes int
	ClockBackwards   bool
}

// Plan computes at most maxMinutes of present or offline simulated minutes.
// It preserves absolute minute boundaries, including 06:00: a migration at
// 05:59:59 advances one minute at 06:00:00, not after another 60 seconds.
// If a budget is insufficient, After stops at the exact applied boundary;
// the next call with the same now plans the remaining work. If complete,
// After also records the elapsed seconds within the minute.
func (c Cursor) Plan(now time.Time, maxMinutes int) (Chunk, error) {
	out := Chunk{Before: c, After: c}
	current, err := c.LogicalMinute()
	if err != nil {
		return out, err
	}
	if maxMinutes <= 0 || !validUnix(now.Unix()) {
		return out, fmt.Errorf("%w: reconcile budget or UTC instant", ErrInvalidClock)
	}
	observed := now.Unix()
	if observed < c.AppliedUnix {
		out.ClockBackwards = true
		return out, nil
	}
	target, err := c.minuteAt(observed)
	if err != nil {
		return out, err
	}
	pending := target - current
	out.Minutes = min(pending, maxMinutes)
	out.RemainingMinutes = pending - out.Minutes
	if out.RemainingMinutes == 0 {
		out.After.AppliedUnix = observed
	} else {
		out.After.AppliedUnix = c.AnchorUnix + int64(current+out.Minutes-c.AnchorMinute)*60
	}
	if err := out.After.ValidateStateMinute(current + out.Minutes); err != nil {
		return Chunk{Before: c, After: c}, err
	}
	return out, nil
}
