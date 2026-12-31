//go:build !js

package desktop

import (
	"testing"

	"cozyfarm.local/golang/internal/landground"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	e "github.com/hajimehoshi/ebiten/v2"
)

// Session disposal must retire both active and parked preview resources,
// while a separate renderer's immutable art/cache remains independent.
func TestDuxMMOSoilOwnerResetRetiresBothPreviews(t *testing.T) {
	parts := landground.Farmland(func(_, _ int) bool { return true })
	coord := soilChunkCoord{1, 1}
	makePreview := func(t *testing.T) *riverGame {
		t.Helper()
		p := &riverGame{s: r.New(), art: map[string]*e.Image{}}
		pixels := soilSyntheticAtlases()["dry"]
		src := e.NewImageFromImage(pixels)
		p.art["dry"] = src
		t.Cleanup(src.Deallocate)
		t.Cleanup(p.soilChunks.clear)
		t.Cleanup(p.soilAtlas.clear)
		if !p.soilAtlas.install("dry", src, pixels) {
			t.Fatal("cannot install synthetic atlas")
		}
		p.soilChunks.store(coord, soilChunkSignature{soilPresent}, e.NewImage(1, 1))
		return p
	}
	for _, identityReject := range []bool{false, true} {
		for _, alias := range []bool{false, true} {
			name := "reset"
			if identityReject {
				name = "identity-reject"
			}
			if alias {
				name += "/aliased"
			} else {
				name += "/distinct"
			}
			t.Run(name, func(t *testing.T) {
				active, unrelated := makePreview(t), makePreview(t)
				parked := active
				if !alias {
					parked = makePreview(t)
				}
				g := &mmoShell{
					mmoWorldView: mmoWorldView{preview: active, cachedPreview: parked},
				}
				if identityReject {
					g.auth = client.Auth{AccessToken: "synthetic", FarmID: "qa", Account: protocol.Account{ID: "owner"}}
					foreign := client.Loaded{Profile: client.Profile{Account: protocol.Account{ID: "other"}, FarmID: "qa", AppearanceID: protocol.DefaultAppearanceKey}, Farm: client.Farm{FarmID: "qa"}}
					if g.installMMOSnapshot(foreign, r.New()) {
						t.Fatal("foreign owner snapshot accepted")
					}
				} else {
					g.resetSession()
				}
				if g.preview != nil || g.cachedPreview != nil {
					t.Fatal("owner disposal kept preview")
				}
				for _, p := range []*riverGame{active, parked} {
					if len(p.soilChunks.entries) != 0 || p.soilChunks.clock != 0 || p.soilAtlas.lookup("dry", p.art["dry"], parts) != nil {
						t.Fatal("owner disposal retained old cache or atlas")
					}
				}
				if len(unrelated.soilChunks.entries) != 1 || unrelated.soilAtlas.lookup("dry", unrelated.art["dry"], parts) == nil {
					t.Fatal("owner disposal affected unrelated renderer")
				}
			})
		}
	}
}
