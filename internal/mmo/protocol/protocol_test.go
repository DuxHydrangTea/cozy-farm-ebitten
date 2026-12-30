package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRouteContract(t *testing.T) {
	want := []string{"/api/v1/auth/register", "/api/v1/auth/login", "/api/v1/auth/refresh", "/api/v1/auth/logout", "/api/v1/me", "/api/v1/farm", "/api/v1/farm/commands", "/api/v1/farm/ws", "/api/v1/town/channels", "/api/v1/town/join", "/api/v1/town/leave", "/api/v1/town/ws"}
	got := []string{RouteRegister, RouteLogin, RouteRefresh, RouteLogout, RouteMe, RouteFarm, RouteFarmCommands, RouteFarmWS, RouteTownChannels, RouteTownJoin, RouteTownLeave, RouteTownWS}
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
		return fmt.Sprintf(`{"request_id":"123e4567-e89b-42d3-a456-426614174000","expected_revision":0,"type":%q,"payload":%s}`, typ, payload)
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
		`{"request_id":"123e4567-e89b-42d3-a456-426614174000","type":"water","payload":{"row":0,"col":0}}`,
		`{"request_id":"123e4567-e89b-42d3-a456-426614174000","expected_revision":null,"type":"water","payload":{"row":0,"col":0}}`,
		`{"request_id":"123e4567-e89b-42d3-a456-426614174000","expected_revision":-1,"type":"water","payload":{"row":0,"col":0}}`,
		`{"request_id":"r\u0000","expected_revision":0,"type":"water","payload":{"row":0,"col":0}}`,
	} {
		if _, err := DecodeCommand(strings.NewReader(b)); ErrorCodeOf(err) != CodeInvalidRequest {
			t.Fatalf("%s: %v", b, err)
		}
	}
}
func TestMoveStrictInputOnly(t *testing.T) {
	for _, direction := range []Direction{DirectionUp, DirectionDown, DirectionLeft, DirectionRight, DirectionUpLeft, DirectionUpRight, DirectionDownLeft, DirectionDownRight, DirectionStop} {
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

func TestCommandIDCanonicalUUIDv4(t *testing.T) {
	for _, tc := range []struct {
		id    string
		valid bool
	}{
		{"123e4567-e89b-42d3-a456-426614174000", true},
		{"00000000-0000-4000-8000-000000000000", true},
		{"123e4567-e89b-42d3-b456-426614174000", true},
		{"00000000-0000-0000-0000-000000000000", false},
		{"123e4567-e89b-12d3-a456-426614174000", false},
		{"123e4567-e89b-42d3-c456-426614174000", false},
		{"123E4567-E89B-42D3-A456-426614174000", false},
		{"123e4567e89b42d3a456426614174000", false},
		{"123e4567-e89b-42d3-a456-42661417400g", false},
		{"r1", false}, {"", false}, {"+123e4567-e89b-42d3-a456-426614174000", false},
	} {
		b := fmt.Sprintf(`{"request_id":%q,"expected_revision":0,"type":"water","payload":{"row":0,"col":0}}`, tc.id)
		r, err := DecodeCommand(strings.NewReader(b))
		if tc.valid {
			if err != nil || r.RequestID != tc.id || r.ExpectedRevision != 0 {
				t.Fatalf("%q: %v %+v", tc.id, err, r)
			}
		} else if ErrorCodeOf(err) != CodeInvalidRequest {
			t.Fatalf("%q accepted or wrong code: %v", tc.id, err)
		}
	}
	for _, b := range []string{`{"expected_revision":0,"type":"water","payload":{"row":0,"col":0}}`, `{"request_id":null,"expected_revision":0,"type":"water","payload":{"row":0,"col":0}}`} {
		if _, err := DecodeCommand(strings.NewReader(b)); ErrorCodeOf(err) != CodeInvalidRequest {
			t.Fatal(err)
		}
	}
	if ch, err := DecodeJoin(strings.NewReader(`{"channel_id":"town-01"}`)); err != nil || ch.ChannelID != "town-01" {
		t.Fatal(ch, err)
	}
}

func TestLogoutEmptyBodyOrObjectOnly(t *testing.T) {
	for _, b := range []string{"", "{}", " { } \n"} {
		if _, err := DecodeLogout(strings.NewReader(b)); err != nil {
			t.Fatalf("%q: %v", b, err)
		}
	}
	if _, err := DecodeLogout(nil); err != nil {
		t.Fatal(err)
	}
	for _, b := range []string{" ", "null", "[]", "{}{}", "{} null", `{"refresh_token":"secret"}`, `{"account_id":"a"}`} {
		if _, err := DecodeLogout(strings.NewReader(b)); ErrorCodeOf(err) != CodeInvalidJSON {
			t.Fatalf("%q: %v", b, err)
		}
	}
	if _, err := DecodeLogout(strings.NewReader(strings.Repeat(" ", MaxAuthBodyBytes+1))); ErrorCodeOf(err) != CodeRequestTooLarge {
		t.Fatal(err)
	}
}

func TestUnpairedEscapedSurrogatesRejected(t *testing.T) {
	for _, b := range []string{
		`{"username":"d\ud800","password":"p"}`,
		`{"username":"d\uDC00","password":"p"}`,
		`{"username":"d\uD83D\u0041","password":"p"}`,
		`{"username":"d\uD83D\uD83D","password":"p"}`,
		`{"username":"d\uD83D\\uDE00","password":"p"}`,
		`{"username":"d","password":"\udfff"}`,
		`{"username":"d","password":"p","\ud800":1}`,
	} {
		if _, err := DecodeRegister(strings.NewReader(b)); ErrorCodeOf(err) != CodeInvalidJSON {
			t.Fatalf("%s: %v", b, err)
		}
	}
	for _, tc := range []struct{ body, want string }{
		{`{"username":"d\uD83D\uDE00","password":"p"}`, "d😀"},
		{`{"username":"\\ud800","password":"p"}`, `\ud800`},
		{`{"username":"d\\\uD83D\uDE00","password":"p"}`, "d\\😀"},
		{`{"username":"\uFFFD","password":"p"}`, "�"},
	} {
		r, err := DecodeRegister(strings.NewReader(tc.body))
		if err != nil || r.Username != tc.want {
			t.Fatalf("%s: %+v %v", tc.body, r, err)
		}
	}
}

func TestStrictNestedTypedFieldsForFutureCommands(t *testing.T) {
	type cell struct {
		Row int `json:"row" required:"true"`
		Col int `json:"col" required:"true"`
	}
	type nested struct {
		Cells  []cell `json:"cells" required:"true"`
		Target cell   `json:"target" required:"true"`
	}
	valid := `{"cells":[{"row":0,"col":0}],"target":{"row":0,"col":0}}`
	var v nested
	if err := DecodeJSON(strings.NewReader(valid), MaxCommandPayloadBytes, &v); err != nil || len(v.Cells) != 1 {
		t.Fatal(v, err)
	}
	for _, b := range []string{
		`{"cells":[{"Row":0,"col":0}],"target":{"row":0,"col":0}}`,
		`{"cells":[{"row":0}],"target":{"row":0,"col":0}}`,
		`{"cells":[{"row":0,"col":0,"coin":100}],"target":{"row":0,"col":0}}`,
		`{"cells":[{"row":0,"row":1,"col":0}],"target":{"row":0,"col":0}}`,
		`{"cells":[null],"target":{"row":0,"col":0}}`,
		`{"cells":[{"row":0,"col":0}],"target":{"row":0,"Col":0}}`,
	} {
		if err := DecodeJSON(strings.NewReader(b), MaxCommandPayloadBytes, &v); err == nil {
			t.Fatalf("accepted %s", b)
		}
	}
}

func TestStrictCollectionAndOptionalPointerSemantics(t *testing.T) {
	type dto struct {
		Ints   []int   `json:"ints" required:"true"`
		Flags  [2]bool `json:"flags" required:"true"`
		Maybe  *int    `json:"maybe"`
		Scalar int     `json:"scalar"`
	}
	valid := `{"ints":[0,1],"flags":[false,true]}`
	var omitted, explicitNull, explicitZero dto
	if err := DecodeJSON(strings.NewReader(valid), MaxCommandPayloadBytes, &omitted); err != nil {
		t.Fatal(err)
	}
	if err := DecodeJSON(strings.NewReader(`{"ints":[0,1],"flags":[false,true],"maybe":null}`), MaxCommandPayloadBytes, &explicitNull); err != nil {
		t.Fatal(err)
	}
	if err := DecodeJSON(strings.NewReader(`{"ints":[0,1],"flags":[false,true],"maybe":0}`), MaxCommandPayloadBytes, &explicitZero); err != nil {
		t.Fatal(err)
	}
	if omitted.Maybe != nil || explicitNull.Maybe != nil || explicitZero.Maybe == nil || *explicitZero.Maybe != 0 {
		t.Fatal(omitted, explicitNull, explicitZero)
	}
	a, _ := json.Marshal(omitted)
	b, _ := json.Marshal(explicitNull)
	c, _ := json.Marshal(explicitZero)
	if !bytes.Equal(a, b) || bytes.Equal(a, c) {
		t.Fatalf("optional semantics %s %s %s", a, b, c)
	}
	for _, raw := range []string{
		`{"ints":[null],"flags":[false,true]}`,
		`{"ints":[0],"flags":[null,true]}`,
		`{"ints":[0],"flags":[false]}`,
		`{"ints":[0],"flags":[false,true,false]}`,
		`{"ints":null,"flags":[false,true]}`,
		`{"ints":[0],"flags":null}`,
		`{"ints":[0],"flags":[false,true],"scalar":null}`,
	} {
		var got dto
		if err := DecodeJSON(strings.NewReader(raw), MaxCommandPayloadBytes, &got); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	type req struct {
		Value *int `json:"value" required:"true"`
	}
	if err := DecodeJSON(strings.NewReader(`{"value":null}`), MaxCommandPayloadBytes, &req{}); ErrorCodeOf(err) != CodeInvalidRequest {
		t.Fatal(err)
	}
	type ptrList struct {
		Values []*int `json:"values" required:"true"`
	}
	if err := DecodeJSON(strings.NewReader(`{"values":[null]}`), MaxCommandPayloadBytes, &ptrList{}); ErrorCodeOf(err) != CodeInvalidRequest {
		t.Fatal(err)
	}
	type nestedArray struct {
		Values [1][2]int `json:"values" required:"true"`
	}
	if err := DecodeJSON(strings.NewReader(`{"values":[[0,1,2]]}`), MaxCommandPayloadBytes, &nestedArray{}); ErrorCodeOf(err) != CodeInvalidRequest {
		t.Fatal(err)
	}
	if err := DecodeJSON(strings.NewReader(`{"values":[[0,1]]}`), MaxCommandPayloadBytes, &nestedArray{}); err != nil {
		t.Fatal(err)
	}
}

type laxCodec int

func (p *laxCodec) UnmarshalJSON(_ []byte) error { panic("custom decoder must not run") }

type laxText string

func (p *laxText) UnmarshalText(_ []byte) error { panic("custom text decoder must not run") }

type customMarshal int

func (p customMarshal) MarshalJSON() ([]byte, error) { return []byte("0"), nil }

type laxRoot struct {
	Value int `json:"value"`
}

func (p *laxRoot) UnmarshalJSON(_ []byte) error { panic("root custom decoder must not run") }

func TestStrictSchemaRejectsDynamicOrCustomFieldsEvenAbsent(t *testing.T) {
	type cycle struct {
		Next *cycle `json:"next"`
	}
	type withMap struct {
		Meta map[string]int `json:"meta"`
	}
	type withAny struct {
		Meta any `json:"meta"`
	}
	type withRaw struct {
		Meta json.RawMessage `json:"meta"`
	}
	type withBytes struct {
		Bytes []byte `json:"bytes"`
	}
	type withCodec struct {
		Value laxCodec `json:"value"`
	}
	type withText struct {
		Value laxText `json:"value"`
	}
	type withMarshal struct {
		Value customMarshal `json:"value"`
	}
	type nestedEnvelope struct {
		Value CommandRequest `json:"value"`
	}
	type withEmbedded struct{ RegisterRequest }
	type withStringTag struct {
		Value int `json:"value,string"`
	}
	// Construct the intentionally invalid wire schema dynamically so static
	// struct-tag vet still catches accidental collisions in production DTOs.
	duplicateTag := reflect.StructOf([]reflect.StructField{
		{Name: "A", Type: reflect.TypeFor[int](), Tag: reflect.StructTag(`json:"value"`)},
		{Name: "B", Type: reflect.TypeFor[int](), Tag: reflect.StructTag(`json:"value"`)},
	})
	for _, v := range []any{&cycle{}, &withMap{}, &withAny{}, &withRaw{}, &withBytes{}, &withCodec{}, &withText{}, &withMarshal{}, &laxRoot{}, &nestedEnvelope{}, &withEmbedded{}, &withStringTag{}, reflect.New(duplicateTag).Interface()} {
		if err := DecodeJSON(strings.NewReader(`{}`), MaxCommandPayloadBytes, v); ErrorCodeOf(err) != CodeInvalidRequest {
			t.Fatalf("%T: %v", v, err)
		}
	}
	// The exact envelope's raw payload is separately decoded by the registry;
	// it cannot smuggle a dynamic nested object or unexpected keys.
	const raw = `{"request_id":"123e4567-e89b-42d3-a456-426614174000","expected_revision":0,"type":"water","payload":{"row":1,"col":2}}`
	if _, err := DecodeCommand(strings.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
}

func TestResponseDTOCodecPolicy(t *testing.T) {
	type fields struct {
		At  time.Time       `json:"at" required:"true"`
		Raw json.RawMessage `json:"raw" required:"true"`
	}
	good := `{"at":"2026-12-27T14:00:00Z","raw":{"nested":[{"value":0}]}}`
	var got fields
	if err := DecodeJSON(strings.NewReader(good), 4096, &got); ErrorCodeOf(err) != CodeInvalidRequest {
		t.Fatalf("request accepted response codecs: %v", err)
	}
	if err := DecodeResponseJSON(strings.NewReader(good), 4096, &got); err != nil || got.At.IsZero() || string(got.Raw) != `{"nested":[{"value":0}]}` {
		t.Fatalf("valid response rejected: %v", err)
	}
	for _, raw := range []string{
		`{"at":null,"raw":{}}`,
		`{"at":{},"raw":{}}`,
		`{"at":"invalid","raw":{}}`,
		`{"at":"2026-12-27T14:00:00Z","raw":null}`,
		`{"at":"2026-12-27T14:00:00Z"}`,
		`{"at":"2026-12-27T14:00:00Z","Raw":{}}`,
		`{"at":"2026-12-27T14:00:00Z","raw":{"x":[{"a":1,"a":2}]}}`,
		`{"at":"2026-12-27T14:00:00Z","raw":{"x":"\uD800"}}`,
		good + `{}`,
	} {
		before := got.At
		if err := DecodeResponseJSON(strings.NewReader(raw), 4096, &got); err == nil || got.At != before {
			t.Fatalf("invalid response accepted or destination changed: %s", raw)
		}
	}
	type onlyTime struct {
		At time.Time `json:"at"`
	}
	type onlyRaw struct {
		Raw json.RawMessage `json:"raw"`
	}
	for _, dst := range []any{&onlyTime{}, &onlyRaw{}} {
		if err := DecodeJSON(strings.NewReader(`{}`), 4096, dst); ErrorCodeOf(err) != CodeInvalidRequest {
			t.Fatalf("request codec not blocked: %T %v", dst, err)
		}
	}
	type withMap struct {
		M map[string]int `json:"m"`
	}
	type withAny struct {
		A any `json:"a"`
	}
	type withCodec struct {
		C laxCodec `json:"c"`
	}
	type withText struct {
		C laxText `json:"c"`
	}
	type withMarshal struct {
		C customMarshal `json:"c"`
	}
	type withBytes struct {
		B []byte `json:"b"`
	}
	for _, dst := range []any{&withMap{}, &withAny{}, &withCodec{}, &withText{}, &withMarshal{}, &withBytes{}, &laxRoot{}} {
		if err := DecodeResponseJSON(strings.NewReader(`{}`), 4096, dst); ErrorCodeOf(err) != CodeInvalidRequest {
			t.Fatalf("response unsafe codec allowed: %T %v", dst, err)
		}
	}
}

func TestCommandResponseRevisionDistinguishesMissing(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		valid bool
	}{
		{`{"revision":0,"server_time":"2026-12-27T14:00:00Z","result":{}}`, true},
		{`{"server_time":"2026-12-27T14:00:00Z","result":{}}`, false},
		{`{"revision":null,"server_time":"2026-12-27T14:00:00Z","result":{}}`, false},
	} {
		var v CommandResponse
		if err := DecodeResponseJSON(strings.NewReader(tc.raw), 4096, &v); (err == nil) != tc.valid {
			t.Fatalf("%s: %v", tc.raw, err)
		}
	}
}
