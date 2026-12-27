package save

import (
	"encoding/json"
	"fmt"
)

// The independent V12 archive records exact pre-upgrade observed bytes. A
// direct jump from an older slot retains identical raw bytes in every
// applicable migration archive, never overwriting existing archives.
func needUnitEconomyBackup(raw []byte, nextVersion int) (bool, error) {
	if raw == nil {
		return false, nil
	}
	var v struct{ Version int }
	if err := json.Unmarshal(raw, &v); err != nil {
		if nextVersion >= preUnitEconomyVersion {
			return false, fmt.Errorf("%w: invalid pre-unit-economy primary: %v", ErrProtected, err)
		}
		return false, nil
	}
	if v.Version >= preUnitEconomyVersion {
		if nextVersion < v.Version {
			return false, fmt.Errorf("%w: unit economy downgrade prohibited", ErrProtected)
		}
		return false, nil
	}
	if nextVersion < preUnitEconomyVersion {
		return false, nil
	}
	if _, err := decodeRiver(raw); err != nil {
		return false, fmt.Errorf("%w: invalid pre-unit-economy primary: %v", ErrProtected, err)
	}
	return true, nil
}
