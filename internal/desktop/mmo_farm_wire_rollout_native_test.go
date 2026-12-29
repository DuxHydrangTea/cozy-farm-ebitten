//go:build !js

package desktop

import (
	"context"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
)

type farmWireRolloutMock struct {
	client.FarmMovementAPI
	legacy, prediction int
}

func (m *farmWireRolloutMock) OpenFarmSocket(context.Context, client.Auth) (*client.FarmSocket, error) {
	m.legacy++
	return nil, client.ErrIdentity
}
func (m *farmWireRolloutMock) OpenFarmPredictionSocket(context.Context, client.Auth) (*client.FarmSocket, error) {
	m.prediction++
	return nil, client.ErrResponse
}

type farmWireLegacyOnly struct{ client.FarmMovementAPI }

type indoorWireRolloutMock struct {
	client.IndoorTransport
	legacy, prediction int
}

func (m *indoorWireRolloutMock) RecoverIndoorMode(context.Context, client.Auth) (client.IndoorRecovery, error) {
	m.legacy++
	return client.IndoorRecovery{}, client.ErrIdentity
}
func (m *indoorWireRolloutMock) RecoverIndoorModeWithFarmPrediction(context.Context, client.Auth) (client.IndoorRecovery, error) {
	m.prediction++
	return client.IndoorRecovery{}, client.ErrResponse
}

type indoorWireLegacyOnly struct{ client.IndoorTransport }

func TestMMOFarmWireRolloutExplicitAdapters(t *testing.T) {
	ctx := context.Background()
	a := client.Auth{}
	m := &farmWireRolloutMock{}
	if _, err := dialMMOFarmMovement(ctx, m, a, false); err != client.ErrIdentity || m.legacy != 1 || m.prediction != 0 {
		t.Fatal("default farm capability dial", err, m)
	}
	if _, err := dialMMOFarmMovement(ctx, m, a, true); err != client.ErrResponse || m.legacy != 1 || m.prediction != 1 {
		t.Fatal("explicit failure retried legacy", err, m)
	}
	if _, err := dialMMOFarmMovement(ctx, farmWireLegacyOnly{m}, a, true); err != client.ErrIdentity || m.legacy != 2 || m.prediction != 1 {
		t.Fatal("legacy-only adapter changed", err, m)
	}
	i := &indoorWireRolloutMock{}
	if v := indoorRecoveryResult(ctx, i, a, 0, "recover", false); v.err != client.ErrIdentity || i.legacy != 1 || i.prediction != 0 {
		t.Fatal("default indoor recovery changed", v.err, i)
	}
	if v := indoorRecoveryResult(ctx, i, a, 0, "recover", true); v.err != client.ErrResponse || i.legacy != 1 || i.prediction != 1 {
		t.Fatal("explicit indoor recovery retried legacy", v.err, i)
	}
	if v := indoorRecoveryResult(ctx, indoorWireLegacyOnly{i}, a, 0, "recover", true); v.err != client.ErrIdentity || i.legacy != 2 || i.prediction != 1 {
		t.Fatal("legacy-only room adapter changed", v.err, i)
	}
}

// The same native return/recovery loaders used after town and room
// transitions must retain the explicit per-connection flag. Real loopback
// production server, owned synthetic accounts; no authority or save changes.
func TestMMOFarmWireRolloutReturnLoadersRealTCP(t *testing.T) {
	f := newTownWireFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	g := &mmoShell{}
	for idx, enabled := range []bool{false, true} {
		a := f.auth[idx]
		loaded := g.loadFarmMode(ctx, f.api, a, "recover_farm", enabled)
		if loaded.err != nil || loaded.farm == nil {
			t.Fatal("town return loader", enabled, loaded.err)
		}
		if _, ok := loaded.farm.LatestFarmPrediction(); ok != enabled {
			t.Fatal("town return wrong negotiation", enabled, ok)
		}
		loaded.farm.Close()
		<-loaded.farm.Done()
		// Allow normal WS rate bucket and disconnect processing to refill.
		time.Sleep(700 * time.Millisecond)
		v := indoorRecoveryResult(ctx, f.api, a, loaded.loaded.Farm.Revision, "recover", enabled)
		if v.err != nil || v.recovery.Mode != client.IndoorRecoveryFarm || v.recovery.Farm == nil {
			t.Fatal("indoor farm recovery", enabled, v.err)
		}
		if _, ok := v.recovery.Farm.LatestFarmPrediction(); ok != enabled {
			t.Fatal("indoor farm return wrong negotiation", enabled, ok)
		}
		v.close()
	}
}
