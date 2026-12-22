package river

import (
	"reflect"
	"testing"
)

func TestBuildReclaimPreservesNaturalAndBuildings(t *testing.T) {
	s := New()
	var weed Object
	for _, o := range s.Objects {
		if o.Kind == Weed {
			weed = o
			break
		}
	}
	if weed.Kind != Weed {
		t.Fatal("starter has no weeds")
	}
	stock, wood, coins, ration, objs := s.Stock, s.Wood, s.Coins, s.BagQty(RationItem), len(s.Objects)
	if s.ReclaimBuilt(weed.Foot, true) != ReclaimNatural || s.Index(weed.Foot) < 0 ||
		s.Stock != stock || s.Wood != wood || s.Coins != coins || s.BagQty(RationItem) != ration || len(s.Objects) != objs {
		t.Fatal("builder must not clear a natural object or bypass its ration")
	}
	s.Objects[1].Stored = 15
	pinned := make([]Object, len(s.Objects))
	copy(pinned, s.Objects)
	for i := range pinned {
		if len(pinned[i].Herd) > 0 {
			pinned[i].Herd = append([]Animal(nil), pinned[i].Herd...)
		}
	}
	for _, o := range s.Objects {
		if o.Kind.Interactive() && s.ReclaimBuilt(o.Foot, true) != ReclaimBuilding {
			t.Fatal("interactive building can only be moved", o.Kind)
		}
	}
	if !reflect.DeepEqual(pinned, s.Objects) || s.Stock != stock {
		t.Fatal("reclaim changed existing livestock or stock")
	}
	if n := s.Use(Clear, weed.Foot, At(0, 1), 0); n != 1 || s.Index(weed.Foot) >= 0 ||
		s.Wood != wood+2 || s.BagQty(RationItem) != ration+1 {
		t.Fatal("regular Clear should keep the exact natural weed yield", n, s.Wood, s.BagQty(RationItem))
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestBuildReclaimReturnsDecorOnceAndRetiresLegacyPath(t *testing.T) {
	s := New()
	p := At(55, 92)
	prior := s.Stock[Fence]
	if why := s.Place(Object{Kind: Fence, Foot: p}, -1, true); why != "" {
		t.Fatal(why)
	}
	if s.ReclaimBuilt(p, false) != ReclaimReturned || s.Index(p) >= 0 || s.Stock[Fence] != prior {
		t.Fatal("reclaim didn't return exactly one placed fence")
	}
	if s.ReclaimBuilt(p, false) != ReclaimNoTarget || s.Stock[Fence] != prior {
		t.Fatal("second reclaim changed stock")
	}
	s.Stock[Path] = 17
	s.Objects = append(s.Objects, Object{Kind: Path, Foot: p})
	s.mark(len(s.Objects) - 1)
	if err := s.Validate(); err != nil {
		t.Fatal("old paths must still load", err)
	}
	if s.ReclaimBuilt(p, false) != ReclaimConfirmPath || s.Index(p) < 0 || s.Stock[Path] != 17 {
		t.Fatal("old path removed without deliberate confirmation")
	}
	if s.ReclaimBuilt(p, true) != ReclaimRetiredPath || s.Index(p) >= 0 || s.Stock[Path] != 17 || !s.Walkable(p) {
		t.Fatal("old path should be removed without adding unavailable stock")
	}
	if err := s.Validate(); err != nil {
		t.Fatal(err)
	}
}
