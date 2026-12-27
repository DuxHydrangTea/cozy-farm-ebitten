package domain

import (
	"context"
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
	mutate func(Farm) (Farm, []byte, error)
}

func (p PreparedCommand) Mutate(f Farm) (Farm, []byte, error) {
	if p.mutate == nil {
		return Farm{}, nil, ErrInvalidAction
	}
	return p.mutate(f)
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
	prepared, err := compileCommand(cmd)
	if err != nil {
		return PreparedCommand{}, err
	}
	body, err := prepared.fingerprint(expectedRevision)
	if err != nil {
		return PreparedCommand{}, err
	}

	return PreparedCommand{Hash: sha256.Sum256(body), mutate: func(f Farm) (Farm, []byte, error) {
		next, result, err := executePrepared(ctx, f, observed, prepared)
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
