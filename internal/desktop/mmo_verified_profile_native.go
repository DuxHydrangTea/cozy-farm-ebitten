//go:build !js

package desktop

import (
	"context"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// For a same-session foreground reconciliation only. New login, mode
// recovery, and unknown profiles keep the full loadMMO identity path.
func loadMMOAfterVerifiedProfile(ctx context.Context, api client.API, a client.Auth, prior client.Loaded) mmoResult {
	auth, loaded, err := client.FetchFarmAfterVerifiedProfile(ctx, api, a, prior)
	if err != nil {
		return mmoResult{auth: auth, err: err}
	}
	if loaded.Profile.AppearanceID != protocol.DefaultAppearanceKey {
		return mmoResult{auth: auth, err: client.ErrResponse}
	}
	state, err := decodeMMOFarm(loaded.Farm)
	return mmoResult{auth: auth, loaded: loaded, state: state, err: err}
}
