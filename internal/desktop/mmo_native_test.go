//go:build !js

package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
)

func mmoTestSnapshot(t *testing.T) client.Farm {
	t.Helper()
	s := r.New()
	now := time.Date(2026, 12, 27, 4, 0, 0, 0, time.UTC)
	a, err := s.StageRealtimeMigration(now, realtime.Vietnam, r.DefaultRealtimeProductionRules())
	if err != nil {
		t.Fatal(err)
	}
	b, err := a.StageLivestockMigration()
	if err != nil {
		t.Fatal(err)
	}
	c, err := b.StageUnitEconomyMigration()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	return client.Farm{FarmID: "qa", SchemaVersion: 12, Revision: 1, ServerTime: now, LastSimulatedAt: now, Snapshot: raw}
}
func TestMMOSnapshotValidationReadOnly(t *testing.T) {
	f := mmoTestSnapshot(t)
	original := append([]byte(nil), f.Snapshot...)
	got, e := decodeMMOFarm(f)
	if e != nil {
		t.Fatal(e)
	}
	if got.Version != 12 || !got.UnitEconomyActive() {
		t.Fatal("wrong version")
	}
	if string(original) != string(f.Snapshot) {
		t.Fatal("snapshot was mutated")
	}
	for _, mutation := range []func(*client.Farm){
		func(f *client.Farm) { f.SchemaVersion = 11 },
		func(f *client.Farm) { f.Snapshot = json.RawMessage(`{"Version":12}`) },
		func(f *client.Farm) { f.Snapshot = json.RawMessage(`{"Version":11}`) },
		func(f *client.Farm) { f.Snapshot = json.RawMessage(`null`) },
	} {
		bad := f
		mutation(&bad)
		if _, e = decodeMMOFarm(bad); e == nil {
			t.Fatal("accepted invalid farm")
		}
	}
}
func TestMMOTextPolicy(t *testing.T) {
	for _, name := range []string{"_pink", "pink_", "pink.dot", "ab", "Đung"} {
		if validMMOUsername(name) {
			t.Fatal("invalid username accepted", name)
		}
	}
	if !validMMOUsername("Pink_qa") {
		t.Fatal("valid username rejected")
	}
	if s := appendMMOText("", []rune("Pink_qa .' Đ"), 32, false); s != "pink_qa" {
		t.Fatalf("username %q", s)
	}
	if s := appendMMOText("", []rune(strings.Repeat("X", 40)), 32, false); len(s) != 32 {
		t.Fatal("username length")
	}
	if s := appendMMOText("", []rune("  mật khẩu  "), 128, true); s != "  mật khẩu  " {
		t.Fatalf("password spaces changed %q", s)
	}
	if s := appendMMOText("", []rune(strings.Repeat("😊", 40)), 128, true); len(s) != 128 {
		t.Fatal("byte limit", len(s))
	}
	if s := backMMOText("abc😊"); s != "abc" {
		t.Fatal(s)
	}
}
func TestMMOAsyncCancelAndNoDuplicate(t *testing.T) {
	g := &mmoShell{
		mmoLoginForm: mmoLoginForm{password: "discard"},
	}
	started := make(chan struct{})
	finished := make(chan struct{})
	g.start(func(ctx context.Context) mmoResult {
		defer close(finished)
		close(started)
		<-ctx.Done()
		return mmoSnapshotResult{err: ctx.Err()}
	})
	<-started
	p := g.pending
	g.start(func(ctx context.Context) mmoResult { panic("duplicate submit") })
	if g.pending != p {
		t.Fatal("replaced pending request")
	}
	g.cancel()
	if g.pending != nil || g.password != "" {
		t.Fatal("cancel retained UI credential")
	}
	select {
	case <-finished: // cancel owns the result-channel drain; test worker completion separately.
	case <-time.After(time.Second):
		t.Fatal("cancel did not stop worker")
	}
	// A stale completion from an abandoned request cannot regain a session.
	g.poll()
	if g.auth.AccessToken != "" || g.preview != nil {
		t.Fatal("stale response adopted")
	}
}
func TestMMOErrorCopyDoesNotLeak(t *testing.T) {
	for _, err := range []error{errors.New("secret_ABC"), &client.Error{Status: 403, Code: "FORBIDDEN"}, client.ErrTransport, client.ErrIdentity} {
		if strings.Contains(mmoNotice(err), "secret_ABC") {
			t.Fatal("secret reached UI")
		}
	}
}

func TestMMORejectStaleRevisionAndClearSession(t *testing.T) {
	g := &mmoShell{
		mmoSession:   mmoSession{auth: client.Auth{AccessToken: "old", FarmID: "qa"}},
		mmoWorldView: mmoWorldView{cachedPreview: &riverGame{}, lastRevision: 7, hasRevision: true},
	}
	p := &mmoPending{cancel: func() {}, done: make(chan mmoResult, 1)}
	g.pending = p
	p.done <- mmoSnapshotResult{auth: g.auth, loaded: client.Loaded{Farm: client.Farm{FarmID: "qa", Revision: 6}}}
	g.poll()
	if g.preview != nil || g.notice == "" || g.lastRevision != 7 || g.auth.AccessToken == "" {
		t.Fatal("stale revision accepted or session discarded")
	}
	g.resetSession()
	if g.auth.AccessToken != "" || g.cachedPreview != nil || g.preview != nil || g.hasRevision || g.lastRevision != 0 {
		t.Fatal("session data retained")
	}
}
func TestMMOLogoutOnlyHitBox(t *testing.T) {
	g := &mmoShell{}
	if b := g.logoutActionBox(); b != mmoLogoutErrorBox || b.contains(526, 404) {
		t.Fatal("invalid recovery/logout hit target")
	}
	g.preview = &riverGame{}
	if b := g.logoutActionBox(); b != mmoLogoutBox || b.contains(830, 642) {
		t.Fatal("former sync hit target retained")
	}
}

func TestMMOSnapshotCursorEnvelope(t *testing.T) {
	f := mmoTestSnapshot(t)
	for _, mutate := range []func(*client.Farm){
		func(x *client.Farm) { x.LastSimulatedAt = x.LastSimulatedAt.Add(time.Second) },
		func(x *client.Farm) { x.LastSimulatedAt = x.LastSimulatedAt.Add(-time.Second) },
		func(x *client.Farm) { x.ServerTime = x.LastSimulatedAt.Add(-time.Second) },
		func(x *client.Farm) { x.LastSimulatedAt = time.Time{} },
	} {
		bad := f
		mutate(&bad)
		if _, err := decodeMMOFarm(bad); err == nil {
			t.Fatal("mismatched cursor accepted")
		}
	}
	f.ServerTime = f.LastSimulatedAt.Add(time.Second)
	if _, err := decodeMMOFarm(f); err != nil {
		t.Fatal("valid observed clock", err)
	}
}
