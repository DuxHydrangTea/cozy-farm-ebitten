package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestCommandPayloadNoEconomyFields(t *testing.T) {
	for _, kind := range []protocol.CommandType{protocol.CommandSow, protocol.CommandWater, protocol.CommandHarvest} {
		q, e := NewCommand(12, kind, 4, 8, 0)
		if e != nil {
			t.Fatal(e)
		}
		if len(q.RequestID) != 36 || q.ExpectedRevision != 12 || q.Type != kind {
			t.Fatal("wrong command metadata")
		}
		var m map[string]int
		if json.Unmarshal(q.Payload, &m) != nil || m["row"] != 4 || m["col"] != 8 {
			t.Fatal("wrong position")
		}
		if kind == protocol.CommandSow {
			if n, ok := m["crop_id"]; !ok || n != 0 || len(m) != 3 {
				t.Fatal("sow crop zero must be explicit")
			}
		} else if len(m) != 2 {
			t.Fatal("unexpected extra fields")
		}
	}
	if _, e := NewCommand(1, protocol.CommandSow, -1, 0, 0); e == nil {
		t.Fatal("invalid coordinate")
	}
	if _, e := NewCommand(1, protocol.CommandSow, 0, 0, 255); e == nil {
		t.Fatal("invalid crop")
	}
}
func TestCommandReplayAndReadSeparation(t *testing.T) {
	ctx := context.Background()
	for _, scenario := range []string{"timeout-retry", "accepted-get-fails", "stale", "refresh", "bad-revision", "get-too-old"} {
		t.Run(scenario, func(t *testing.T) {
			a := fixtureAuth()
			b := a
			b.AccessToken = qaToken(7)
			b.RefreshToken = qaToken(8)
			f := fixtureFarm()
			q, e := NewCommand(1, protocol.CommandHarvest, 4, 8, 0)
			if e != nil {
				t.Fatal(e)
			}
			cmdN, readN, refreshN := 0, 0, 0
			var firstBody string
			h := mock(t, func(req *http.Request) (*http.Response, error) {
				switch req.URL.Path {
				case protocol.RouteFarmCommands:
					cmdN++
					raw, _ := io.ReadAll(req.Body)
					if cmdN == 1 {
						firstBody = string(raw)
					} else if firstBody != string(raw) {
						t.Fatal("retry changed UUID, payload or revision")
					}
					var decoded protocol.CommandRequest
					if json.Unmarshal(raw, &decoded) != nil || decoded.RequestID != q.RequestID {
						t.Fatal("wrong body")
					}
					if scenario == "timeout-retry" && cmdN == 1 {
						return nil, errors.New("lost response")
					}
					if scenario == "refresh" && cmdN == 1 {
						return reply(401, nil), nil
					}
					if scenario == "stale" {
						return reply(409, map[string]any{"error": map[string]string{"code": "STALE_REVISION", "message": "stale"}}), nil
					}
					rev := int64(2)
					if scenario == "bad-revision" {
						rev = 9
					}
					return reply(200, protocol.CommandResponse{Revision: rev, ServerTime: time.Now().UTC(), Result: json.RawMessage(`{"affected":1,"item_id":32,"quantity":100}`)}), nil
				case protocol.RouteRefresh:
					refreshN++
					return reply(200, b), nil
				case protocol.RouteMe:
					return reply(200, Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: "default"}), nil
				case protocol.RouteFarm:
					readN++
					if scenario == "accepted-get-fails" {
						return reply(503, nil), nil
					}
					f.Revision = 2
					if scenario == "get-too-old" {
						f.Revision = 1
					}
					return reply(200, f), nil
				default:
					t.Fatal("unexpected route")
					return nil, nil
				}
			})
			o := ExecuteCommand(ctx, h, a, q)
			switch scenario {
			case "timeout-retry":
				if !o.RetrySame || o.Receipt != nil || readN != 0 {
					t.Fatalf("bad uncertainty %+v", o)
				}
				o = ExecuteCommand(ctx, h, o.Auth, q)
				if o.Receipt == nil || o.ReadErr != nil || o.RetrySame || cmdN != 2 || readN != 1 {
					t.Fatal("retry failed")
				}
			case "accepted-get-fails":
				if o.Receipt == nil || o.ReadErr == nil || o.RetrySame || cmdN != 1 {
					t.Fatal("acknowledged post must not retry")
				}
			case "stale":
				if o.Receipt != nil || o.CommandErr == nil || o.RetrySame || o.Loaded.Farm.Revision != 2 || cmdN != 1 {
					t.Fatal("stale must read without retry")
				}
			case "refresh":
				if o.Receipt == nil || cmdN != 2 || refreshN != 1 || o.Auth != b || readN != 1 {
					t.Fatal("refresh command retry incorrect")
				}
			case "bad-revision":
				if o.Receipt != nil || !o.RetrySame || readN != 0 {
					t.Fatal("bad receipt accepted")
				}
			case "get-too-old":
				if o.Receipt == nil || o.ReadErr == nil || o.RetrySame || o.Loaded.Farm.FarmID != "" {
					t.Fatal("stale GET after commit accepted")
				}
			}
		})
	}
}

func TestStrictTerminalCommandReceipts(t *testing.T) {
	for _, tc := range []struct {
		name   string
		kind   protocol.CommandType
		result string
		ok     bool
	}{
		{"sow", protocol.CommandSow, `{"affected":1}`, true},
		{"water", protocol.CommandWater, `{"affected":1}`, true},
		{"harvest", protocol.CommandHarvest, `{"affected":1,"item_id":32,"quantity":100}`, true},
		{"harvest tomato", protocol.CommandHarvest, `{"affected":1,"item_id":33,"quantity":50}`, true},
		{"empty", protocol.CommandSow, `{}`, false},
		{"pending", protocol.CommandWater, `{"pending":true}`, false},
		{"wrong case", protocol.CommandSow, `{"Affected":1}`, false},
		{"duplicate", protocol.CommandWater, `{"affected":1,"affected":1}`, false},
		{"zero", protocol.CommandWater, `{"affected":0}`, false},
		{"multi", protocol.CommandWater, `{"affected":2}`, false},
		{"null", protocol.CommandWater, `{"affected":null}`, false},
		{"unexpected yield", protocol.CommandSow, `{"affected":1,"quantity":100}`, false},
		{"unexpected item", protocol.CommandWater, `{"affected":1,"item_id":null}`, false},
		{"missing item", protocol.CommandHarvest, `{"affected":1,"quantity":100}`, false},
		{"null item", protocol.CommandHarvest, `{"affected":1,"item_id":null,"quantity":100}`, false},
		{"seed not produce", protocol.CommandHarvest, `{"affected":1,"item_id":0,"quantity":100}`, false},
		{"milk not crop", protocol.CommandHarvest, `{"affected":1,"item_id":66,"quantity":20}`, false},
		{"fake quantity", protocol.CommandHarvest, `{"affected":1,"item_id":32,"quantity":999}`, false},
		{"wrong crop yield", protocol.CommandHarvest, `{"affected":1,"item_id":33,"quantity":100}`, false},
		{"duplicate quantity", protocol.CommandHarvest, `{"affected":1,"item_id":32,"quantity":100,"quantity":100}`, false},
		{"unknown", protocol.CommandHarvest, `{"affected":1,"item_id":32,"quantity":100,"pending":true}`, false},
		{"trailing", protocol.CommandWater, `{"affected":1}{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, err := NewCommand(1, tc.kind, 4, 8, 0)
			if err != nil {
				t.Fatal(err)
			}
			a := fixtureAuth()
			receipt := protocol.CommandResponse{Revision: 2, ServerTime: time.Now().UTC(), Result: json.RawMessage(tc.result)}
			h := mock(t, func(req *http.Request) (*http.Response, error) {
				return reply(200, receipt), nil
			})
			_, err = h.Command(context.Background(), a.AccessToken, q)
			if (err == nil) != tc.ok {
				t.Fatalf("HTTP accepted=%v want %v", err == nil, tc.ok)
			}
			if (validateCommandReceipt(q, receipt) == nil) != tc.ok {
				t.Fatal("shared validation disagreed")
			}
		})
	}
}

type commandAdapter struct {
	API
	receipt protocol.CommandResponse
	err     error
}

func (a commandAdapter) Command(context.Context, string, protocol.CommandRequest) (protocol.CommandResponse, error) {
	return a.receipt, a.err
}

func TestCommandAPIAdapterCannotForgeReceipt(t *testing.T) {
	a := fixtureAuth()
	q, _ := NewCommand(1, protocol.CommandHarvest, 4, 8, 0)
	for _, body := range []string{`{}`, `{"pending":true}`, `{"affected":1,"item_id":32,"quantity":0}`, `{"affected":1,"item_id":32,"quantity":100,"quantity":100}`} {
		api := commandAdapter{receipt: protocol.CommandResponse{Revision: 2, ServerTime: time.Now().UTC(), Result: json.RawMessage(body)}}
		o := ExecuteCommand(context.Background(), api, a, q)
		if !o.RetrySame || o.Receipt != nil || !errors.Is(o.CommandErr, ErrResponse) {
			t.Fatal("invalid adapter receipt accepted")
		}
	}
}

func TestUnknown4xxResyncStillRetainsIntent(t *testing.T) {
	a := fixtureAuth()
	q, _ := NewCommand(1, protocol.CommandHarvest, 4, 8, 0)
	for _, tc := range []struct {
		status int
		code   string
	}{
		{400, "HTTP_ERROR"}, {400, "UNKNOWN"}, {409, "INVALID_ACTION"}, {422, "INVALID_ACTION"}, {403, "HTTP_ERROR"},
	} {
		f := fixtureFarm()
		f.Revision = 2
		reads := 0
		h := mock(t, func(req *http.Request) (*http.Response, error) {
			switch req.URL.Path {
			case protocol.RouteMe:
				return reply(200, Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: "default"}), nil
			case protocol.RouteFarm:
				reads++
				return reply(200, f), nil
			default:
				t.Fatal("unexpected route")
				return nil, nil
			}
		})
		api := commandAdapter{API: h, err: &Error{Status: tc.status, Code: tc.code}}
		o := ExecuteCommand(context.Background(), api, a, q)
		if !o.RetrySame || o.Receipt != nil || o.ReadErr != nil || reads != 1 || o.Loaded.Farm.Revision != 2 {
			t.Fatalf("unknown 4xx not reconciled %+v", tc)
		}
	}
}
