package storagecodec

import (
	"bytes"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/persistv2"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// Contract double only: production economy implementation belongs to S1.
// This intentionally splits one typed balance to prove the adapter strips
// and restores world alongside (not instead of) S1's normalized fields.
type economyDouble struct{}

func (economyDouble) Split(raw []byte) (persistv2.Projection, error) {
	aux, e := auxObject(raw)
	if e != nil {
		return persistv2.Projection{}, e
	}
	var wallet int64
	if e = json.Unmarshal(aux["Coins"], &wallet); e != nil {
		return persistv2.Projection{}, e
	}
	delete(aux, "Coins")
	b, e := json.Marshal(aux)
	return persistv2.Projection{CodecVersion: EconomyVersion, Wallet: wallet, Aux: b}, e
}
func (economyDouble) Join(p persistv2.Projection) ([]byte, error) {
	if !economyOnly(p) {
		return nil, ErrProjection
	}
	aux, e := auxObject(p.Aux)
	if e != nil {
		return nil, e
	}
	if _, ok := aux["Coins"]; ok {
		return nil, ErrProjection
	}
	aux["Coins"], e = json.Marshal(p.Wallet)
	if e != nil {
		return nil, e
	}
	return json.Marshal(aux)
}
func TestHybridContract(t *testing.T) {
	f := starter(t)
	for _, n := range []int{16, 32} {
		h, e := NewHybrid(n, economyDouble{})
		if e != nil {
			t.Fatal(e)
		}
		p, e := h.Split(f.Data)
		if e != nil {
			t.Fatal(e)
		}
		q, e := h.Split(f.Data)
		if e != nil || !reflect.DeepEqual(p, q) {
			t.Fatal("nondeterministic", e)
		}
		aux, e := auxObject(p.Aux)
		if e != nil || aux["Coins"] != nil || aux["Fields"] != nil || aux["Objects"] != nil {
			t.Fatal("duplicate authority", e)
		}
		raw, e := h.Join(p)
		if e != nil {
			t.Fatal(e)
		}
		next, e := canonicalFarm(raw)
		if e != nil || !bytes.Equal(canonical(t, load(t, f)), canonical(t, load(t, next))) {
			t.Fatal("semantic canonical roundtrip", e)
		}
		if !reflect.DeepEqual(p, q) {
			t.Fatal("projection mutated")
		}
		bad := p
		bad.Entities = append(append([]persistv2.Entity(nil), p.Entities...), p.Entities[0])
		if _, e = h.Join(bad); e == nil {
			t.Fatal("duplicate ordinal accepted")
		}
		bad = p
		bad.CodecVersion = EconomyVersion
		if _, e = h.Join(bad); e == nil {
			t.Fatal("version accepted")
		}
		bad = p
		bad.MapDigest = "wrong"
		if _, e = h.Join(bad); e == nil {
			t.Fatal("map mismatch accepted")
		}
		bad = p
		aux["Fields"] = json.RawMessage("null")
		bad.Aux, _ = json.Marshal(aux)
		if _, e = h.Join(bad); e == nil {
			t.Fatal("duplicate authority accepted")
		}
	}
}

func TestHybridMalformedRowRejected(t *testing.T) {
	h, e := NewHybrid(16, economyDouble{})
	if e != nil {
		t.Fatal(e)
	}
	f := starter(t)
	p, e := h.Split(f.Data)
	if e != nil {
		t.Fatal(e)
	}
	bad := p
	bad.Entities = append([]persistv2.Entity(nil), p.Entities...)
	raw := bad.Entities[0].Data
	bad.Entities[0].Data = append(append([]byte(`{"Kind":999,`), raw[1:]...), nil...)
	if _, e = h.Join(bad); e == nil {
		t.Fatal("duplicate row member accepted")
	}
}

func canonicalFarm(raw []byte) (domain.Farm, error) {
	var cursor struct {
		Version  int
		Realtime *struct{ AppliedUnix int64 }
	}
	if len(raw) == 0 || len(raw) > domain.MaxSnapshotBytes {
		return domain.Farm{}, ErrProjection
	}
	if e := json.Unmarshal(raw, &cursor); e != nil || cursor.Realtime == nil {
		return domain.Farm{}, ErrProjection
	}
	return domain.Farm{SchemaVersion: cursor.Version, LastSimulatedAt: time.Unix(cursor.Realtime.AppliedUnix, 0).UTC(), Data: raw}, nil
}

func withTopMember(raw []byte, member string) []byte {
	return append(append([]byte{'{'}, []byte(member+",")...), raw[1:]...)
}
func TestHybridRejectAmbiguousAuxAndAnchorMismatch(t *testing.T) {
	h, e := NewHybrid(16, economyDouble{})
	if e != nil {
		t.Fatal(e)
	}
	f := starter(t)
	p, e := h.Split(f.Data)
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []string{`"Fields":null`, `"fields":null`, `"Objects":null`, `"oBJECTS":null`, `"Version":12`, `"unknown":{"x":1,"\u0078":2}`, `"unknown":[{"nested":1,"nested":2}]`} {
		if _, e = h.Split(withTopMember(f.Data, tc)); e == nil {
			t.Fatalf("Split accepted alias/duplicate %s", tc)
		}
		bad := p
		bad.Aux = withTopMember(p.Aux, tc)
		if _, e = h.Join(bad); e == nil {
			t.Fatalf("Join accepted alias/duplicate %s", tc)
		}
	}
	// Domain self-consistency is not an external farm anchor proof. Verify the
	// reconstructed valid bytes against a different authoritative cursor.
	raw, e := h.Join(p)
	if e != nil {
		t.Fatal(e)
	}
	f.Data = raw
	f.LastSimulatedAt = f.LastSimulatedAt.Add(time.Minute)
	if _, e = domain.Decode(f); e == nil {
		t.Fatal("anchor mismatch accepted")
	}
}

func TestStrictUniqueJSONFallback(t *testing.T) {
	for _, good := range []string{`{"x":18446744073709551615}`, `[{"x":1},{"x":2}]`, `{"x":null,"y":[{},[]]}`} {
		if !strictUniqueJSON([]byte(good)) {
			t.Fatalf("reject good %s", good)
		}
	}
	for _, bad := range []string{`{"x":1,"x":2}`, `{"x":1,"\u0078":2}`, `[{"x":[{"z":1,"z":2}]}]`, `{"x":1} {}`, `{"x":1,}`, `[1,]`, ""} {
		if strictUniqueJSON([]byte(bad)) {
			t.Fatalf("accept bad %s", bad)
		}
	}
}
