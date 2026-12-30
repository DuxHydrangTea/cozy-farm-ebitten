package domain

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// PreparedCommand provides an immutable request fingerprint and gameplay
// callback for storage.Apply. The server binds authenticated owner/farm IDs
// and request ID outside this package. Storage compares the hash before CAS,
// returning the stored response for the same request and rejecting changed
// payload or expected revision under a reused request ID.
type PreparedCommand struct {
	Hash        [32]byte
	mutate      func(Farm, *world.Vec, *TownCommandPose, *IndoorCommandPose) (Farm, []byte, error)
	mutateState func(*r.State, *world.Vec, *TownCommandPose, *IndoorCommandPose) (StateOutcome, []byte, error)
	location    CommandLocation
}

func (p PreparedCommand) Mutate(f Farm) (Farm, []byte, error) {
	if p.mutate == nil {
		return Farm{}, nil, ErrInvalidAction
	}
	return p.mutate(f, nil, nil, nil)
}

// Location is an explicit server-only command category used by mode admission.
// Transport checks this only in a new mutation callback after receipt lookup.
func (p PreparedCommand) Location() CommandLocation { return p.location }

// MutateTownAt applies a town or journal action using a trusted current
// town lease projection. The immutable fingerprint is identical to Mutate;
// a replay therefore does not demand a new lease or change its response.
func (p PreparedCommand) MutateTownAt(f Farm, pose TownCommandPose) (Farm, []byte, error) {
	if p.mutate == nil || p.location != LocationTown && p.location != LocationJournal {
		return Farm{}, nil, ErrInvalidAction
	}
	return p.mutate(f, nil, &pose, nil)
}

// MutateAt installs only the exact authoritative farm movement pose. The
// canonical client hash never includes location, generation, or either pose.
func (p PreparedCommand) MutateAt(f Farm, pose world.Vec) (Farm, []byte, error) {
	if p.mutate == nil || p.location != LocationFarm && p.location != LocationJournal {
		return Farm{}, nil, ErrInvalidAction
	}
	return p.mutate(f, &pose, nil, nil)
}

// MutateInteriorAt is available only to the four classified furniture
// actions. Runtime admission remains disabled until an exact live indoor
// lease/command ticket is wired. The fingerprint is unchanged by mode/pose.
func (p PreparedCommand) MutateInteriorAt(f Farm, pose IndoorCommandPose) (Farm, []byte, error) {
	if p.mutate == nil || p.location != LocationInterior {
		return Farm{}, nil, ErrInvalidAction
	}
	return p.mutate(f, nil, nil, &pose)
}

// PrepareCommand pins the trusted clock observation outside transaction retry.
// Hash excludes that observation (a network retry can happen later); hash
// includes revision, schema version, type and normalized validated arguments.
func PrepareCommand(ctx context.Context, observed time.Time, expectedRevision int64, cmd Command) (PreparedCommand, error) {
	return PrepareCommandWithNature(ctx, observed, expectedRevision, cmd, NatureReadiness{})
}

// PrepareCommandWithNature only accepts the opaque verified server boot token.
func PrepareCommandWithNature(ctx context.Context, observed time.Time, expectedRevision int64, cmd Command, nature NatureReadiness) (PreparedCommand, error) {
	if err := ctx.Err(); err != nil {
		return PreparedCommand{}, err
	}
	if expectedRevision < 0 {
		return PreparedCommand{}, ErrInvalidAction
	}
	prepared, err := compileCommandWithNature(cmd, nature)
	if err != nil {
		return PreparedCommand{}, err
	}
	body, err := prepared.fingerprint(expectedRevision)
	if err != nil {
		return PreparedCommand{}, err
	}

	return PreparedCommand{Hash: sha256.Sum256(body), location: LocationsForCommand(protocol.CommandType(cmd.Type)), mutate: func(f Farm, farm *world.Vec, town *TownCommandPose, indoor *IndoorCommandPose) (Farm, []byte, error) {
		if protocol.CommandType(cmd.Type) == protocol.CommandCollectionObserve && town == nil {
			return Farm{}, nil, ErrInvalidAction
		}
		next, result, err := executePreparedWithPose(ctx, f, observed, prepared, farm, town, indoor)
		if err != nil {
			return Farm{}, nil, err
		}
		response, err := json.Marshal(result)
		if err != nil {
			return Farm{}, nil, err
		}
		return next, response, nil
	}, mutateState: bindPreparedStateMutator(ctx, observed, cmd, prepared)}, nil
}
