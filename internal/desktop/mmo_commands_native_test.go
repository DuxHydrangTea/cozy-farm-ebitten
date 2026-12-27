//go:build !js

package desktop

import (
	"context"
	"encoding/json"

	"reflect"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

type commandQAMock struct {
	a         client.Auth
	farm      client.Farm
	requests  []protocol.CommandRequest
	failFirst bool
	failRead  bool
}

func (m *commandQAMock) Register(context.Context, string, string) (client.Auth, error) {
	return m.a, nil
}
func (m *commandQAMock) Login(context.Context, string, string) (client.Auth, error) { return m.a, nil }
func (m *commandQAMock) Refresh(context.Context, string) (client.Auth, error)       { return m.a, nil }
func (m *commandQAMock) Logout(context.Context, client.Auth) error                  { return nil }
func (m *commandQAMock) Me(context.Context, string) (client.Profile, error) {
	return client.Profile{Account: m.a.Account, FarmID: m.a.FarmID, AppearanceID: "default"}, nil
}
func (m *commandQAMock) Farm(context.Context, string) (client.Farm, error) {
	if m.failRead {
		return client.Farm{}, client.ErrTransport
	}
	return m.farm, nil
}
func (m *commandQAMock) Command(_ context.Context, _ string, q protocol.CommandRequest) (protocol.CommandResponse, error) {
	m.requests = append(m.requests, q)
	if m.failFirst && len(m.requests) == 1 {
		return protocol.CommandResponse{}, client.ErrTransport
	}
	return protocol.CommandResponse{Revision: q.ExpectedRevision + 1, ServerTime: m.farm.ServerTime, Result: json.RawMessage(`{"quantity":100}`)}, nil
}
func makeMMOCommandQA(t *testing.T) (*mmoShell, *commandQAMock, []byte) {
	t.Helper()
	f := mmoTestSnapshot(t)
	s, e := decodeMMOFarm(f)
	if e != nil {
		t.Fatal(e)
	}
	access, e := auth.GenerateToken()
	if e != nil {
		t.Fatal(e)
	}
	refresh, e := auth.GenerateToken()
	if e != nil {
		t.Fatal(e)
	}
	a := client.Auth{AccessToken: access, AccessExpiresAt: f.ServerTime.Add(time.Minute), RefreshToken: refresh, RefreshExpiresAt: f.ServerTime.Add(time.Hour), Account: client.Account{ID: "acct", Username: "qa_pink"}, FarmID: f.FarmID}
	original, e := json.Marshal(s)
	if e != nil {
		t.Fatal(e)
	}
	f.Revision++
	m := &commandQAMock{a: a, farm: f}
	g := &mmoShell{api: m, auth: a, loaded: client.Loaded{Farm: client.Farm{FarmID: f.FarmID, Revision: 1}}, preview: &riverGame{s: s}, hasRevision: true, lastRevision: 1}
	g.cachedPreview = g.preview
	g.commands.kind = protocol.CommandHarvest
	return g, m, original
}
func pollCommandQA(t *testing.T, g *mmoShell) {
	t.Helper()
	timeout := time.After(time.Second)
	for g.pending != nil {
		g.poll()
		if g.pending == nil {
			break
		}
		select {
		case <-timeout:
			t.Fatal("command worker timed out")
		case <-time.After(time.Millisecond):
		}
	}
}
func TestMMOCommandUnknownResultRetainsUUID(t *testing.T) {
	g, m, original := makeMMOCommandQA(t)
	m.failFirst = true
	g.newFarmCommand(r.At(3, 4))
	if !g.commands.busy {
		t.Fatal("expected pending command")
	}
	g.newFarmCommand(r.At(4, 4)) // duplicate click ignored during pending
	pollCommandQA(t, g)
	if g.commands.retry == nil || g.commands.busy || g.preview == nil || len(m.requests) != 1 {
		t.Fatal("uncertain command did not retain one request")
	}
	raw, _ := json.Marshal(g.preview.s)
	if string(raw) != string(original) {
		t.Fatal("optimistic local mutation")
	}
	g.newFarmCommand(r.At(9, 9)) // cannot enqueue another action while unknown
	if g.pending != nil {
		t.Fatal("new command accepted before resolve")
	}
	g.reconnect() // RetrySame action (not GET); retain the request byte-for-byte.
	pollCommandQA(t, g)
	if len(m.requests) != 2 || !reflect.DeepEqual(m.requests[0], m.requests[1]) || g.commands.retry != nil || g.loaded.Farm.Revision != 2 || g.preview == nil {
		t.Fatal("retry did not resolve same UUID on server")
	}
}
func TestMMOCommandAcceptedThenFailedGet(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	m.failRead = true
	g.newFarmCommand(r.At(3, 4))
	pollCommandQA(t, g)
	if len(m.requests) != 1 || g.commands.retry != nil || g.preview != nil || g.cachedPreview == nil {
		t.Fatal("known commit must hide stale preview and never retry POST")
	}
	m.failRead = false
	m.farm.Revision = 1
	g.reconnect()
	pollCommandQA(t, g)
	if g.preview != nil || g.lastRevision != 2 || len(m.requests) != 1 {
		t.Fatal("GET after acknowledged receipt accepted older revision")
	}
	m.farm.Revision = 2
	g.reconnect()
	pollCommandQA(t, g)
	if len(m.requests) != 1 || g.preview == nil || g.loaded.Farm.Revision != 2 {
		t.Fatal("reconnect must be GET only")
	}
}
func TestMMOCommandWrongTargetBlockedFrontend(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	g.newFarmCommand(r.At(-1, 3))
	if g.pending != nil || len(m.requests) != 0 {
		t.Fatal("sent invalid tile")
	}
	g.commands.kind = protocol.CommandSow
	g.commands.cropChosen = false
	g.newFarmCommand(r.At(3, 4))
	if g.pending != nil || g.notice == "" {
		t.Fatal("sent nonexistent seed")
	}
}
