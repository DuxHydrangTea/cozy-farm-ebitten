package save

import (
	"bytes"
	"errors"
	"testing"

	"cozyfarm.local/golang/internal/world/river"
)

type memoryRiverRecord struct {
	primary, legacy []byte
	writeErr        error
}

func (m *memoryRiverRecord) Read() ([]byte, []byte, error) {
	return bytes.Clone(m.primary), bytes.Clone(m.legacy), nil
}

func (m *memoryRiverRecord) CompareAndSwap(observed, next, newLegacy []byte) error {
	if m.writeErr != nil {
		return m.writeErr
	}
	if (m.primary == nil) != (observed == nil) || !bytes.Equal(m.primary, observed) {
		return ErrRiverSaveConflict
	}
	m.primary = bytes.Clone(next)
	if m.legacy == nil {
		m.legacy = bytes.Clone(newLegacy)
	}
	return nil
}

func TestRiverRecordRoundTripAndStaleWriter(t *testing.T) {
	m := &memoryRiverRecord{}
	a, saveA, err := OpenRiverRecord(m)
	if err != nil {
		t.Fatal(err)
	}
	b, saveB, err := OpenRiverRecord(m)
	if err != nil {
		t.Fatal(err)
	}
	a.Coins += 17
	if err := saveA(a); err != nil {
		t.Fatal(err)
	}
	if err := saveB(b); !errors.Is(err, ErrRiverSaveConflict) {
		t.Fatalf("stale writer error = %v", err)
	}
	a.Coins += 3
	if err := saveA(a); err != nil {
		t.Fatal(err)
	}
	reloaded, _, err := OpenRiverRecord(m)
	if err != nil || reloaded.Coins != a.Coins {
		t.Fatalf("reload failed: %v", err)
	}
}

func TestRiverRecordBadDataDoesNotOpen(t *testing.T) {
	for _, m := range []*memoryRiverRecord{
		{primary: []byte("invalid")},
		{primary: []byte{}},
		{legacy: []byte("orphan")},
		{primary: bytes.Repeat([]byte(" "), RiverRecordLimit+1)},
	} {
		original := bytes.Clone(m.primary)
		state, writer, err := OpenRiverRecord(m)
		if state != nil || writer != nil || !errors.Is(err, ErrProtected) || !bytes.Equal(original, m.primary) {
			t.Fatalf("opened invalid slot or altered it: %v", err)
		}
	}
}

func TestRiverRecordWriteFailureDoesNotAdvanceObservation(t *testing.T) {
	ioErr := errors.New("quota exceeded")
	m := &memoryRiverRecord{writeErr: ioErr}
	state, writer, err := OpenRiverRecord(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := writer(state); !errors.Is(err, ioErr) || m.primary != nil {
		t.Fatalf("failed write mutated record: %v", err)
	}
	m.writeErr = nil
	if err := writer(state); err != nil {
		t.Fatalf("retry used a revision that was not committed: %v", err)
	}
}

func TestRiverRecordRejectsInvalidNewState(t *testing.T) {
	m := &memoryRiverRecord{}
	_, writer, err := OpenRiverRecord(m)
	if err != nil {
		t.Fatal(err)
	}
	state := river.New()
	state.Level = 5
	if err := writer(state); err == nil || m.primary != nil {
		t.Fatalf("invalid state committed: %v", err)
	}
}
