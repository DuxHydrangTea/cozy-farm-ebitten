package protocol

import (
	"encoding/base64"
	"time"
)

// FarmViewHeader is explicit opt-in; old GETs have no validator or new DTO.
// "init" requests the first full view. Subsequent canonical opaque 32-byte
// tokens use base64url. Tokens are never auth and reveal no snapshot digest.
const FarmViewHeader = "X-Cozy-Farm-View"
const FarmViewInit = "init"

func ValidFarmViewToken(s string) bool {
	if len(s) != 43 {
		return false
	}
	var v [32]byte
	n, e := base64.RawURLEncoding.Strict().Decode(v[:], []byte(s))
	return e == nil && n == len(v)
}

type FarmUnchangedResponse struct {
	Unchanged bool `json:"unchanged"`
	// Capability is current server metadata, not part of the saved snapshot.
	NatureReady       bool      `json:"nature_ready"`
	ModeCommandsBound bool      `json:"mode_commands_bound"`
	FarmID            string    `json:"farm_id"`
	SchemaVersion     int       `json:"schema_version"`
	Revision          int64     `json:"revision"`
	ServerTime        time.Time `json:"server_time"`
	LastSimulatedAt   time.Time `json:"last_simulated_at"`
}
