//go:build s1s2_integration

package storagecodec

import (
	"bytes"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/persistv2"
	"fmt"
	"testing"
)

func TestActualS1CodecContract(t *testing.T) {
	for _, fixture := range []string{"starter", "qa"} {
		t.Run(fixture, func(t *testing.T) {
			var f domain.Farm
			if fixture == "starter" {
				f = starter(t)
			} else {
				f = localQA(t)
			}
			for _, n := range []int{16, 32} {
				t.Run(fmt.Sprint(n), func(t *testing.T) {
					h, e := NewHybrid(n, persistv2.EconomyCodec{}, persistv2.ValidateUniqueJSON)
					if e != nil {
						t.Fatal(e)
					}
					p, e := h.Split(f.Data)
					if e != nil {
						t.Fatal(e)
					}
					if e = persistv2.ValidateProjection(p); e != nil {
						t.Fatal(e)
					}
					raw, e := h.Join(p)
					if e != nil || !persistv2.EqualJSON(f.Data, raw) {
						t.Fatal("actual lossless join", e)
					}
					before := canonical(t, load(t, f))
					f.Data = raw
					if !bytes.Equal(before, canonical(t, load(t, f))) {
						t.Fatal("actual typed state differs")
					}
					if _, e = domain.Decode(f); e != nil {
						t.Fatal("anchor validate", e)
					}
					q, e := h.Split(raw)
					if e != nil {
						t.Fatal(e)
					}
					if !persistv2.EqualJSON(p.Aux, q.Aux) {
						t.Fatal("aux not identical")
					}
				})
			}
		})
	}
}
func BenchmarkActualS1Codec(b *testing.B) {
	for _, fixture := range []string{"starter", "qa"} {
		b.Run(fixture, func(b *testing.B) {
			var f domain.Farm
			if fixture == "starter" {
				f = starter(b)
			} else {
				f = localQA(b)
			}
			for _, n := range []int{16, 32} {
				b.Run(fmt.Sprint(n), func(b *testing.B) {
					h, e := NewHybrid(n, persistv2.EconomyCodec{}, persistv2.ValidateUniqueJSON)
					if e != nil {
						b.Fatal(e)
					}
					p, e := h.Split(f.Data)
					if e != nil {
						b.Fatal(e)
					}
					b.Run("split", func(b *testing.B) {
						b.ReportAllocs()
						for range b.N {
							if _, e := h.Split(f.Data); e != nil {
								b.Fatal(e)
							}
						}
					})
					b.Run("join", func(b *testing.B) {
						b.ReportAllocs()
						for range b.N {
							if _, e := h.Join(p); e != nil {
								b.Fatal(e)
							}
						}
					})
					b.Run("join-anchor", func(b *testing.B) {
						b.ReportAllocs()
						for range b.N {
							raw, e := h.Join(p)
							if e != nil {
								b.Fatal(e)
							}
							q := f
							q.Data = raw
							if _, e = domain.Decode(q); e != nil {
								b.Fatal(e)
							}
						}
					})
				})
			}
		})
	}
}

func TestActualS1CodecRejectAmbiguity(t *testing.T) {
	h, e := NewHybrid(16, persistv2.EconomyCodec{}, persistv2.ValidateUniqueJSON)
	if e != nil {
		t.Fatal(e)
	}
	f := starter(t)
	p, e := h.Split(f.Data)
	if e != nil {
		t.Fatal(e)
	}
	for _, member := range []string{`"Fields":null`, `"fields":null`, `"OBJECTS":null`, `"Version":12`, `"unknown":{"a":1,"\u0061":2}`} {
		if _, e = h.Split(withTopMember(f.Data, member)); e == nil {
			t.Fatalf("Split accepted %s", member)
		}
		bad := p
		bad.Aux = withTopMember(p.Aux, member)
		if _, e = h.Join(bad); e == nil {
			t.Fatalf("Join accepted %s", member)
		}
	}
}

func TestActualS1RecoveryAliases(t *testing.T) {
	for _, size := range []int{16, 32} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			h, err := NewHybrid(size, persistv2.EconomyCodec{}, persistv2.ValidateUniqueJSON)
			if err != nil {
				t.Fatal(err)
			}
			verifyRecoveryAliases(t, h)
		})
	}
}

func TestRecoveryFullGuardOnCanonicalFixtures(t *testing.T) {
	for _, fixture := range []string{"starter", "qa"} {
		t.Run(fixture, func(t *testing.T) {
			f := starter(t)
			if fixture == "qa" {
				f = localQA(t)
			}
			if err := domain.ValidateV12MemberNames(f.Data); err != nil {
				t.Fatal(err)
			}
		})
	}
}
