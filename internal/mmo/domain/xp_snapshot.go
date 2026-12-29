package domain

import (
	"strconv"
	"strings"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

// V1 stores exact BYTEA snapshot bytes. The optional canonical total_xp field
// is additive: absence is legacy zero, but null, wrong-case aliases and
// duplicates are not valid authoritatively persisted XP. State.ValidateLoaded
// owns the numeric gameplay range; this is only a shallow wire-shape guard.
// Decode has already successfully parsed the JSON. Walking the raw field
// spans avoids a second full unmarshal/copy of large Fields/Objects arrays.
func validSnapshotXP(raw []byte) bool {
	seen := false
	return protocol.VisitValidatedObjectFields(raw, func(key string, start, end int) bool {
		if !strings.EqualFold(key, "total_xp") {
			return true
		}
		if seen || key != "total_xp" || start >= end {
			return false
		}
		seen = true
		// A canonical nonnegative JSON integer; strings, null, float,
		// exponent notation and negative zero cannot masquerade as zero.
		for _, c := range raw[start:end] {
			if c < '0' || c > '9' {
				return false
			}
		}
		_, err := strconv.ParseInt(string(raw[start:end]), 10, 64)
		return err == nil
	})
}
