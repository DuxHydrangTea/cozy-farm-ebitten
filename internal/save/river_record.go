package save

import (
	"bytes"
	"encoding/json"
	"fmt"

	"cozyfarm.local/golang/internal/world/river"
)

// RiverRecordLimit bounds browser save operations before a snapshot is decoded.
const RiverRecordLimit = 16 << 20

// RiverRecordBackend implements one browser-local slot. CompareAndSwap must
// compare the exact observed primary and commit the replacement and any new
// legacy backup atomically; it returns ErrRiverSaveConflict if stale.
type RiverRecordBackend interface {
	Read() (primary, legacy []byte, err error)
	CompareAndSwap(observed, next, newLegacy []byte) error
}

// OpenRiverRecord validates an observed browser snapshot without writing. An
// inaccessible, corrupt, or orphaned-backup slot is never treated as new.
func OpenRiverRecord(store RiverRecordBackend) (*river.State, func(*river.State) error, error) {
	raw, backup, err := store.Read()
	if err != nil {
		return nil, nil, err
	}
	if len(raw) > RiverRecordLimit || len(backup) > RiverRecordLimit || (raw == nil && backup != nil) {
		return nil, nil, fmt.Errorf("%w: invalid browser save record", ErrProtected)
	}
	s := river.New()
	if raw != nil {
		s, err = decodeRiver(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: invalid browser save: %v", ErrProtected, err)
		}
	}
	observed := bytes.Clone(raw)
	write := func(state *river.State) error {
		if err := state.Validate(); err != nil {
			return err
		}
		data, err := json.Marshal(state)
		if err != nil {
			return err
		}
		if len(data)+1 > RiverRecordLimit {
			return fmt.Errorf("%w: browser save exceeds %d bytes", ErrProtected, RiverRecordLimit)
		}
		data = append(data, '\n')
		var newLegacy []byte
		if state.LegacyEconomyLoaded && observed != nil {
			if backup == nil {
				newLegacy = observed
			} else if _, err := decodeRiver(backup); err != nil {
				return fmt.Errorf("%w: invalid browser migration backup: %v", ErrProtected, err)
			}
		}
		if err := store.CompareAndSwap(observed, data, newLegacy); err != nil {
			return err
		}
		if newLegacy != nil {
			backup = newLegacy
		}
		observed = data
		state.LegacyEconomyLoaded = false
		return nil
	}
	return s, write, nil
}
