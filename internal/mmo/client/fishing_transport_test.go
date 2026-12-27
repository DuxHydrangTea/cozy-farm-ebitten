package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

const fishReqID = "12345678-1234-4abc-8def-000000000001"
const fishStamp = `"2026-12-28T01:00:00Z"`
const fishStartReceipt = `{"revision":8,"server_time":` + fishStamp + `,"started":true}`
const fishLandReceipt = `{"revision":9,"server_time":` + fishStamp + `,"landed":true}`
const fishHandle = `{"start_request_id":"` + fishReqID + `","generation":33}`

var fishFarm = FishingLease{FarmGeneration: math.MaxUint64}
var fishTown = FishingLease{TownGeneration: math.MaxUint64}
var fishStart = protocol.FishingStartRequest{RequestID: fishReqID, ExpectedRevision: 7, Mode: "standard"}
var fishHandleRequest = protocol.FishingHandleRequest{StartRequestID: fishReqID, Generation: 33}

func fishResponse(raw string) *http.Response { return reply(200, json.RawMessage(raw)) }
func TestFishingTransportExactWireAndRecovery(t *testing.T) {
	var requests atomic.Int32
	var recovery atomic.Bool
	api := mock(t, func(req *http.Request) (*http.Response, error) {
		requests.Add(1)
		raw, _ := io.ReadAll(req.Body)
		if req.Method != "POST" || req.URL.RawQuery != "" || req.Header.Get("Authorization") != "Bearer "+qaToken(1) || req.Header.Get("Content-Type") != "application/json" || req.GetBody != nil {
			t.Fatal("wire policy")
		}
		if recovery.Load() {
			if req.Header.Get(protocol.FarmGenerationHeader) != "" || req.Header.Get(protocol.TownGenerationHeader) != "" {
				t.Fatal("recovery lease")
			}
		} else if req.Header.Get(protocol.FarmGenerationHeader) != "18446744073709551615" || req.Header.Get(protocol.TownGenerationHeader) != "" {
			t.Fatal("wire generation")
		}
		switch req.URL.Path {
		case protocol.RouteFishingStart:
			if string(raw) != `{"request_id":"`+fishReqID+`","expected_revision":7,"mode":"standard"}` {
				t.Fatal(string(raw))
			}
			if recovery.Load() {
				return fishResponse(`{"receipt":` + fishStartReceipt + `}`), nil
			}
			return fishResponse(`{"receipt":` + fishStartReceipt + `,"handle":` + fishHandle + `}`), nil
		case protocol.RouteFishingInput:
			if string(raw) != `{"start_request_id":"`+fishReqID+`","generation":33,"seq":1,"down":false}` {
				t.Fatal(string(raw))
			}
			return fishResponse(`{"accepted":false}`), nil
		case protocol.RouteFishingStatus:
			if string(raw) != fishHandle {
				t.Fatal(string(raw))
			}
			return fishResponse(`{"phase":"landed","catch":{"cast_id":17,"spot":"lake-pier","species":"common","quantity":1},"receipt":` + fishLandReceipt + `}`), nil
		case protocol.RouteFishingAction:
			if string(raw) != `{"request_id":"`+fishReqID+`","expected_revision":9,"action":"claim","cast_id":17,"confirm":false}` {
				t.Fatal(string(raw))
			}
			return fishResponse(fmt.Sprintf(`{"revision":10,"server_time":%s,"outcome":{"rod":true,"cast_id":17,"item_id":%d,"quantity":1}}`, fishStamp, r.CommonFishItem)), nil
		case protocol.RouteFishingClose:
			if string(raw) != fishHandle {
				t.Fatal(string(raw))
			}
			return fishResponse(`{"phase":"closed"}`), nil
		default:
			t.Fatal(req.URL.Path)
			return nil, nil
		}
	})
	ctx := context.Background()
	s, e := api.FishingStart(ctx, qaToken(1), fishFarm, fishStart)
	if e != nil || s.Handle == nil || *s.Handle != fishHandleRequest || s.Receipt.Revision != 8 || string(s.Receipt.Raw) != fishStartReceipt {
		t.Fatal(s, e)
	}
	p, e := api.FishingInput(ctx, qaToken(1), fishFarm, protocol.FishingInputRequest{StartRequestID: fishReqID, Generation: 33, Seq: 1})
	if e != nil || p {
		t.Fatal(p, e)
	}
	status, e := api.FishingStatus(ctx, qaToken(1), fishFarm, fishHandleRequest, 7, "standard", nil)
	if e != nil || status.Catch == nil || status.Catch.CastID != 17 || status.Receipt.Revision != 9 || string(status.Receipt.Raw) != fishLandReceipt {
		t.Fatal(status, e)
	}
	if e = api.FishingClose(ctx, qaToken(1), fishFarm, fishHandleRequest); e != nil {
		t.Fatal(e)
	}
	req := protocol.FishingActionRequest{RequestID: fishReqID, ExpectedRevision: 9, Action: "claim", CastID: 17}
	got, e := api.FishingAction(ctx, qaToken(1), fishFarm, req)
	if e != nil || got.Outcome == nil || got.Outcome.ItemID != int(r.CommonFishItem) || got.Outcome.Quantity != 1 {
		t.Fatal(got, e)
	}
	recovery.Store(true)
	recovered, e := api.FishingStart(ctx, qaToken(1), FishingLease{}, fishStart)
	if e != nil || recovered.Handle != nil || string(recovered.Receipt.Raw) != fishStartReceipt {
		t.Fatal(recovered, e)
	}
	if requests.Load() != 6 {
		t.Fatal(requests.Load())
	}
}
func TestFishingTransportRejectsInvalidBeforeNetwork(t *testing.T) {
	api := mock(t, func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid request reached transport")
		return nil, nil
	})
	ctx := context.Background()
	for _, v := range []protocol.FishingStartRequest{
		{RequestID: strings.ToUpper(fishReqID), ExpectedRevision: 7, Mode: "easy"},
		{RequestID: fishReqID, ExpectedRevision: math.MaxInt64 - 2, Mode: "easy"},
		{RequestID: fishReqID, ExpectedRevision: -1, Mode: "easy"},
		{RequestID: fishReqID, ExpectedRevision: 7, Mode: "assist"},
	} {
		if _, e := api.FishingStart(ctx, qaToken(1), fishFarm, v); !errors.Is(e, ErrResponse) {
			t.Fatal(v, e)
		}
	}
	if _, e := api.FishingStart(ctx, "bad-token", fishFarm, fishStart); !errors.Is(e, ErrResponse) {
		t.Fatal(e)
	}
	if _, e := api.FishingStart(ctx, qaToken(1), FishingLease{1, 1}, fishStart); !errors.Is(e, ErrResponse) {
		t.Fatal(e)
	}
	for _, seq := range []uint64{0, math.MaxUint64} {
		if _, e := api.FishingInput(ctx, qaToken(1), fishFarm, protocol.FishingInputRequest{StartRequestID: fishReqID, Generation: 33, Seq: seq}); !errors.Is(e, ErrResponse) {
			t.Fatal(e)
		}
	}
	if _, e := api.FishingStatus(ctx, qaToken(1), FishingLease{}, fishHandleRequest, 7, "standard", nil); !errors.Is(e, ErrResponse) {
		t.Fatal(e)
	}
	if e := api.FishingClose(ctx, qaToken(1), FishingLease{}, fishHandleRequest); !errors.Is(e, ErrResponse) {
		t.Fatal(e)
	}
	if _, e := api.FishingAction(ctx, qaToken(1), fishFarm, protocol.FishingActionRequest{RequestID: fishReqID, ExpectedRevision: 7, Action: "introduce", Confirm: true}); !errors.Is(e, ErrResponse) {
		t.Fatal(e)
	}
}
func TestFishingStrictEnvelopes(t *testing.T) {
	valid := `{"receipt":` + fishStartReceipt + `,"handle":` + fishHandle + `}`
	for _, bad := range []string{
		strings.Replace(valid, `"started":true`, `"started":false`, 1),
		strings.Replace(valid, `"started":true`, `"started":true,"landed":false`, 1),
		strings.Replace(valid, `"revision":8`, `"revision":9`, 1),
		strings.Replace(valid, `"generation":33`, `"generation":0`, 1),
		strings.Replace(valid, `"generation":33`, `"Generation":33`, 1),
		strings.Replace(valid, `"generation":33`, `"generation":33,"generation":33`, 1),
		strings.Replace(valid, fishReqID, "12345678-1234-4abc-8def-000000000002", 1),
		`{"receipt":` + fishStartReceipt + `,"handle":null}`,
		valid + `{}`,
	} {
		if _, e := decodeFishingStart([]byte(bad), fishStart, fishFarm); !errors.Is(e, ErrResponse) {
			t.Fatalf("accepted %s", bad)
		}
	}
	if _, e := decodeFishingStart([]byte(valid), fishStart, FishingLease{}); !errors.Is(e, ErrResponse) {
		t.Fatal("zero lease handle", e)
	}
	req := protocol.FishingActionRequest{RequestID: fishReqID, ExpectedRevision: 9, Action: "claim", CastID: 17}
	good := fmt.Sprintf(`{"revision":10,"server_time":%s,"outcome":{"rod":true,"cast_id":17,"item_id":%d,"quantity":1}}`, fishStamp, r.CommonFishItem)
	if _, e := decodeFishingAction([]byte(good), req); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{
		strings.Replace(good, `"rod":true`, `"rod":false`, 1),
		strings.Replace(good, `"cast_id":17`, `"cast_id":18`, 1),
		strings.Replace(good, `"quantity":1`, `"quantity":2`, 1),
		strings.Replace(good, `"quantity":1`, `"quantity":1,"released":false`, 1),
		strings.Replace(good, `"quantity":1`, `"quantity":null`, 1),
		strings.Replace(good, `"item_id":`+fmt.Sprint(r.CommonFishItem), `"item_id":0`, 1),
		strings.Replace(good, `"revision":10`, `"revision":10,"revision":10`, 1),
		strings.Replace(good, `"rod":true,`, "", 1),
	} {
		if _, e := decodeFishingAction([]byte(bad), req); !errors.Is(e, ErrResponse) {
			t.Fatalf("accepted %s", bad)
		}
	}
}
func TestFishingStatusStrictAndStale(t *testing.T) {
	active := `{"phase":"active","view":{"phase":3,"spot":"river-bridge","tick":150,"deadline":210,"reel_round":1,"reel_hits":0,"reel_target_start":150,"reel_target_end":180}}`
	got, e := decodeFishingStatus([]byte(active), fishFarm, 7, "standard", nil)
	if e != nil || got.View == nil || got.Catch != nil {
		t.Fatal(got, e)
	}
	for _, bad := range []string{
		strings.Replace(active, `"phase":3`, `"phase":4`, 1),
		strings.Replace(active, `"tick":150`, `"tick":149`, 1),
		strings.Replace(active, `"tick":150`, `"tick":210`, 1),
		strings.Replace(active, `"deadline":210`, `"deadline":211`, 1),
		strings.Replace(active, `"reel_hits":0`, `"reel_hits":2`, 1),
		strings.Replace(active, `"reel_hits":0`, `"reel_hits":0,"species":"rare"`, 1),
		strings.Replace(active, `"reel_target_end":180`, `"reel_target_end":null`, 1),
		strings.Replace(active, `"spot":"river-bridge"`, `"spot":"town-pond"`, 1),
		active[:len(active)-1] + `,"receipt":` + fishLandReceipt + `}`,
	} {
		if _, e := decodeFishingStatus([]byte(bad), fishFarm, 7, "standard", got.View); !errors.Is(e, ErrResponse) {
			t.Fatalf("accepted %s", bad)
		}
	}
	if _, e := decodeFishingStatus([]byte(active), fishFarm, 7, "easy", nil); !errors.Is(e, ErrResponse) {
		t.Fatal("easy reel", e)
	}
	landed := `{"phase":"landed","catch":{"cast_id":17,"spot":"river-bridge","species":"river","quantity":1},"receipt":` + fishLandReceipt + `}`
	if s, e := decodeFishingStatus([]byte(landed), fishFarm, 7, "standard", got.View); e != nil || s.Catch == nil || s.Receipt.Revision != 9 {
		t.Fatal(s, e)
	}
	for _, bad := range []string{
		strings.Replace(landed, `"revision":9`, `"revision":8`, 1),
		strings.Replace(landed, `"landed":true`, `"landed":false`, 1),
		strings.Replace(landed, `"cast_id":17`, `"cast_id":0`, 1),
		strings.Replace(landed, `"quantity":1`, `"quantity":2`, 1),
		strings.Replace(landed, `"species":"river"`, `"species":"unknown"`, 1),
		strings.Replace(landed, `"spot":"river-bridge"`, `"spot":"lake-pier"`, 1),
		landed[:len(landed)-1] + `,"view":null}`,
	} {
		if _, e := decodeFishingStatus([]byte(bad), fishFarm, 7, "standard", nil); !errors.Is(e, ErrResponse) {
			t.Fatalf("accepted %s", bad)
		}
	}
}
func TestFishingTownLeaseStrictAndRedirect(t *testing.T) {
	if got, e := DecodeFishingTownLeaseFrame([]byte(`{"type":"town_fishing_lease","generation":18446744073709551615}`)); e != nil || got != math.MaxUint64 {
		t.Fatal(got, e)
	}
	for _, bad := range []string{
		`{"type":"town_fishing_lease","generation":0}`,
		`{"type":"town_fishing_lease","generation":18446744073709551616}`,
		`{"type":"town_fishing_lease","generation":1e2}`,
		`{"type":"town_fishing_lease","generation":1,"generation":1}`,
		`{"type":"town_fishing_lease","Generation":1}`,
		`{"type":"town_fishing_lease","generation":null}`,
		`{"type":"snapshot","generation":1}`,
	} {
		if _, e := DecodeFishingTownLeaseFrame([]byte(bad)); !errors.Is(e, ErrResponse) {
			t.Fatalf("accepted %s", bad)
		}
	}
	var reached atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) { reached.Add(1); w.WriteHeader(200) }))
	defer destination.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.Redirect(w, req, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	api, e := New(origin.URL)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = api.FishingStart(context.Background(), qaToken(1), fishTown, fishStart); e == nil || reached.Load() != 0 {
		t.Fatal(e, reached.Load())
	}
}
func TestFishingResponseLimitsAndBusy(t *testing.T) {
	ctx := context.Background()
	h := mock(t, func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat(" ", maxFishingResponseBytes+1)))}, nil
	})
	if _, e := h.FishingStart(ctx, qaToken(1), fishFarm, fishStart); !errors.Is(e, ErrResponse) {
		t.Fatal(e)
	}
	h.http.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		return reply(409, json.RawMessage(`{"error":{"code":"ACTION_BUSY","message":"private remote diagnostic"}}`)), nil
	})
	_, e := h.FishingStart(ctx, qaToken(1), fishFarm, fishStart)
	var ae *Error
	if !errors.As(e, &ae) || ae.Code != "ACTION_BUSY" || ae.Status != 409 || strings.Contains(e.Error(), "private") {
		t.Fatal(e)
	}
}

func TestFishingViewNativeTimingBoundsAndSkippedPolls(t *testing.T) {
	wait := func(tick, deadline int64) protocol.FishingView {
		return protocol.FishingView{Phase: uint8(r.FishingWaiting), Spot: r.FishingLakePier, Tick: tick, Deadline: deadline}
	}
	bite := func(tick, deadline int64) protocol.FishingView {
		return protocol.FishingView{Phase: uint8(r.FishingBite), Spot: r.FishingLakePier, Tick: tick, Deadline: deadline}
	}
	reel := func(tick, hook int64, round, hits uint8) protocol.FishingView {
		d := hook + int64(round)*90
		return protocol.FishingView{Phase: uint8(r.FishingReeling), Spot: r.FishingLakePier, Tick: tick, Deadline: d, ReelRound: round, ReelHits: hits, ReelTargetStart: d - 60, ReelTargetEnd: d - 30}
	}
	check := func(name string, v protocol.FishingView, prior *protocol.FishingView, want bool) {
		t.Helper()
		if got := validFishingView(v, fishFarm, "standard", prior); got != want {
			t.Errorf("%s: accepted=%v want=%v v=%+v prior=%+v", name, got, want, v, prior)
		}
	}
	for _, tc := range []struct {
		name string
		v    protocol.FishingView
		want bool
	}{
		{"wait initial min", wait(0, 120), true}, {"wait max", wait(299, 300), true},
		{"wait too short", wait(0, 119), false}, {"wait too long", wait(0, 301), false},
		{"wait expired", wait(120, 120), false},
		{"bite earliest", bite(120, 210), true}, {"bite latest", bite(389, 390), true},
		{"bite too early", bite(119, 210), false}, {"bite bad min", bite(119, 209), false}, {"bite too late", bite(300, 391), false},
		{"reel earliest hook", reel(120, 120, 1, 0), true}, {"reel latest third", reel(658, 389, 3, 1), true},
		{"reel before round starts", reel(209, 120, 2, 0), false}, {"reel hook too early", reel(119, 119, 1, 0), false},
		{"reel hook too late", reel(390, 390, 1, 0), false}, {"reel first hit too early", reel(149, 120, 1, 1), false},
		{"reel first hit target start", reel(150, 120, 1, 1), true}, {"reel previous hit valid", reel(210, 120, 2, 1), true},
	} {
		check(tc.name, tc.v, nil, tc.want)
	}
	w := wait(119, 120)
	check("waiting to bite exact", bite(120, 210), &w, true)
	check("waiting to wrong bite deadline", bite(121, 211), &w, false)
	check("waiting to hook first tick", reel(120, 120, 1, 0), &w, true)
	check("waiting skip all bite and 2 reel rounds", reel(301, 120, 3, 0), &w, true)
	check("waiting hook too late", reel(210, 210, 1, 0), &w, false)
	b := bite(125, 210)
	check("observed bite next tick hook", reel(126, 126, 1, 0), &b, true)
	check("observed bite cannot hook earlier same tick", reel(126, 125, 1, 0), &b, false)
	check("observed bite latest possible hook", reel(209, 209, 1, 0), &b, true)
	check("observed bite expires", reel(210, 210, 1, 0), &b, false)
	a := reel(150, 120, 1, 0)
	check("skip one round exact", reel(210, 120, 2, 0), &a, true)
	check("skip two rounds exact", reel(300, 120, 3, 0), &a, true)
	check("skip wrong round deadline", reel(211, 121, 2, 0), &a, false)
	check("same round hit available", reel(151, 120, 1, 1), &a, true)
	check("valid identical frame", a, &a, true)
	late := reel(180, 120, 1, 0)
	check("late same round cannot add hit", reel(181, 120, 1, 1), &late, false)
	check("next round before target cannot add hit", reel(239, 120, 2, 1), &late, false)
	check("next round target can add hit", reel(240, 120, 2, 1), &late, true)
	if !validFishingView(bite(389, 390), fishFarm, "easy", nil) || validFishingView(reel(120, 120, 1, 0), fishFarm, "easy", nil) {
		t.Fatal("easy timing modes")
	}
}
