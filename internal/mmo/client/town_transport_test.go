package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

const qaTownID = "12345678-1234-4abc-8def-000000000001"

func TestTownStrictWire(t *testing.T) {
	join := protocol.JoinResponse{ChannelID: "town-001", PublicActorID: qaTownID}
	good := `{"type":"snapshot","channel_id":"town-001","sequence":1,"server_tick":0,"peers":[{"public_actor_id":"` + qaTownID + `","display_name":"farmer-a","x":10,"y":20,"facing":"down","motion":"idle","appearance_key":"default"}]}`
	f, e := decodeTownFrame([]byte(good), join, 5, time.Now())
	if e != nil || f.Generation != 5 || f.Self.PublicActorID != qaTownID || f.Self.X != 10 {
		t.Fatal(f, e)
	}
	for _, raw := range []string{
		strings.Replace(good, `"x":10,`, "", 1),
		strings.Replace(good, `"x":10`, `"x":null`, 1),
		strings.Replace(good, `"x":10`, `"x":1e999`, 1),
		strings.Replace(good, `"x":10`, `"x":999999`, 1),
		strings.Replace(good, `"x":10`, `"X":10`, 1),
		strings.Replace(good, `"x":10`, `"x":10,"x":10`, 1),
		strings.Replace(good, `"server_tick":0,`, "", 1),
		strings.Replace(good, "town-001", "town-002", 1),
		strings.Replace(good, qaTownID, "12345678-1234-4abc-8def-000000000002", 1),
		strings.Replace(good, `"facing":"down"`, `"facing":"stop"`, 1),
		strings.Replace(good, `"appearance_key":"default"`, `"appearance_key":"other"`, 1),
		strings.Replace(good, `"motion":"idle"`, `"motion":"run"`, 1),
		strings.Replace(good, `"display_name":"farmer-a"`, `"display_name":"farmer\uD800a"`, 1),
		good + `{}`,
	} {
		if _, e := decodeTownFrame([]byte(raw), join, 5, time.Now()); !errors.Is(e, ErrResponse) {
			t.Fatalf("accepted %s", raw)
		}
	}
}
func TestTownHTTPRequiredFieldsAndIdentity(t *testing.T) {
	ctx := context.Background()
	h := mock(t, func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") != "Bearer "+qaToken(1) || req.URL.RawQuery != "" {
			t.Fatal("bad auth transport")
		}
		switch req.URL.Path {
		case protocol.RouteTownChannels:
			return reply(200, json.RawMessage(`{"channels":[{"id":"town-001","capacity":50,"online":0}]}`)), nil
		case protocol.RouteTownJoin:
			return reply(200, json.RawMessage(`{"channel_id":"town-002","public_actor_id":"`+qaTownID+`"}`)), nil
		case protocol.RouteTownLeave:
			return reply(204, nil), nil
		default:
			t.Fatal("unexpected route")
			return nil, nil
		}
	})
	list, e := h.Channels(ctx, qaToken(1))
	if e != nil || len(list.Channels) != 1 {
		t.Fatal(e, list)
	}
	if _, e = h.Join(ctx, qaToken(1), "town-001"); !errors.Is(e, ErrResponse) {
		t.Fatal("wrong channel not rejected", e)
	}
	// A fixture returning a JSON null body with HTTP204 is intentionally
	// rejected; real server emits an empty body.
	if e = h.Leave(ctx, qaToken(1)); !errors.Is(e, ErrResponse) {
		t.Fatal(e)
	}
	if _, e = h.Channels(ctx, "bad-token"); !errors.Is(e, ErrResponse) {
		t.Fatal(e)
	}
	h.http.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		return reply(200, json.RawMessage(`{"channels":[{"id":"town-001","capacity":50}]}`)), nil
	})
	if _, e = h.Channels(ctx, qaToken(1)); !errors.Is(e, ErrResponse) {
		t.Fatal("missing online accepted", e)
	}
}

func TestTownRedirectsNeverFollowBearer(t *testing.T) {
	var reached atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached.Add(1); w.WriteHeader(500) }))
	defer target.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	api, e := New(origin.URL)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if _, e = api.Channels(ctx, qaToken(1)); e == nil {
		t.Fatal("redirect accepted")
	}
	if _, e = api.DialTown(ctx, qaToken(1), protocol.JoinResponse{ChannelID: "town-001", PublicActorID: qaTownID}); e == nil {
		t.Fatal("WS redirect accepted")
	}
	if reached.Load() != 0 {
		t.Fatal("redirect target reached")
	}
}
