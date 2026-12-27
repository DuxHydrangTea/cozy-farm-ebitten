package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

func TestRouteContract(t *testing.T) {
	want := []string{"/api/v1/auth/register", "/api/v1/auth/login", "/api/v1/auth/refresh", "/api/v1/auth/logout", "/api/v1/me", "/api/v1/farm", "/api/v1/farm/commands", "/api/v1/town/channels", "/api/v1/town/join", "/api/v1/town/ws"}
	got := []string{RouteRegister, RouteLogin, RouteRefresh, RouteLogout, RouteMe, RouteFarm, RouteFarmCommands, RouteTownChannels, RouteTownJoin, RouteTownWS}
	for i := range want {
		if want[i] != got[i] {
			t.Fatal(got)
		}
	}
}
func TestAuthStrictJSON(t *testing.T) {
	cases := []struct {
		body string
		code ErrorCode
	}{
		{`{"username":"Dung","password":"pass"}`, ""},
		{`{"username":"Dung","password":"pass"} {}`, CodeInvalidJSON},
		{`{"username":"Dung","password":"pass","admin":true}`, CodeInvalidJSON},
		{`{"Username":"Dung","password":"pass"}`, CodeInvalidJSON},
		{`{"username":"A","user\u006eame":"B","password":"pass"}`, CodeInvalidJSON},
		{`{"username":"Dung","password":null}`, CodeInvalidRequest},
		{`{"username":"Dung"}`, CodeInvalidRequest},
		{`{"username":"Dung","password":""}`, CodeInvalidRequest},
		{`{"username":"Dung","password":3}`, CodeInvalidJSON},
		{`null`, CodeInvalidJSON}, {`[]`, CodeInvalidJSON},
		{`{"username":"Dung","password":"pass"}` + strings.Repeat(" ", MaxAuthBodyBytes), CodeRequestTooLarge},
	}
	for _, c := range cases {
		r, err := DecodeRegister(strings.NewReader(c.body))
		if c.code == "" {
			if err != nil || r.Username != "Dung" || r.Password != "pass" {
				t.Fatalf("%+v %v", r, err)
			}
		} else if ErrorCodeOf(err) != c.code || r != (RegisterRequest{}) {
			t.Fatalf("expected %s got %+v %v", c.code, r, err)
		}
	}
	if _, err := DecodeLogin(bytes.NewReader([]byte{0xff})); ErrorCodeOf(err) != CodeInvalidJSON {
		t.Fatal(err)
	}
	r, err := DecodeRefresh(strings.NewReader(`{"refresh_token":"opaque-value"}`))
	if err != nil || r.RefreshToken != "opaque-value" {
		t.Fatal(r, err)
	}
	if _, err = DecodeRefresh(strings.NewReader(`{"refresh_token":"a","extra":"x"}`)); ErrorCodeOf(err) != CodeInvalidJSON {
		t.Fatal(err)
	}
}
func TestCommandTypeAndBounds(t *testing.T) {
	command := func(typ, payload string) string {
		return fmt.Sprintf(`{"request_id":"r1","expected_revision":0,"type":%q,"payload":%s}`, typ, payload)
	}
	for _, v := range []struct {
		typ, payload string
		code         ErrorCode
	}{
		{"sow", `{"row":0,"col":0,"crop_id":0}`, ""},
		{"sow", `{"row":127,"col":199,"crop_id":27}`, ""},
		{"water", `{"row":0,"col":0}`, ""},
		{"harvest", `{"row":127,"col":199}`, ""},
		{"sow", `{"row":0,"col":0}`, CodeInvalidAction},
		{"sow", `{"row":0,"col":0,"crop_id":28}`, CodeInvalidAction},
		{"sow", `{"row":0,"col":0,"crop_id":-1}`, CodeInvalidAction},
		{"sow", `{"row":0,"col":0,"crop_id":null}`, CodeInvalidAction},
		{"sow", `{"row":0,"col":0,"crop_id":"0"}`, CodeInvalidAction},
		{"water", `{"row":-1,"col":0}`, CodeInvalidAction},
		{"water", `{"row":128,"col":0}`, CodeInvalidAction},
		{"water", `{"row":0,"col":200}`, CodeInvalidAction},
		{"water", `{"col":0}`, CodeInvalidAction},
		{"water", `{"row":0,"col":0,"coins":100}`, CodeInvalidAction},
		{"water", `{"row":0,"row":1,"col":0}`, CodeInvalidJSON},
		{"water", `{"Row":0,"col":0}`, CodeInvalidAction},
		{"water", `{"row":0,"col":0,"junk":"` + strings.Repeat("x", MaxCommandPayloadBytes) + `"}`, CodeRequestTooLarge},
		{"buy", `{}`, CodeInvalidAction},
	} {
		c, err := DecodeCommand(strings.NewReader(command(v.typ, v.payload)))
		if v.code != "" {
			if ErrorCodeOf(err) != v.code {
				t.Fatalf("%s %s: want %s got %v", v.typ, v.payload, v.code, err)
			}
			continue
		}
		if err != nil || c.ExpectedRevision != 0 {
			t.Fatal(c, err)
		}
		p, err := DecodeCommandPayload(c)
		if err != nil {
			t.Fatal(err)
		}
		switch v.typ {
		case "sow":
			if _, ok := p.(SowPayload); !ok {
				t.Fatal(p)
			}
		default:
			if _, ok := p.(TilePayload); !ok {
				t.Fatal(p)
			}
		}
	}
	for _, b := range []string{
		`{"request_id":"r1","type":"water","payload":{"row":0,"col":0}}`,
		`{"request_id":"r1","expected_revision":null,"type":"water","payload":{"row":0,"col":0}}`,
		`{"request_id":"r1","expected_revision":-1,"type":"water","payload":{"row":0,"col":0}}`,
		`{"request_id":"r\u0000","expected_revision":0,"type":"water","payload":{"row":0,"col":0}}`,
	} {
		if _, err := DecodeCommand(strings.NewReader(b)); ErrorCodeOf(err) != CodeInvalidRequest {
			t.Fatalf("%s: %v", b, err)
		}
	}
}
func TestMoveStrictInputOnly(t *testing.T) {
	for _, direction := range []Direction{DirectionUp, DirectionDown, DirectionLeft, DirectionRight, DirectionStop} {
		data := []byte(fmt.Sprintf(`{"type":"move","seq":1,"direction":%q}`, direction))
		m, err := DecodeMove(data)
		if err != nil || m.Direction != direction || m.Seq != 1 {
			t.Fatal(m, err)
		}
	}
	for _, b := range []string{
		`{"type":"move","seq":1,"direction":"up","x":10,"y":2}`,
		`{"type":"move","seq":1,"direction":"up","speed":99}`,
		`{"type":"move","direction":"up"}`,
		`{"type":"move","seq":0,"direction":"up"}`,
		`{"type":"move","seq":9223372036854775808,"direction":"up"}`,
		`{"type":"move","seq":1,"direction":"teleport"}`,
		`{"type":"snapshot","seq":1,"direction":"up"}`,
	} {
		if _, err := DecodeMove([]byte(b)); err == nil {
			t.Fatalf("accepted %s", b)
		}
	}
	if _, err := DecodeMove([]byte(strings.Repeat(" ", MaxMoveMessageBytes+1))); ErrorCodeOf(err) != CodeRequestTooLarge {
		t.Fatal(err)
	}
}
func TestResponseWireFormat(t *testing.T) {
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	f := FarmResponse{FarmID: "farm", SchemaVersion: 12, Revision: 4, ServerTime: now, LastSimulatedAt: now, Snapshot: json.RawMessage(`{"coins":100}`)}
	b, err := json.Marshal(f)
	if err != nil || !bytes.Contains(b, []byte(`"snapshot":{"coins":100}`)) || !bytes.Contains(b, []byte(`"server_time":"2026-12-27T00:00:00Z"`)) {
		t.Fatal(string(b), err)
	}
	resp := CommandResponse{Revision: 5, ServerTime: now, Result: json.RawMessage(`{"yield":100}`)}
	b, err = json.Marshal(resp)
	if err != nil || !bytes.Contains(b, []byte(`"result":{"yield":100}`)) {
		t.Fatal(string(b), err)
	}
	s := TownSnapshot{Type: SnapshotMessageType, ChannelID: "ch", Sequence: 1, ServerTick: 2, Peers: []TownPeer{{PublicActorID: "peer", DisplayName: "Dung", X: 1.5, Y: 2.5, Facing: DirectionDown, Motion: MotionIdle, AppearanceKey: DefaultAppearanceKey}}}
	b, err = json.Marshal(s)
	if err != nil || !bytes.Contains(b, []byte(`"appearance_key":"default"`)) || bytes.Contains(b, []byte(`account_id`)) {
		t.Fatal(string(b), err)
	}
	b, err = json.Marshal(ErrorEnvelope(CodeStaleRevision))
	if err != nil || !bytes.Contains(b, []byte(`"error":{"code":"STALE_REVISION"`)) {
		t.Fatal(string(b), err)
	}
}
func TestDecoderLimitsAndNoPartialAssignment(t *testing.T) {
	var r RegisterRequest
	r.Username = "sentinel"
	err := DecodeJSON(strings.NewReader(`{"username":"changed","password":null}`), MaxAuthBodyBytes, &r)
	if err == nil || r.Username != "sentinel" {
		t.Fatal(r, err)
	}
	body := `{"username":"x","password":"p"}`
	if err = DecodeJSON(strings.NewReader(body), len(body), &r); err != nil {
		t.Fatal(err)
	}
	if err = DecodeJSON(strings.NewReader(body), len(body)-1, &r); ErrorCodeOf(err) != CodeRequestTooLarge {
		t.Fatal(err)
	}
	deep := `{"unknown":` + strings.Repeat("[", maxJSONDepth) + strings.Repeat("]", maxJSONDepth) + `}`
	if err = DecodeJSON(strings.NewReader(deep), MaxAuthBodyBytes, &r); ErrorCodeOf(err) != CodeInvalidJSON {
		t.Fatal(err)
	}
	if err = DecodeJSON(io.MultiReader(strings.NewReader(body), errReader{}), MaxAuthBodyBytes, &r); ErrorCodeOf(err) != CodeInvalidJSON {
		t.Fatal(err)
	}
	if err = DecodeJSON(strings.NewReader(body), MaxAuthBodyBytes, nil); ErrorCodeOf(err) != CodeInvalidRequest {
		t.Fatal(err)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("internal I/O detail") }
