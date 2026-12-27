package domain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestM1ReceiptHashCompatibility(t *testing.T) {
	for _, tc := range []struct {
		cmd       Command
		canonical string
	}{
		{Command{"sow", json.RawMessage(`{"col":94,"crop_id":0,"row":59}`)}, `{"version":1,"revision":7,"type":"sow","row":59,"col":94,"crop_id":0}`},
		{Command{"water", json.RawMessage(`{"col":94,"row":59}`)}, `{"version":1,"revision":7,"type":"water","row":59,"col":94,"crop_id":0}`},
		{Command{"harvest", json.RawMessage(`{"row":59,"col":94}`)}, `{"version":1,"revision":7,"type":"harvest","row":59,"col":94,"crop_id":0}`},
	} {
		p, err := PrepareCommand(context.Background(), epoch, 7, tc.cmd)
		if err != nil || p.Hash != sha256.Sum256([]byte(tc.canonical)) {
			t.Fatalf("legacy receipt changed for %s: %x, %v", tc.cmd.Type, p.Hash, err)
		}
	}
}
func TestRegistryDefaultV2FullSemanticFieldsAndImmutableRetry(t *testing.T) {
	// A synthetic definition tests the extension point only. It is never
	// installed into the actual allowlists or exposed to the server.
	type arg struct {
		Item       string `json:"item"`
		Quantities []int  `json:"quantities"`
	}
	kind := protocol.CommandType("fixture_only")
	def := defineCommand(kind, func(_ *r.State, p arg) (Result, error) {
		n := p.Quantities[0]
		p.Quantities[0] = 999 // malicious or accidentally mutating future handler
		return Result{Affected: n}, nil
	}, nil)
	input := arg{"seed.wheat", []int{1, 2}}
	p, err := def(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Quantities[0] = 77
	legacy := []byte(`{"version":2,"revision":4,"type":"fixture_only","payload":{"item":"seed.wheat","quantities":[1,2]}}`)
	b, err := p.fingerprint(4)
	if err != nil || !bytes.Equal(b, legacy) {
		t.Fatal(string(b), err)
	}
	for i := 0; i < 2; i++ {
		res, err := p.apply(nil)
		if err != nil || res.Affected != 1 {
			t.Fatal(res, err)
		}
	}
	for _, v := range []struct {
		rev     int64
		kind    protocol.CommandType
		payload arg
	}{
		{5, kind, arg{"seed.wheat", []int{1, 2}}},
		{4, kind, arg{"seed.wheat", []int{1, 3}}},
		{4, kind, arg{"seed.tomato", []int{1, 2}}},
		{4, "fixture_other", arg{"seed.wheat", []int{1, 2}}},
	} {
		canonical, _ := json.Marshal(v.payload)
		m, err := normalizedFingerprint(v.kind, v.rev, canonical)
		if err != nil || bytes.Equal(m, b) {
			t.Fatal("missing semantic argument", string(m), err)
		}
	}
	if _, err := compileCommand(Command{string(kind), json.RawMessage(`{}`)}); !errors.Is(err, ErrInvalidAction) {
		t.Fatal("synthetic action registered", err)
	}
}
func TestAuthoritativeRegistryRejectsNonCanonicalJSON(t *testing.T) {
	for _, raw := range []string{
		`{"row":59,"col":94,"crop_id":0,"\ud800":1}`,
		`{"row":59,"col":94,"crop_id":0,"\u0072ow":59}`,
		`{"Row":59,"col":94,"crop_id":0}`,
		`{"row":59,"col":94,"crop_id":0}{}`,
	} {
		if _, err := PrepareCommand(context.Background(), epoch, 0, Command{"sow", json.RawMessage(raw)}); !errors.Is(err, ErrInvalidAction) {
			t.Fatalf("%s accepted: %v", raw, err)
		}
	}
}

func TestHistoricalFingerprintOverrideUsesImmutableClone(t *testing.T) {
	type fixture struct {
		Quantities []int `json:"quantities"`
	}
	kind := protocol.CommandType("fixture_legacy_not_registered")
	def := defineCommand(kind, func(_ *r.State, p fixture) (Result, error) {
		return Result{Affected: p.Quantities[0]}, nil
	}, func(_ int64, p fixture) ([]byte, error) {
		b, err := json.Marshal(p)
		p.Quantities[0] = 88 // must not alter registry's normalized storage
		return b, err
	})
	payload := fixture{Quantities: []int{1}}
	p, err := def(payload)
	if err != nil {
		t.Fatal(err)
	}
	payload.Quantities[0] = 99
	for i := 0; i < 2; i++ {
		b, err := p.fingerprint(0)
		if err != nil || string(b) != `{"quantities":[1]}` {
			t.Fatalf("%s %v", b, err)
		}
		result, err := p.apply(nil)
		if err != nil || result.Affected != 1 {
			t.Fatal(result, err)
		}
	}
}
