package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
)

// Real loopback command and socket admission. A command already admitted
// to the private farm transaction must complete before durable logout, or
// logout rejects busy without calling the auth revoke at all.
func TestLogoutGateBeforeDurableRevokeWithBlockedCommand(t *testing.T) {
	q := farmWireStart(t, false)
	c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	pose := farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	body := modeCommand(31, pose.Revision, "sow", `{"row":59,"col":94,"crop_id":0}`)
	release, entered := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	q.repo.mu.Lock()
	q.repo.blockApply, q.repo.blockEntered = release, entered
	q.repo.mu.Unlock()
	type reply struct {
		status int
		raw    []byte
		err    error
	}
	done := make(chan reply, 1)
	go func() {
		ctx, stop := context.WithTimeout(context.Background(), 8*time.Second)
		defer stop()
		req, e := http.NewRequestWithContext(ctx, "POST", q.url+protocol.RouteFarmCommands, strings.NewReader(body))
		if e != nil {
			done <- reply{err: e}
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+q.token)
		req.Header.Set(protocol.FarmGenerationHeader, testGeneration(protocol.FarmGenerationHeader, pose.Generation).value)
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			done <- reply{err: e}
			return
		}
		defer res.Body.Close()
		raw, e := io.ReadAll(io.LimitReader(res.Body, 65536))
		done <- reply{res.StatusCode, raw, e}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("command never entered blocked repository")
	}
	// Original bug did durable revoke then waited on gate. Instead this must
	// return immediately with 503, and the exact same token is still valid.
	q.call(t, "POST", protocol.RouteLogout, q.token, "", 503)
	q.call(t, "GET", protocol.RouteMe, q.token, "", 200)
	q.call(t, "GET", protocol.RouteMe, q.alt, "", 200)
	q.call(t, "POST", protocol.RouteLogout, strings.Repeat("D", 43), "", 401)
	select {
	case <-done:
		t.Fatal("command escaped blocked repository")
	default:
	}
	unblock()
	var first []byte
	select {
	case r := <-done:
		if r.err != nil || r.status != 200 {
			t.Fatal("admitted command did not finish", r.status, r.err)
		}
		first = r.raw
	case <-time.After(5 * time.Second):
		t.Fatal("command did not finish after release")
	}
	q.repo.mu.Lock()
	committed := q.repo.commits
	q.repo.mu.Unlock()
	if committed != 1 {
		t.Fatal("expected exactly one command commit")
	}
	q.call(t, "POST", protocol.RouteLogout, q.token, "", 204)
	farmWaitClosed(t, c)
	// The durable revoke precedes response; reused/invalid token cannot
	// issue a new mutation or a duplicate logout. Other session is retained.
	q.call(t, "POST", protocol.RouteLogout, q.token, "", 401)
	q.call(t, "POST", protocol.RouteFarmCommands, q.token, modeCommand(32, 1, "water", `{"row":59,"col":94}`), 401)
	q.call(t, "GET", protocol.RouteMe, q.alt, "", 200)
	if replay := q.call(t, "POST", protocol.RouteFarmCommands, q.alt, body, 200); !bytes.Equal(first, replay) {
		t.Fatal("unrelated session lost immutable receipt")
	}
	q.call(t, "POST", protocol.RouteFarmCommands, q.alt, modeCommand(33, 1, "water", `{"row":59,"col":94}`), 403) // no live lease
	q.repo.mu.Lock()
	after := q.repo.commits
	q.repo.mu.Unlock()
	if after != committed {
		t.Fatal("new command committed after successful revoke")
	}
	// Simulate expiry of a separate valid session; logout must fail closed
	// without touching the still valid alternate session or any farm state.
	q.auth.revoke(q.otherToken)
	q.call(t, "POST", protocol.RouteLogout, q.otherToken, "", 401)
	q.call(t, "GET", protocol.RouteMe, q.alt, "", 200)
}
