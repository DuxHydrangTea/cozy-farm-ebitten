package save

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverSurfaceMiningObservedSaveRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river.json")
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	p := r.At(64, 98)
	s.Player = p.Add(1, 0).Center()
	n, ok := s.SurfaceResourceAt(p)
	if !ok || n.Item != r.OreItem {
		t.Fatal("playable ore missing")
	}
	s.Can, s.Level = 32, 4
	s.Objects[1].Stored = 43
	s.Economy.Bag = map[r.FarmItem]int{r.RationItem: r.BagSlots * r.StackLimit}
	for range n.Hits - 1 {
		if hit, _ := s.StrikeSurface(n); hit != r.ResourceHitDamaged {
			t.Fatal(hit)
		}
		n, _ = s.SurfaceResourceAt(p)
	}
	if hit, _ := s.StrikeSurface(n); hit != r.ResourceHitRewardBlocked {
		t.Fatal(hit)
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	before, active := s.SurfaceResourceAt(p)
	if !active || before.Remaining != 1 || s.Economy.TransactionSeq != 0 || s.BagQty(r.OreItem) != 0 || s.Can != 32 || s.Level != 4 || s.Objects[1].Stored != 43 || s.Wood != 12 {
		t.Fatal("blocked last hit changed progress after reload", before)
	}
	s.Economy.Bag[r.RationItem] -= r.StackLimit
	if hit, event := s.StrikeSurface(before); hit != r.ResourceHitDepleted || event.Sequence != 1 {
		t.Fatal(hit, event)
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, rev, err = OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	if hit, event := s.StrikeSurface(before); hit != r.ResourceHitInvalid || event.Sequence != 0 {
		t.Fatal("replayed past mining after reload", hit, event)
	}
	if s.Economy.TransactionSeq != 1 || s.BagQty(r.OreItem) != 2 || s.Wood != 12 || !s.Fits(p.Center()) {
		t.Fatal("lost grant/collision on reload")
	}
	s.Advance(2*r.Day - 1)
	if _, ok = s.SurfaceResourceAt(p); ok {
		t.Fatal("respawn before 06:00")
	}
	s.Advance(1)
	if fresh, _ := s.SurfaceResourceAt(p); fresh.Remaining != fresh.Hits || fresh.Hits != 3 || s.BagQty(r.OreItem) != 2 {
		t.Fatal("wrong reload/dawn", fresh)
	}
	if err = SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte(`"resourceNodes"`)) {
		t.Fatal("pristine state not sparse after regrowth", err)
	}
}

func TestRiverSurfaceMiningLegacyPositionAndCropAreNotMoved(t *testing.T) {
	s := r.New()
	stand, planted := r.At(60, 88), r.At(64, 98)
	s.Player = stand.Center()
	s.Fields[planted.ID()] = r.Plot{Moist: 80, Planted: true, Crop: r.CropWheat, Growth: .6}
	raw, err := json.Marshal(s)
	if err != nil || bytes.Contains(raw, []byte(`"resourceNodes"`)) {
		t.Fatal("old fixture", err)
	}
	path := filepath.Join(t.TempDir(), "legacy-river.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Player != stand.Center() || s.Fields[planted.ID()].Growth != .6 || len(s.ResourceNodeDeltas) != 2 || s.Economy.TransactionSeq != 0 {
		t.Fatal("deposits changed existing crop, player or inventory", s.ResourceNodeDeltas)
	}
	if _, ok := s.SurfaceResourceAt(stand); ok {
		t.Fatal("node reopened under saved player")
	}
	if _, ok := s.SurfaceResourceAt(planted); ok {
		t.Fatal("node reopened on old crop")
	}
	saved, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(saved, raw) {
		t.Fatal("opening legacy file changed disk")
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
}

func TestRiverSurfaceRespawnSavePreservesLastExit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "exit-ring.json")
	s := r.New()
	ore, center := r.At(59, 103), r.At(58, 103)
	s.Player = center.Center()
	node, ok := s.SurfaceResourceAt(ore)
	if !ok {
		t.Fatal("missing node")
	}
	for range node.Hits {
		hit, _ := s.StrikeSurface(node)
		if hit != r.ResourceHitDamaged && hit != r.ResourceHitDepleted {
			t.Fatal(hit)
		}
		node, _ = s.SurfaceResourceAt(ore)
	}
	s.Stock[r.Fence] = 7
	for dr := -1; dr <= 1; dr++ {
		for dc := -1; dc <= 1; dc++ {
			p := center.Add(dr, dc)
			if p == center || p == ore {
				continue
			}
			if why := s.Place(r.Object{Kind: r.Fence, Foot: p}, -1, true); why != "" {
				t.Fatal(why)
			}
		}
	}
	s.Advance(2 * r.Day)
	if _, active := s.SurfaceResourceAt(ore); active || s.Routes() != "" {
		t.Fatal("closed last exit")
	}
	if err := SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, rev, err := OpenRiverObserved(path)
	if err != nil || s.Player != center.Center() || s.BagQty(r.OreItem) != 2 || s.Economy.TransactionSeq != 1 {
		t.Fatal("invalid reload after safe deferral", err)
	}
	for i := 0; i < 32; i++ {
		s.Move(0, 1)
	}
	if n, active := s.SurfaceResourceAt(ore); !active || n.Remaining != 3 || s.Routes() != "" {
		t.Fatal("node did not return after exiting ring", n)
	}
	if err := SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil || s.BagQty(r.OreItem) != 2 || s.Economy.TransactionSeq != 1 || len(s.ResourceNodeDeltas) != 0 {
		t.Fatal("respawn lost reward or left a stale delta", err)
	}
}
