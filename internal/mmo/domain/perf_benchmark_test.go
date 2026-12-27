package domain

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/perf"
	"cozyfarm.local/golang/internal/world/river"
)

func BenchmarkAuditStarterPaths(b *testing.B) {
	ctx := context.Background()
	f, err := NewFarm(ctx, epoch)
	if err != nil {
		b.Fatal(err)
	}
	b.Logf("starter snapshot bytes=%d", len(f.Data))
	b.Run("JSONUnmarshalOnly", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			var s river.State
			if err := json.Unmarshal(f.Data, &s); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("DecodeValidateLoaded", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, err := Decode(f); err != nil {
				b.Fatal(err)
			}
		}
	})
	s, err := Decode(f)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("ValidateLoadedOnReusedState", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if err := s.ValidateLoaded(); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("ValidateRoutes", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if why := s.Routes(); why != "" {
				b.Fatal(why)
			}
		}
	})
	b.Run("EncodeValidateMarshal", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, err := encode(ctx, s); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("ExecuteSowSameSecond", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, _, err := Execute(ctx, f, epoch, Command{"sow", json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("ExecuteSowAfter10Seconds", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, _, err := Execute(ctx, f, epoch.Add(10*time.Second), Command{"sow", json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)}); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("SyncAfterOneMinute", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if _, err := Sync(ctx, f, epoch.Add(time.Minute)); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestAuditRecorderDoesNotChangeDomainResult(t *testing.T) {
	ctx := context.Background()
	f, err := NewFarm(ctx, epoch)
	if err != nil {
		t.Fatal(err)
	}
	cmd := Command{"sow", json.RawMessage(`{"row":59,"col":94,"crop_id":0}`)}
	when := epoch.Add(10 * time.Second)
	before, res, err := Execute(ctx, f, when, cmd)
	if err != nil {
		t.Fatal(err)
	}
	var rec perf.Recorder
	after, res2, err := Execute(perf.WithRecorder(ctx, &rec), f, when, cmd)
	if err != nil || res.Affected != res2.Affected || !bytes.Equal(before.Data, after.Data) || !before.LastSimulatedAt.Equal(after.LastSimulatedAt) {
		t.Fatal("instrumentation changed execution", err)
	}
	v := rec.Snapshot()
	for _, stage := range []perf.Stage{perf.DomainDecode, perf.DomainJSONDecode, perf.DomainValidateLoaded, perf.DomainCatchup, perf.DomainEncode, perf.DomainValidate, perf.DomainJSONEncode} {
		if v.Stages[stage].Count != 1 {
			t.Fatalf("unexpected count for %s: %d", v.Stages[stage].Name, v.Stages[stage].Count)
		}
	}
}
