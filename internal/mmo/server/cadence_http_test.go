package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
)

// Fake storage wraps the existing test owner/replay/CAS transaction, adding
// a recovery gate and deadline only after its callback successfully commits.
// Real PostgreSQL cadence storage tests are independent.
type toolWireRepo struct {
	*farmWireRepo
	deadlineMu sync.Mutex
	deadline   map[string]time.Time
}

func (f *toolWireRepo) ApplyWithCooldown(ctx context.Context, owner, farm, req string, rev int64, hash [32]byte, policy storage.CooldownPolicy, mutate storage.Mutator) (storage.Receipt, error) {
	f.deadlineMu.Lock()
	defer f.deadlineMu.Unlock()
	var nextDeadline time.Time
	rec, err := f.farmWireRepo.Apply(ctx, owner, farm, req, rev, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
		now := policy.Now()
		if now.Before(f.deadline[farm]) {
			return storage.Snapshot{}, nil, &storage.ActionCooldownError{RetryAt: f.deadline[farm]}
		}
		next, b, e := mutate(before)
		if e == nil {
			nextDeadline = policy.Now().Add(policy.Recovery)
		}
		return next, b, e
	})
	if err == nil && !rec.Replayed && !nextDeadline.IsZero() {
		f.deadline[farm] = nextDeadline
	}
	return rec, err
}
func (f *toolWireRepo) NextActionNotBefore(ctx context.Context, owner, farm string) (time.Time, error) {
	f.deadlineMu.Lock()
	defer f.deadlineMu.Unlock()
	if _, err := f.farmWireRepo.GetFarm(ctx, owner, farm); err != nil {
		return time.Time{}, err
	}
	return f.deadline[farm], nil
}

func TestCadenceActualTCPToolRoutesAndLease(t *testing.T) {
	rawRepo := &farmWireRepo{farms: map[string]storage.Snapshot{}, receipts: map[string]farmWireReceipt{}}
	repo := &toolWireRepo{farmWireRepo: rawRepo, deadline: map[string]time.Time{}}
	clock := realtime.NewFakeClock(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
	var h *TownHTTP
	fs, err := farmservice.NewWithCadence(repo, clock, farmservice.CadenceOptions{ImpactGate: func(ctx context.Context, o, f, s string, run func() error) error {
		if h == nil {
			return storage.ErrUnavailable
		}
		return h.impactGate(ctx, o, f, s, run)
	}})
	if err != nil {
		t.Fatal(err)
	}
	p := Principal{"account-a", "session-a", "farmer-a", "farm-a"}
	alt := p
	alt.SessionID = "other-session-a"
	other := Principal{"account-b", "session-b", "farmer-b", "farm-b"}
	for _, a := range []Principal{p, other} {
		s, e := fs.Starter(context.Background(), a.AccountID, a.FarmID)
		if e != nil {
			t.Fatal(e)
		}
		rawRepo.farms[a.FarmID] = s
	}
	token, alternate, otherToken := strings.Repeat("A", 43), strings.Repeat("C", 43), strings.Repeat("B", 43)
	au := &socketAuth{users: map[string]Principal{token: p, alternate: alt, otherToken: other}}
	ln := openTownTestListener(t)
	h, err = NewFarmTownHTTP(context.Background(), NewHandler(au, farmAdapter{fs}), town.NewService(town.RiverNavigator{}))
	if err != nil {
		ln.Close()
		t.Fatal(err)
	}
	h.farmMovement.commands = newTownRate(8192, 100, 100) // only test transport limits independently
	h.startToolWorkers()
	srv := HTTPServer(ln.Addr().String(), h)
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close(); h.Close(); <-done })
	q := &farmWireHarness{h: h, repo: rawRepo, auth: au, p: p, other: other, token: token, alt: alternate, otherToken: otherToken, url: "http://" + ln.Addr().String(), ws: "ws://" + ln.Addr().String()}
	c := q.dial(t, protocol.RouteFarmWS, token, "", 101)
	initial := farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	gen := strconv.FormatUint(initial.Generation, 10)
	var proof string
	callAny := func(path, tok, generation, body string) (int, []byte) {
		t.Helper()
		ctx, stop := context.WithTimeout(context.Background(), 4*time.Second)
		defer stop()
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, q.url+path, strings.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+tok)
		if generation != "" {
			req.Header.Set(protocol.FarmGenerationHeader, generation)
		}
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		proof = resp.Header.Get(protocol.FarmArmRejectedHeader)
		b, e := io.ReadAll(io.LimitReader(resp.Body, protocol.MaxSnapshotBytes))
		if e != nil {
			t.Fatal(e)
		}
		return resp.StatusCode, b
	}
	call := func(path, tok, generation, body string, want int) []byte {
		t.Helper()
		status, b := callAny(path, tok, generation, body)
		if status != want {
			t.Fatalf("%s status=%d want=%d body=%s", path, status, want, b)
		}
		return b
	}
	body := fmt.Sprintf(`{"request_id":%q,"expected_revision":0,"type":"sow","payload":{"row":59,"col":94,"crop_id":0}}`, "00000000-0000-4000-8000-000000000001")
	// Production cadence instance blocks direct tool, no new pose/reward.
	raw := call(protocol.RouteFarmCommands, token, gen, body, 409)
	if !bytes.Contains(raw, []byte(protocol.CodeCadenceRequired)) {
		t.Fatal("direct tool not cadence-gated")
	}
	call(protocol.RouteFarmActionArm, token, "", body, 403)
	if proof != "" {
		t.Fatal("missing lease emitted proof")
	}
	call(protocol.RouteFarmActionArm, token, "01", body, 400)
	if proof != "" {
		t.Fatal("malformed lease emitted proof")
	}
	call(protocol.RouteFarmActionArm, otherToken, gen, body, 403)
	if proof != "" {
		t.Fatal("foreign lease emitted proof")
	}
	var armed, again, scheduled protocol.FarmActionAck
	if err = json.Unmarshal(call(protocol.RouteFarmActionArm, token, gen, body, 200), &armed); err != nil || armed.Type != protocol.FarmActionAckType || armed.Phase != protocol.ActionArmed || armed.Generation != initial.Generation || armed.Revision != 0 || armed.ExpiresAt == nil {
		t.Fatal("invalid arm ack", err, armed)
	}
	if err = json.Unmarshal(call(protocol.RouteFarmActionArm, token, gen, body, 200), &again); err != nil || again.ExpiresAt == nil || again.ExpiresAt.After(*armed.ExpiresAt) || again.Phase != protocol.ActionArmed || again.RequestID != armed.RequestID {
		t.Fatal("duplicate arm extended deadline (UTC fixture is frozen while monotonic advances)", err, armed, again)
	}
	if proof != "" {
		t.Fatal("valid ARM emitted rejection proof")
	}
	busy := `{"request_id":"00000000-0000-4000-8000-000000000021","expected_revision":0,"type":"sow","payload":{"row":59,"col":94,"crop_id":0}}`
	call(protocol.RouteFarmActionArm, token, gen, busy, 409)
	busyReq, e := protocol.DecodeToolAction(strings.NewReader(busy))
	if e != nil || proof == "" || proof != protocol.FarmArmRejectionProof(busyReq, initial.Generation, protocol.CodeActionBusy) {
		t.Fatal("missing distinct UUID busy proof")
	}
	changed := strings.Replace(body, `"col":94`, `"col":95`, 1)
	call(protocol.RouteFarmActionArm, token, gen, changed, 409)
	if proof != "" {
		t.Fatal("same UUID conflict emitted proof")
	}
	snap, e := repo.GetFarm(context.Background(), p.AccountID, p.FarmID)
	if e != nil || snap.Revision != 0 {
		t.Fatal("arm committed", e)
	}
	call(protocol.RouteFarmActionStatus, alternate, "", body, 403)
	if err = json.Unmarshal(call(protocol.RouteFarmActionRelease, token, gen, body, 200), &scheduled); err != nil || scheduled.Phase != protocol.ActionScheduled || scheduled.ImpactAt == nil || scheduled.Revision != 0 {
		t.Fatal("invalid release ack", err, scheduled)
	}
	// Worker waits native impact; receipt is separate and recovered by status.
	time.Sleep(400 * time.Millisecond)
	var receipt []byte
	for i := 0; i < 30; i++ {
		status, b := callAny(protocol.RouteFarmActionStatus, token, gen, body)
		if status == http.StatusServiceUnavailable {
			// The account gate may be held by the real impact worker.
			// Retry status with the identical intent, never a new arm.
			time.Sleep(100 * time.Millisecond)
			continue
		}
		if status != http.StatusOK {
			t.Fatalf("status=%d", status)
		}
		var shape map[string]json.RawMessage
		_ = json.Unmarshal(b, &shape)
		if _, ok := shape["result"]; ok {
			receipt = b
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	var response protocol.CommandResponse
	if len(receipt) == 0 || json.Unmarshal(receipt, &response) != nil || response.Revision != 1 {
		t.Fatal("tool never committed")
	}
	if b := call(protocol.RouteFarmActionStatus, alternate, "", body, 200); !bytes.Equal(receipt, b) {
		t.Fatal("alternate owner replay not byte exact")
	}
	if b := call(protocol.RouteFarmActionArm, alternate, gen, body, 200); !bytes.Equal(receipt, b) {
		t.Fatal("arm replay not byte exact")
	}
	snap, e = repo.GetFarm(context.Background(), p.AccountID, p.FarmID)
	if e != nil || snap.Revision != 1 {
		t.Fatal("wrong durable revision", e)
	}
	state, e := domain.Decode(domain.Farm{SchemaVersion: snap.SchemaVersion, LastSimulatedAt: snap.LastSimulatedAt, Data: snap.Data})
	if e != nil || state.BagQty(r.SeedItem(r.CropWheat)) != 11 {
		t.Fatal("wrong durable seed", e)
	}
	next := `{"request_id":"00000000-0000-4000-8000-000000000002","expected_revision":1,"type":"water","payload":{"row":59,"col":94}}`
	var cooldown protocol.ToolCooldownResponse
	if e = json.Unmarshal(call(protocol.RouteFarmActionArm, token, gen, next, 409), &cooldown); e != nil || cooldown.Error.Code != protocol.CodeActionCooldown || cooldown.Error.RetryAt.IsZero() {
		t.Fatal("missing cooldown metadata", e)
	}
	cooldownReq, e := protocol.DecodeToolAction(strings.NewReader(next))
	if e != nil || proof == "" || proof != protocol.FarmArmRejectionProof(cooldownReq, initial.Generation, protocol.CodeActionCooldown) {
		t.Fatal("missing persisted cooldown proof")
	}
	clock.Advance(time.Second)
	time.Sleep(300 * time.Millisecond)
	// A delayed arm may arrive with the same login after WS reconnect. Its
	// old server generation must not be implicitly rebound to the new lease.
	reconnected := q.dial(t, protocol.RouteFarmWS, token, "", 101)
	reopened := farmReadPose(t, reconnected, func(farmservice.FarmPose) bool { return true })
	if reopened.Generation == initial.Generation {
		t.Fatal("lease generation reused")
	}
	farmWaitClosed(t, c)
	call(protocol.RouteFarmActionArm, token, gen, next, 403)
	if replay := call(protocol.RouteFarmActionStatus, token, gen, body, 200); !bytes.Equal(receipt, replay) {
		t.Fatal("old generation lost receipt")
	}
	gen = strconv.FormatUint(reopened.Generation, 10)
	c = reconnected
	// Cancel a request never yet seen by the server. Status alone cannot
	// protect against a delayed ARM. Exact live cancel must be remembered.
	late := `{"request_id":"00000000-0000-4000-8000-000000000003","expected_revision":1,"type":"water","payload":{"row":59,"col":94}}`
	assertPhase := func(path, generation, body string, phase protocol.ActionPhase, wantGeneration uint64) {
		t.Helper()
		var ack protocol.FarmActionAck
		if e := json.Unmarshal(call(path, token, generation, body, 200), &ack); e != nil || ack.Phase != phase || ack.Generation != wantGeneration {
			t.Fatalf("%s unexpected phase/generation: %+v err=%v", path, ack, e)
		}
	}
	assertPhase(protocol.RouteFarmActionStatus, gen, late, protocol.ActionNotPending, 0)
	assertPhase(protocol.RouteFarmActionCancel, strconv.FormatUint(initial.Generation, 10), late, protocol.ActionNotPending, 0)
	assertPhase(protocol.RouteFarmActionStatus, gen, late, protocol.ActionNotPending, 0)
	assertPhase(protocol.RouteFarmActionCancel, gen, late, protocol.ActionCancelled, reopened.Generation)
	assertPhase(protocol.RouteFarmActionArm, gen, late, protocol.ActionCancelled, reopened.Generation)
	assertPhase(protocol.RouteFarmActionRelease, gen, late, protocol.ActionCancelled, reopened.Generation)
	assertPhase(protocol.RouteFarmActionStatus, gen, late, protocol.ActionCancelled, reopened.Generation)
	if s, err := repo.GetFarm(context.Background(), p.AccountID, p.FarmID); err != nil || s.Revision != 1 || !bytes.Equal(s.Data, snap.Data) {
		t.Fatal("late cancelled intent changed durable snapshot", err)
	}
	var a2 protocol.FarmActionAck
	if e = json.Unmarshal(call(protocol.RouteFarmActionArm, token, gen, next, 200), &a2); e != nil || a2.Phase != protocol.ActionArmed {
		t.Fatal("second arm failed", e, a2)
	}
	call(protocol.RouteLogout, token, "", "", 204)
	farmWaitClosed(t, c)
	call(protocol.RouteFarmActionRelease, token, gen, next, 401)
	snap, e = repo.GetFarm(context.Background(), p.AccountID, p.FarmID)
	if e != nil || snap.Revision != 1 {
		t.Fatal("logout committed pending", e)
	}
	if b := call(protocol.RouteFarmActionStatus, alternate, "", body, 200); !bytes.Equal(receipt, b) {
		t.Fatal("receipt lost after logout")
	}
}

func TestActionLeaseExhaustedWireMapping(t *testing.T) {
	w := httptest.NewRecorder()
	writeBackendError(w, mapFarmError(farmservice.ErrActionLeaseExhausted))
	var envelope protocol.ErrorResponse
	if w.Code != http.StatusConflict || json.Unmarshal(w.Body.Bytes(), &envelope) != nil || envelope.Error.Code != protocol.CodeActionLeaseExhausted || bytes.Contains(w.Body.Bytes(), []byte("retry_at")) {
		t.Fatalf("wrong lease exhausted response: status=%d body=%s", w.Code, w.Body.Bytes())
	}
}
