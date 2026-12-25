package river

import (
	"errors"
	"reflect"
	"testing"
)

// No epoch bump on a refused type of topology change; a real restoration
// uses the shared epoch just like place/remove and expires an old quote.
func TestSurfaceProcessingCollectEpoch(t *testing.T) {
	for _, held := range []bool{true, false} {
		t.Run(map[bool]string{true: "route held", false: "movement restores"}[held], func(t *testing.T) {
			s := New()
			id := "yard.ore.east"
			n := findSurface(t, s, id)
			s.ResourceNodeDeltas = []ResourceNodeState{{ID: id, RespawnDay: 1}}
			foot := At(58, 104)
			if held {
				foot = At(58, 103)
			}
			o := Object{Kind: Mill, Foot: foot}
			s.Stock[Mill] = 1
			if why := s.Place(o, -1, true); why != "" {
				t.Fatal(why)
			}
			i := s.Index(foot)
			if held {
				s.Player = At(59, 104).Center()
				s.Stock[Fence] = 1
				if why := s.Place(Object{Kind: Fence, Foot: At(59, 105)}, -1, true); why != "" {
					t.Fatal(why)
				}
			} else {
				s.Player = n.Anchor.Center()
			}
			s.Economy.Bag[ProduceItem(CropPurpleBerry)] = 2
			start, err := s.PreviewStationStart(i, 0, CropPurpleBerry, 1)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.CommitStationStart(i, start); err != nil {
				t.Fatal(err)
			}
			s.Advance(Day) // Ready; due node cannot restore yet.
			if findSurface(t, s, id).Remaining != 0 || s.Routes() != "" {
				t.Fatal("bad deferral")
			}
			quote, err := s.PreviewStationCollect(i, 1)
			if err != nil {
				t.Fatal(err)
			}
			epoch := s.structureEpoch
			seq := s.Economy.TransactionSeq
			jobs := s.ProcessingJobs(i)
			if held {
				if s.surfaceOccupied(n.Ground) {
					t.Fatal("not a route-only blocker")
				}
				s.respawnSurfaceResources(true)
				if s.structureEpoch != epoch || findSurface(t, s, id).Remaining != 0 {
					t.Fatal("failed restore changed epoch")
				}
			} else {
				s.Move(16, 0)
				if s.Player != o.Door().Center() || findSurface(t, s, id).Remaining != n.Hits || s.structureEpoch != epoch+1 {
					t.Fatal("movement restore failed")
				}
				if _, err = s.CommitStationCollect(i, quote); !errors.Is(err, ErrProcessingStale) || s.Economy.TransactionSeq != seq || s.BagQty(BerryJamItem) != 0 || !reflect.DeepEqual(jobs, s.ProcessingJobs(i)) {
					t.Fatal("old quote changed state", err)
				}
				quote, err = s.PreviewStationCollect(i, 1)
				if err != nil {
					t.Fatal(err)
				}
			}
			ev, err := s.CommitStationCollect(i, quote)
			if err != nil || ev.Sequence != seq+1 || s.BagQty(BerryJamItem) != 1 || len(s.ProcessingJobs(i)) != 0 {
				t.Fatal(ev, err)
			}
			if _, err = s.CommitStationCollect(i, quote); err == nil {
				t.Fatal("collect replay")
			}
		})
	}
}
