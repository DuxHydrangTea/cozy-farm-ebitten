package storagecodec

import (
	"bytes"
	"cozyfarm.local/golang/internal/mmo/persistv2"
	"encoding/json"
	"reflect"
	"testing"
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
