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
	a          client.Auth
	farm       client.Farm
	requests   []protocol.CommandRequest
	failFirst  bool
	failRead   bool
	malformed  bool
	unknown4xx bool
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
	if m.unknown4xx {
		return protocol.CommandResponse{}, &client.Error{Status: 400, Code: "HTTP_ERROR"}
	}
	raw := json.RawMessage(`{"affected":1,"item_id":32,"quantity":100}`)
	if m.malformed {
		raw = json.RawMessage(`{"pending":true}`)
	}
	return protocol.CommandResponse{Revision: q.ExpectedRevision + 1, ServerTime: m.farm.ServerTime, Result: raw}, nil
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
	g := &mmoShell{
		mmoSession:   mmoSession{auth: a},
		mmoWorldView: mmoWorldView{loaded: client.Loaded{Farm: client.Farm{FarmID: f.FarmID, Revision: 1}}, preview: &riverGame{s: s}, lastRevision: 1, hasRevision: true},
		mmoNetwork:   mmoNetwork{api: m},
	}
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

func TestMMOMalformedReceiptAndLogoutRecovery(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	m.malformed = true
	g.newFarmCommand(r.At(3, 4))
	pollCommandQA(t, g)
	if g.commands.retry == nil || g.notice != "Chưa nhận xác nhận. Đang tự xác minh đúng lệnh cũ." || g.loaded.Farm.Revision != 1 {
		t.Fatal("malformed receipt not visibly held")
	}
	want := *g.commands.retry
	owner := g.commandOwner()
	g.logout()
	pollCommandQA(t, g)
	if g.auth.AccessToken != "" || g.preview != nil || !g.tracker.unresolved(owner) || !reflect.DeepEqual(g.tracker.pending(owner).request, want) {
		t.Fatal("logout lost unresolved intent or retained auth")
	}
	// Simulate successful reauthentication of a different farm; its UI
	// must not inherit the prior request or reveal its contents.
	g.auth = m.a
	g.auth.FarmID = "different"
	g.restoreUnresolvedCommand()
	if g.commands.retry != nil {
		t.Fatal("another farm saw pending intent")
	}
	// Same owner/farm reinstallation restores only the exact old intent.
	g.auth = m.a
	g.restoreUnresolvedCommand()
	if g.commands.retry == nil || !reflect.DeepEqual(*g.commands.retry, want) {
		t.Fatal("same owner lost intent")
	}
	g.newFarmCommand(r.At(9, 9))
	if len(m.requests) != 1 {
		t.Fatal("new command attempted while unresolved")
	}
}

func TestMMOUnknown4xxResyncDoesNotCommitOrUnlock(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	m.unknown4xx = true
	g.newFarmCommand(r.At(3, 4))
	pollCommandQA(t, g)
	if g.commands.retry == nil || g.preview == nil || g.loaded.Farm.Revision != 2 || g.notice != "Chưa nhận xác nhận. Đang tự xác minh đúng lệnh cũ." {
		t.Fatal("unknown 4xx must fetch but hold exact intent")
	}
	g.newFarmCommand(r.At(9, 9))
	if g.pending != nil || len(m.requests) != 1 {
		t.Fatal("unknown outcome unlocked command")
	}
	m.unknown4xx = false
	g.reconnect()
	pollCommandQA(t, g)
	if g.commands.retry != nil || len(m.requests) != 2 || !reflect.DeepEqual(m.requests[0], m.requests[1]) || len(g.tracker.byOwner) != 0 {
		t.Fatal("replayed command did not settle")
	}
}

func TestMMOAcknowledgedReceiptSurvivesExpiredReadAsFloorOnly(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	owner := g.commandOwner()
	q, _ := client.NewCommand(1, protocol.CommandHarvest, 3, 4, 0)
	g.tracker.begin(owner, q, client.ModeFarm, nil)
	(mmoCommandResult{owner: owner,
		request: &q, command: &client.CommandOutcome{
			Receipt: &protocol.CommandResponse{Revision: 2, ServerTime: m.farm.ServerTime, Result: json.RawMessage(`{"affected":1,"item_id":32,"quantity":100}`)},
			ReadErr: &client.Error{Status: 401, Code: "UNAUTHENTICATED"},
		},
	}).applyMMO(g, mmoViewWitness{})
	if g.tracker.unresolved(owner) || g.auth.AccessToken != "" || g.acknowledgedFloor[owner] != 2 {
		t.Fatal("known commit should never retry POST after expiry")
	}
	g.auth = m.a
	g.restoreUnresolvedCommand()
	if g.commands.retry != nil {
		t.Fatal("known receipt restored as pending")
	}
	old := m.farm
	old.Revision = 1
	s, e := decodeMMOFarm(old)
	if e != nil {
		t.Fatal(e)
	}
	if g.installMMOSnapshot(client.Loaded{Farm: old}, s) || g.preview != nil || g.lastRevision != 2 {
		t.Fatal("relogin accepted pre-receipt revision")
	}
}

// The original bound intent remains bound across a fresh GET/re-login even
// when the latest response no longer advertises the capability. A warning or
// failed replay must never fall through to legacy Command.
type retainedModeQAMock struct {
	*commandQAMock
	replays []protocol.CommandRequest
	fresh   int
}

func (m *retainedModeQAMock) CommandFarmMode(_ context.Context, _ client.Auth, _ *client.FarmSocket, i client.ModeCommandIntent) (protocol.CommandResponse, error) {
	m.fresh++
	return protocol.CommandResponse{}, client.ErrTransport
}
func (m *retainedModeQAMock) CommandTownMode(_ context.Context, _ client.Auth, _ *client.TownConnection, i client.ModeCommandIntent) (protocol.CommandResponse, error) {
	m.fresh++
	return protocol.CommandResponse{}, client.ErrTransport
}
func (m *retainedModeQAMock) ReplayModeCommand(_ context.Context, _ client.Auth, i client.ModeCommandIntent) (protocol.CommandResponse, error) {
	m.replays = append(m.replays, i.Request())
	return protocol.CommandResponse{}, client.ErrModeNotReady
}
func TestMMORetainedFarmModeNeverDowngradesOnCurrentCapabilityLoss(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	loaded := g.loaded
	loaded.Profile = client.Profile{Account: g.auth.Account, FarmID: g.auth.FarmID, AppearanceID: "default"}
	loaded.Farm.ModeCommandsBound = true
	q, e := client.NewNonToolCommand(loaded.Farm.Revision, protocol.CommandBuildAcquire, protocol.BuildAcquirePayload{Kind: 1})
	if e != nil {
		t.Fatal(e)
	}
	i, e := client.NewModeReceiptIntent(g.auth, loaded, client.ModeFarm, q)
	if e != nil {
		t.Fatal(e)
	}
	owner := g.commandOwner()
	g.tracker.begin(owner, q, client.ModeFarm, &i)
	g.tracker.interrupt(owner)
	g.commands.retry = &q
	mm := &retainedModeQAMock{commandQAMock: m}
	g.api = mm
	// Deliberately exercise an adapter without FarmMovementAPI and a false
	// capability, where recomputing mode from the current view was unsafe.
	if g.movement.enabled || g.loaded.Farm.ModeCommandsBound {
		t.Fatal("fixture")
	}
	g.retryMMOCommand()
	pollCommandQA(t, g)
	if mm.fresh != 0 || len(m.requests) != 0 || len(mm.replays) != 1 || !sameMMORequest(mm.replays[0], q) || g.commands.retry == nil {
		t.Fatal("receipt-only provenance lost", mm.fresh, len(m.requests), len(mm.replays))
	}
	if got := g.tracker.pending(owner); got == nil || got.intent == nil || !sameMMORequest(got.intent.Request(), q) {
		t.Fatal("dropped retained provenance")
	}
}
