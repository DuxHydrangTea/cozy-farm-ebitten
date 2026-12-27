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

// RiverRealtimeRecordBackend is optional for legacy backends. The extended
// CAS must preserve both backup fields and reject any differing existing
// realtime backup before atomically writing the primary.
type RiverRealtimeRecordBackend interface {
	RiverRecordBackend
	ReadRealtime() (primary, legacy, realtime []byte, err error)
	CompareAndSwapRealtime(observed, next, newLegacy, newRealtime []byte) error
}

// OpenRiverRecord validates an observed browser snapshot without writing. An
// inaccessible, corrupt, or orphaned-backup slot is never treated as new.
func OpenRiverRecord(store RiverRecordBackend) (*river.State, func(*river.State) error, error) {
	var raw, backup, realtime []byte
	var err error
	extended, hasRealtime := store.(RiverRealtimeRecordBackend)
	if hasRealtime {
		raw, backup, realtime, err = extended.ReadRealtime()
	} else {
		raw, backup, err = store.Read()
	}
	if err != nil {
		return nil, nil, err
	}
	if len(raw) > RiverRecordLimit || len(backup) > RiverRecordLimit || len(realtime) > RiverRecordLimit || (raw == nil && (backup != nil || realtime != nil)) {
		return nil, nil, fmt.Errorf("%w: invalid browser save record", ErrProtected)
	}
	s := river.New()
	if raw != nil {
		s, err = decodeRiver(raw)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: invalid browser save: %v", ErrProtected, err)
		}
		if s.Version >= preLivestockVersion {
			return nil, nil, fmt.Errorf("%w: V11/V12 need native desktop migration backups", ErrProtected)
		}
	}
	observed := bytes.Clone(raw)
	write := func(state *river.State) error {
		if state == nil || state.Version >= preLivestockVersion {
			return fmt.Errorf("%w: browser backend cannot publish V11/V12 migration backups", ErrProtected)
		}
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
		newRealtime, err := needRealtimeBackup(observed, state.Version)
		if err != nil {
			return err
		}
		var archive []byte
		if newRealtime {
			if !hasRealtime {
				return fmt.Errorf("%w: browser backend cannot archive pre-realtime primary", ErrProtected)
			}
			if realtime != nil && !bytes.Equal(realtime, observed) {
				return fmt.Errorf("%w: browser pre-realtime backup differs", ErrProtected)
			}
			archive = observed // passed even on exact retry, enforcing backend CAS
		}
		if hasRealtime {
			err = extended.CompareAndSwapRealtime(observed, data, newLegacy, archive)
		} else {
			err = store.CompareAndSwap(observed, data, newLegacy)
		}
		if err != nil {
			return err
		}
		if archive != nil {
			realtime = archive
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
