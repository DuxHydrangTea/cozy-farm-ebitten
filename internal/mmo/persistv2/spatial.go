package persistv2

import (
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
)

const HybridCodecVersion = 2

// ValidateProjection bounds and checks canonical keys before SQL writes or
// codec composition. It does not replace the strict pinned spatial codec or
// the actual V12 domain validator, including the anchor's UTC cursor check.
func ValidateProjection(p Projection) error {
	if !ValidateUniqueJSON(p.Aux) {
		return ErrProjection
	}
	if p.CodecVersion == EconomyCodecVersion {
		return ValidateEconomyProjection(p)
	}
	if p.CodecVersion != HybridCodecVersion || p.MapID != "river-v12" || len(p.MapDigest) != 64 || strings.ToLower(p.MapDigest) != p.MapDigest || p.ChunkSize != 16 && p.ChunkSize != 32 || p.ObjectCount < 3 || p.ObjectCount > 25600 {
		return ErrProjection
	}
	if _, err := hex.DecodeString(p.MapDigest); err != nil {
		return ErrProjection
	}
	// Reuse the stage-one economy validation without treating spatial records
	// as an economy layout. No authority is inferred from chunk size alone.
	inner := p
	inner.CodecVersion = EconomyCodecVersion
	inner.MapID = ""
	inner.MapDigest = ""
	inner.ChunkSize = 0
	inner.ObjectCount = 0
	inner.Chunks = nil
	inner.Entities = nil
	if err := ValidateEconomyProjection(inner); err != nil {
		return err
	}
	total := len(p.Aux)
	prevY, prevX := -1, -1
	for _, c := range p.Chunks {
		if c.X < 0 || c.Y < 0 || c.X > (200-1)/p.ChunkSize || c.Y > (128-1)/p.ChunkSize || c.Y < prevY || c.Y == prevY && c.X <= prevX || len(c.Data) == 0 || len(c.Data) > MaxBytes || !json.Valid(c.Data) {
			return ErrProjection
		}
		total += len(c.Data)
		if total > 2*MaxBytes {
			return ErrProjection
		}
		prevY, prevX = c.Y, c.X
	}
	prev := -1
	for _, e := range p.Entities {
		if e.Kind != "river_object" || e.Order <= prev || e.Order < 0 || e.Order >= p.ObjectCount || e.ID != strconv.Itoa(e.Order) || len(e.Data) == 0 || len(e.Data) > MaxBytes || !json.Valid(e.Data) {
			return ErrProjection
		}
		total += len(e.Data)
		if total > 2*MaxBytes {
			return ErrProjection
		}
		prev = e.Order
	}
	return nil
}
