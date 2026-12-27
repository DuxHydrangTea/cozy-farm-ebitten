package domain

import (
	"context"
	"cozyfarm.local/golang/internal/world"
	"crypto/sha256"
	"encoding/json"
	"time"
)

// PreparedCommand provides an immutable request fingerprint and gameplay
// callback for storage.Apply. The server binds authenticated owner/farm IDs
// and request ID outside this package. Storage compares the hash before CAS,
// returning the stored response for the same request and rejecting changed
// payload or expected revision under a reused request ID.
type PreparedCommand struct {
	Hash   [32]byte
	mutate func(Farm, *world.Vec) (Farm, []byte, error)
}

func (p PreparedCommand) Mutate(f Farm) (Farm, []byte, error) {
	if p.mutate == nil {
		return Farm{}, nil, ErrInvalidAction
	}
	return p.mutate(f, nil)
}

// MutateAt accepts only a trusted server pose captured under the farm actor
// lock. It is deliberately absent from the canonical client request hash.
func (p PreparedCommand) MutateAt(f Farm, pose world.Vec) (Farm, []byte, error) {
	if p.mutate == nil {
		return Farm{}, nil, ErrInvalidAction
	}
	return p.mutate(f, &pose)
}

// PrepareCommand pins the trusted clock observation outside transaction retry.
// Hash excludes that observation (a network retry can happen later); hash
// includes revision, schema version, type and normalized validated arguments.
func PrepareCommand(ctx context.Context, observed time.Time, expectedRevision int64, cmd Command) (PreparedCommand, error) {
	if err := ctx.Err(); err != nil {
		return PreparedCommand{}, err
	}
	if expectedRevision < 0 {
		return PreparedCommand{}, ErrInvalidAction
	}
	value, err := decodeCommand(cmd)
	if err != nil {
		return PreparedCommand{}, err
	}
	// Canonical JSON of typed data: alternate whitespace/key order is the same
	// request, but all semantically different actions/revisions differ.
	body, err := json.Marshal(struct {
		Version  int    `json:"version"`
		Revision int64  `json:"revision"`
		Type     string `json:"type"`
		Row      int    `json:"row"`
		Col      int    `json:"col"`
		CropID   int    `json:"crop_id"`
	}{1, expectedRevision, cmd.Type, value.Row, value.Col, value.CropID})
	if err != nil {
		return PreparedCommand{}, err
	}
	// The caller may reuse or change a RawMessage after PrepareCommand returns.
	// Copy it now: the exact validated arguments and hash must remain aligned.
	copyCmd := Command{Type: cmd.Type, Payload: append(json.RawMessage(nil), cmd.Payload...)}
	return PreparedCommand{Hash: sha256.Sum256(body), mutate: func(f Farm, pose *world.Vec) (Farm, []byte, error) {
		next, result, err := executeAt(ctx, f, observed, copyCmd, pose)
		if err != nil {
			return Farm{}, nil, err
		}
		response, err := json.Marshal(result)
		if err != nil {
			return Farm{}, nil, err
		}
		return next, response, nil
	}}, nil
}
