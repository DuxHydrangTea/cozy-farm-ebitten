package save

import (
	"crypto/rand"
	"encoding/binary"
)

// NewFishingSeed generates a stable per-save seed only for a confirmed first
// rod introduction. The State-owned adapter stages it together with the
// rod and observed whole-State writer, retaining it after a failed write.
// Never call this from load, render, cast or a deterministic QA fixture.
func NewFishingSeed() (uint64, error) {
	for {
		var raw [8]byte
		if _, err := rand.Read(raw[:]); err != nil {
			return 0, err
		}
		if value := binary.LittleEndian.Uint64(raw[:]); value != 0 {
			return value, nil
		}
	}
}
