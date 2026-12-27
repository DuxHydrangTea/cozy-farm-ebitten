package desktop

import (
	"bytes"
	r "cozyfarm.local/golang/internal/world/river"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestRiverUnitEconomyStartupLegacyOneCAS(t *testing.T) {
	g, _ := newRealtimeAdapterTest(t)
	g.realtimeSession.upgradeUnitEconomy = true
	source := g.s
	writes := 0
	raw, _ := json.Marshal(source)
	write := func(_ string, n *r.State) error {
		writes++
		if n.Version != r.UnitEconomySaveVersion || !n.UnitEconomy || !n.LivestockLifecycle {
			return errors.New("wrong upgrade version")
		}
		return n.Validate()
	}
	if !g.stepRiverRealtime(write) || g.s == source || writes != 1 || g.s.Version != 12 {
		t.Fatal("legacy direct V12", writes, g.realtimeView())
	}
	old, _ := json.Marshal(source)
	if !bytes.Equal(raw, old) {
		t.Fatal("legacy source changed")
	}
	if g.stepRiverRealtime(write) || writes != 1 {
		t.Fatal("legacy upgrade replay")
	}
}
func TestRiverUnitEconomyStartupDetachedPriorRulesRetry(t *testing.T) {
	for _, version := range []int{10, 11} {
		t.Run(map[int]string{10: "V10", 11: "V11"}[version], func(t *testing.T) {
			g, clock := newRealtimeAdapterTest(t)
			if g.stepRiverRealtime(func(_ string, _ *r.State) error { return nil }) || g.s.Version != 10 {
				t.Fatal("V10 fixture")
			}
			if version == 11 {
				g.realtimeSession.upgradeLivestock = true
				if !g.stepRiverRealtime(func(_ string, _ *r.State) error { return nil }) || g.s.Version != 11 {
					t.Fatal("V11 fixture")
				}
			}
			source := g.s
			start := source.Minutes
			// Give a legacy adult one normal prior-rule product deadline during
			// offline catchup, then compare against the same explicit staged path.
			for i := range source.Objects {
				if source.Objects[i].Kind.Pen() {
					source.Objects[i].Feed = 4
				}
			}
			raw, _ := json.Marshal(source)
			clock.Advance(25 * time.Hour)
			prior := source
			for {
				chunk, e := prior.Realtime.Plan(clock.Now(), 720)
				if e != nil {
					t.Fatal(e)
				}
				prior, e = prior.StageRealtimeChunk(chunk)
				if e != nil {
					t.Fatal(e)
				}
				if chunk.RemainingMinutes == 0 {
					break
				}
			}
			if prior.Version != version || prior.Minutes != start+1500 {
				t.Fatal("prior staging")
			}
			if version == 10 {
				var e error
				prior, e = prior.StageLivestockMigration()
				if e != nil {
					t.Fatal(e)
				}
			}
			expected, e := prior.StageUnitEconomyMigration()
			if e != nil {
				t.Fatal(e)
			}
			expectedBytes, _ := json.Marshal(expected)
			g.realtimeSession.upgradeUnitEconomy = true
			writes := 0
			write := func(_ string, n *r.State) error {
				writes++
				now, _ := json.Marshal(n)
				if !bytes.Equal(now, expectedBytes) {
					t.Fatal("startup changed prior-rule catchup/upgrade")
				}
				if writes == 1 {
					return errors.New("injected write failure")
				}
				return n.Validate()
			}
			for k := 0; k < 2; k++ {
				if !g.stepRiverRealtime(write) || g.s != source || writes != 0 || g.s.Minutes != start {
					t.Fatal("intermediate write", k, writes)
				}
			}
			if !g.stepRiverRealtime(write) || g.s != source || writes != 1 {
				t.Fatal("failed final candidate published")
			}
			old, _ := json.Marshal(source)
			if !bytes.Equal(raw, old) {
				t.Fatal("failed upgrade changed source")
			}
			g.realtimeSession.retryTicks = 0
			if !g.stepRiverRealtime(write) || g.s == source || g.s.Version != 12 || writes != 2 {
				t.Fatal("retry", writes, g.realtimeView())
			}
			if g.stepRiverRealtime(write) || writes != 2 {
				t.Fatal("replayed")
			}
		})
	}
}
