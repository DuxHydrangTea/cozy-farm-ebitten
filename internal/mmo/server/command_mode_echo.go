package server

import (
	"net/http"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Private server correlation, constructed only from the authenticated
// request. Never part of the command DTO, receipt, fingerprint, or log.
type commandModeEcho struct {
	farm, town, indoor uint64
	bearer             string
}

// No header means receipt-only recovery. Invalid syntax (even for replay)
// fails before repository lookup; a valid stale header still allows the
// immutable account-owned receipt to replay before fresh mode admission.
func parseCommandModeEcho(r *http.Request) (commandModeEcho, error) {
	var v commandModeEcho
	var err error
	v.farm, err = generationHeader(r, protocol.FarmGenerationHeader)
	if err != nil {
		return commandModeEcho{}, err
	}
	v.town, err = generationHeader(r, protocol.TownGenerationHeader)
	if err != nil {
		return commandModeEcho{}, err
	}
	v.indoor, err = generationHeader(r, protocol.IndoorGenerationHeader)
	if err != nil {
		return commandModeEcho{}, err
	}
	if v.farm != 0 && (v.town != 0 || v.indoor != 0) || v.town != 0 && v.indoor != 0 {
		return commandModeEcho{}, protocol.ErrorFor(protocol.CodeInvalidRequest)
	}
	v.bearer, _ = bearer(r)
	return v, nil
}
