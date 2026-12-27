package domain

import (
	"context"

	"cozyfarm.local/golang/internal/world"
)

// CheckpointPose changes only the already-swept authoritative farm pose
// (and any permitted due resource respawn). A caller must bind this to the
// revision+ownership transaction of the collision view; no clock advances.
func CheckpointPose(ctx context.Context, f Farm, pose world.Vec) (Farm, error) {
	if err := ctx.Err(); err != nil {
		return Farm{}, err
	}
	s, err := Decode(f)
	if err != nil {
		return Farm{}, err
	}
	if !s.CommitFarmPose(pose) {
		return Farm{}, ErrInvalidAction
	}
	return encode(ctx, s)
}
