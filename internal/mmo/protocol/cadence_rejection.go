package protocol

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// FarmArmRejectedHeader is additive HTTP metadata. Old clients ignore it and
// reconcile as before; it is not a new status/cancel ACK or a receipt.
const FarmArmRejectedHeader = "X-Cozy-Arm-Rejected"

// FarmArmRejectionProof correlates a definitive rejection of the one
// original ARM HTTP call to its immutable request, live generation and
// error code. The server must only emit it after its receipt/CAS check
// and while the exact lease is locked with no pending action for this ID.
// It is not an authentication token; it travels on the authenticated API.
func FarmArmRejectionProof(q ToolActionRequest, generation uint64, code ErrorCode) string {
	if generation == 0 {
		return ""
	}
	switch code {
	case CodeInvalidAction, CodeBagFull, CodeActionBusy, CodeActionCooldown:
	default:
		return ""
	}
	if _, err := DecodeToolIntent(q); err != nil {
		return ""
	}
	raw, err := json.Marshal(struct {
		Version    string
		Request    ToolActionRequest
		Generation uint64
		Code       ErrorCode
	}{"farm-arm-rejected-v1", q, generation, code})
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}
