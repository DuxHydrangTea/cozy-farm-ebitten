//go:build !js

package desktop

import (
	"context"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// For a same-session foreground reconciliation only. New login, mode
// recovery, and unknown profiles keep the full loadMMO identity path.
func loadMMOAfterVerifiedProfile(ctx context.Context, api client.API, a client.Auth, prior client.Loaded) mmoSnapshotResult {
	auth, loaded, err := client.FetchFarmAfterVerifiedProfile(ctx, api, a, prior)
	if err != nil {
		return mmoSnapshotResult{auth: auth, err: err}
	}
	if loaded.Profile.AppearanceID != protocol.DefaultAppearanceKey {
		return mmoSnapshotResult{auth: auth, err: client.ErrResponse}
	}
	state, err := decodeMMOFarm(loaded.Farm)
	return mmoSnapshotResult{auth: auth, loaded: loaded, state: state, err: err}
}
