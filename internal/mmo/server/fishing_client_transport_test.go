package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/farmservice"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/coder/websocket"
)

// Actual loopback HTTP + WS, existing isolated fake-account repository and
// native fishing domain. No player save, remote host, or GUI/Pg claim.
func TestFishingClientAdapterRealLoopback(t *testing.T) {
	q, _ := newFishingWire(t, false)
	api, e := client.New(q.url)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	farmReadPose(t, c, func(farmservice.FarmPose) bool { return true })
	farmSend(t, c, `{"type":"move","seq":1,"direction":"up"}`)
	farmReadPose(t, c, func(v farmservice.FarmPose) bool { return v.AckSeq >= 1 && v.Facing == protocol.DirectionUp })
	farmSend(t, c, `{"type":"move","seq":2,"direction":"stop"}`)
	pose := farmReadPose(t, c, func(v farmservice.FarmPose) bool {
		return v.AckSeq >= 2 && !v.Moving && v.Facing == protocol.DirectionUp
	})
	lease := client.FishingLease{FarmGeneration: pose.Generation}
	// Test driver may manually retry the exact request after explicit busy
	// 503. The transport itself never retries or substitutes another UUID.
	retry := func(run func() error) {
		t.Helper()
		until := time.Now().Add(time.Second)
		for {
			err := run()
			if err == nil {
				return
			}
			var apiErr *client.Error
			if !errors.As(err, &apiErr) || apiErr.Status != 503 || time.Now().After(until) {
				t.Fatal(err)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	start := protocol.FishingStartRequest{RequestID: fishingRID(341), ExpectedRevision: 0, Mode: "easy"}
	var first client.FishingStartResult
	retry(func() error { var err error; first, err = api.FishingStart(ctx, q.token, lease, start); return err })
	if first.Handle == nil || first.Receipt.Revision != 1 {
		t.Fatal(first)
	}
	var recovered client.FishingStartResult
	retry(func() error {
		var err error
		recovered, err = api.FishingStart(ctx, q.token, client.FishingLease{}, start)
		return err
	})
	if recovered.Handle != nil || !bytes.Equal(first.Receipt.Raw, recovered.Receipt.Raw) {
		t.Fatal("receipt-only recovery", recovered)
	}
	input := func(seq uint64, down bool) {
		retry(func() error {
			ok, err := api.FishingInput(ctx, q.token, lease, protocol.FishingInputRequest{StartRequestID: first.Handle.StartRequestID, Generation: first.Handle.Generation, Seq: seq, Down: down})
			if err == nil && !ok {
				t.Fatal("fresh input rejected")
			}
			return err
		})
	}
	input(1, false)
	var prior *protocol.FishingView
	var status client.FishingStatusResult
	pressed := false
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		retry(func() error {
			var err error
			status, err = api.FishingStatus(ctx, q.token, lease, *first.Handle, 0, "easy", prior)
			return err
		})
		if status.Phase == "landed" {
			break
		}
		if status.Catch != nil || status.Receipt != nil || status.View == nil {
			t.Fatal("precommit catch", status)
		}
		prior = status.View
		if !pressed && prior.Phase == uint8(r.FishingBite) {
			input(2, true)
			pressed = true
		}
		time.Sleep(200 * time.Millisecond)
	}
	if status.Catch == nil || status.Receipt == nil || status.Receipt.Revision != 2 {
		t.Fatal("missing landing", status)
	}
	var before client.Farm
	retry(func() error { var err error; before, err = api.Farm(ctx, q.token); return err })
	if before.FarmID != q.p.FarmID || before.Revision < status.Receipt.Revision {
		t.Fatal("GET revision")
	}
	state, rev := committedFishState(t, q)
	if rev != 2 || state.Fishing.Progress.Pending == nil || state.Fishing.Progress.Pending.CastID != status.Catch.CastID {
		t.Fatal("missing committed catch")
	}
	item, _ := r.FishingItemForSpecies(status.Catch.Species)
	quantity := state.BagQty(item)
	action := protocol.FishingActionRequest{RequestID: fishingRID(342), ExpectedRevision: 2, Action: "claim", CastID: status.Catch.CastID}
	var claim client.FishingReceipt
	retry(func() error { var err error; claim, err = api.FishingAction(ctx, q.token, lease, action); return err })
	if claim.Revision != 3 || claim.Outcome == nil || claim.Outcome.ItemID != int(item) || claim.Outcome.Quantity != 1 {
		t.Fatal(claim)
	}
	var again client.FishingReceipt
	retry(func() error {
		var err error
		again, err = api.FishingAction(ctx, q.token, client.FishingLease{}, action)
		return err
	})
	if !bytes.Equal(claim.Raw, again.Raw) {
		t.Fatal("claim replay changed")
	}
	state, rev = committedFishState(t, q)
	if rev != 3 || state.BagQty(item) != quantity+1 || state.Fishing.Progress.Pending != nil {
		t.Fatal("claim did not reconcile exactly")
	}
}

// Real server opt-in lease frame is distinct from normal town snapshots.
// This is only a protocol witness, not the separate native Town adapter.
func TestFishingClientTownOptInRealLoopback(t *testing.T) {
	q, _ := newFishingWire(t, true)
	api, e := client.New(q.url)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	f := q.dial(t, protocol.RouteFarmWS, q.token, "", 101)
	farmReadPose(t, f, func(farmservice.FarmPose) bool { return true })
	var joined protocol.JoinResponse
	if e = json.Unmarshal(q.call(t, http.MethodPost, protocol.RouteTownJoin, q.token, `{"channel_id":"town-001"}`, 200), &joined); e != nil {
		t.Fatal(e)
	}
	conn, _, e := websocket.Dial(ctx, q.ws+protocol.RouteTownWS, &websocket.DialOptions{
		HTTPHeader:   http.Header{"Authorization": []string{"Bearer " + q.token}},
		Subprotocols: []string{protocol.FishingTownSubprotocol}, CompressionMode: websocket.CompressionDisabled})
	if e != nil {
		t.Fatal(e)
	}
	defer conn.CloseNow()
	if conn.Subprotocol() != protocol.FishingTownSubprotocol {
		t.Fatal("lease opt-in rejected")
	}
	typ, raw, e := conn.Read(ctx)
	if e != nil || typ != websocket.MessageText {
		t.Fatal(e)
	}
	g, e := client.DecodeFishingTownLeaseFrame(raw)
	if e != nil || g == 0 {
		t.Fatal(g, e)
	}
	// The ordinary snapshot follows; it must not be accepted as a lease.
	typ, raw, e = conn.Read(ctx)
	if e != nil || typ != websocket.MessageText {
		t.Fatal(e)
	}
	if _, e = client.DecodeFishingTownLeaseFrame(raw); !errors.Is(e, client.ErrResponse) {
		t.Fatal("snapshot accepted as lease", e)
	}
	// Existing in-game stance is server verified, not sent in request.
	obs := newTownWireObserver(conn, joined.PublicActorID)
	defer func() { _ = conn.CloseNow(); obs.waitClosed(t) }()
	farmSend(t, conn, `{"type":"move","seq":1,"direction":"up"}`)
	for {
		p := obs.next(t, ctx)
		if p.peer.Facing == protocol.DirectionUp {
			break
		}
	}
	farmSend(t, conn, `{"type":"move","seq":2,"direction":"stop"}`)
	for {
		p := obs.next(t, ctx)
		if p.peer.Facing == protocol.DirectionUp && p.peer.Motion == protocol.MotionIdle {
			break
		}
	}
	lease := client.FishingLease{TownGeneration: g}
	intro := protocol.FishingActionRequest{RequestID: fishingRID(351), ExpectedRevision: 0, Action: "introduce", Confirm: true}
	until := time.Now().Add(time.Second)
	for {
		rec, err := api.FishingAction(ctx, q.token, lease, intro)
		if err == nil {
			if rec.Revision != 1 || rec.Outcome == nil || !rec.Outcome.Rod || rec.Outcome.CastID != 0 {
				t.Fatal(rec)
			}
			break
		}
		var ae *client.Error
		if !errors.As(err, &ae) || ae.Status != 503 || time.Now().After(until) {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	state, rev := committedFishState(t, q)
	if rev != 1 || state.Fishing == nil || state.Player != r.FarmTownGate().Center() {
		t.Fatal("private gate or intro")
	}
}
