package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

// A client may project the same herd at entirely different visual times.
// None of that projection is input to server feed, collect or retirement.
func TestFEEL01CosmeticLivestockAuthority(t *testing.T) {
	for _, kind := range []r.Kind{r.Coop, r.Barn} {
		t.Run(r.Catalog[kind].Name, func(t *testing.T) {
			s, i, ref := starterPenFixture(t, kind)
			s.Objects[i].Herd[0].Goods = s.PenGoodsYield(kind)
			s.Economy.Bag = map[r.FarmItem]int{r.RationItem: 4}
			baseline := fieldSnapshot(t, s)
			before, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			sampled := 0
			for frame := 0; frame < 1800; frame++ {
				for slot := range s.Objects[i].Herd {
					if _, ok := s.LivestockPoseAtRealtime(i, slot, float64(frame)/30); ok {
						sampled++
					}
					if _, ok := s.LivestockPoseAt(i, slot, float64(frame%120)/120); !ok {
						t.Fatal("missing valid legacy pen pose")
					}
				}
			}
			after, err := json.Marshal(s)
			if err != nil || sampled == 0 || !bytes.Equal(before, after) {
				t.Fatalf("cosmetics changed serialized state, samples=%d, err=%v", sampled, err)
			}
			projected := fieldSnapshot(t, s)
			if !bytes.Equal(baseline.Data, projected.Data) {
				t.Fatal("pose changed server snapshot")
			}
			payload := penPayload(ref.Foot, ref.ID)
			for _, cmd := range []string{"pen_feed", "pen_collect"} {
				a, ar := action(t, baseline, epoch, cmd, payload)
				b, br := action(t, projected, epoch, cmd, payload)
				if !bytes.Equal(a.Data, b.Data) || !reflect.DeepEqual(ar, br) {
					t.Fatalf("%s depended on visual time", cmd)
				}
				rejectField(t, projected, epoch, cmd, fmt.Sprintf(`{"row":%d,"col":%d,"pen_id":%d,"animal_x":0,"animal_y":0}`, ref.Foot.Row, ref.Foot.Col, ref.ID), ErrInvalidAction)
				rejectField(t, projected, epoch, cmd, penPayload(ref.Foot, ref.ID+1), ErrInvalidAction)
			}
			// A fake visual body near an animal cannot authorize the real
			// player to collect/feed from outside the pen's door reach.
			s.Player = r.StarterPosition().Center()
			remote := fieldSnapshot(t, s)
			rejectField(t, remote, epoch, "pen_feed", payload, ErrInvalidAction)
			rejectField(t, remote, epoch, "pen_collect", payload, ErrInvalidAction)
		})
	}
}
