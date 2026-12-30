package client

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestFetchFarmAfterVerifiedProfile(t *testing.T) {
	for _, scenario := range []string{"same", "repeated", "no-proof", "different-api", "changed-profile", "different-token", "foreign-farm", "refresh", "refresh-second-401", "refresh-foreign-owner"} {
		t.Run(scenario, func(t *testing.T) {
			a := fixtureAuth()
			b := a
			b.AccessToken, b.RefreshToken = qaToken(3), qaToken(4)
			var calls []string
			phase := 0
			transport := roundTrip(func(req *http.Request) (*http.Response, error) {
				calls = append(calls, req.URL.Path)
				switch req.URL.Path {
				case protocol.RouteMe:
					return reply(200, Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: protocol.DefaultAppearanceKey}), nil
				case protocol.RouteFarm:
					f := fixtureFarm()
					if phase > 0 {
						f.Revision++
						if scenario == "foreign-farm" {
							f.FarmID = "foreign"
						}
						if scenario == "refresh" || scenario == "refresh-second-401" || scenario == "refresh-foreign-owner" {
							if req.Header.Get("Authorization") == "Bearer "+a.AccessToken || scenario == "refresh-second-401" {
								return reply(401, nil), nil
							}
						}
					}
					return reply(200, f), nil
				case protocol.RouteRefresh:
					if scenario == "refresh-foreign-owner" {
						b.Account.ID = "foreign"
					}
					return reply(200, b), nil
				default:
					t.Fatalf("unexpected request %s", req.URL.Path)
					return nil, nil
				}
			})
			h := mock(t, transport)
			ctx := context.Background()
			got, prior, err := Fetch(ctx, h, a)
			if err != nil || got != a || prior.profileProof == nil {
				t.Fatalf("initial load %v", err)
			}
			calls = nil
			phase++
			switch scenario {
			case "no-proof":
				prior.profileProof = nil
			case "different-api":
				h = mock(t, transport)
			case "changed-profile":
				prior.Profile.AppearanceID = "unknown"
			case "different-token":
				a = b
			}
			got, loaded, err := FetchFarmAfterVerifiedProfile(ctx, h, a, prior)
			want := []string{protocol.RouteFarm}
			switch scenario {
			case "no-proof", "different-api", "changed-profile", "different-token":
				want = []string{protocol.RouteMe, protocol.RouteFarm}
			case "refresh", "refresh-second-401":
				want = []string{protocol.RouteFarm, protocol.RouteRefresh, protocol.RouteMe, protocol.RouteFarm}
			case "refresh-foreign-owner":
				want = []string{protocol.RouteFarm, protocol.RouteRefresh}
			}
			if !reflect.DeepEqual(calls, want) {
				t.Fatalf("calls = %v, want %v", calls, want)
			}
			switch scenario {
			case "foreign-farm", "refresh-foreign-owner":
				if !errors.Is(err, ErrIdentity) || got.AccessToken != "" || loaded.Farm.FarmID != "" {
					t.Fatal("foreign identity exposed", err)
				}
				return
			case "refresh-second-401":
				if !IsUnauthenticated(err) || got.AccessToken != "" || loaded.Farm.FarmID != "" {
					t.Fatal("401 not failed closed", err)
				}
				return
			case "refresh":
				a = b
			}
			if err != nil || got != a || loaded.Profile.AppearanceID != protocol.DefaultAppearanceKey || loaded.Farm.Revision != prior.Farm.Revision+1 || loaded.profileProof == nil {
				t.Fatal("invalid result", err)
			}
			if scenario == "repeated" {
				calls = nil
				if _, _, err := FetchFarmAfterVerifiedProfile(ctx, h, a, loaded); err != nil || !reflect.DeepEqual(calls, []string{protocol.RouteFarm}) {
					t.Fatal("proof lost", calls, err)
				}
			}
		})
	}
}
