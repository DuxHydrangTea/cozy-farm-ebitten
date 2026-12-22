package save

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

func TestRiverLegacyFieldCanReopenAndRecoverByMovingItsOldBlocker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river-v1.json")
	s := r.New()
	foot, plot, clear := r.At(57, 85), r.At(58, 86), r.At(57, 90)
	d := r.At(-1, 0)
	i := s.Index(r.At(51, 100))
	if i < 0 || s.Objects[i].Kind != r.Shed {
		t.Fatal("missing original Shed")
	}
	s.Objects[i].Stored = 9
	if why := s.Place(r.Object{Kind: r.Shed, Foot: foot}, i, true); why != "" {
		t.Fatal(why)
	}
	old := r.Plot{Moist: 68, Planted: true, Growth: 1}
	s.Fields[plot.ID()] = old
	s.Economy = nil
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	s, rev, err := OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	i = s.Index(foot)
	if !s.LegacyEconomyLoaded || i < 0 || s.Objects[i].Stored != 9 || s.Fields[plot.ID()] != old || s.CanCultivate(plot) {
		t.Fatal("legacy blocked plot or stored inventory was not loaded faithfully")
	}
	o := r.Object{Kind: r.Shed, Foot: clear}
	if why := s.Place(o, i, false); why != "" {
		t.Fatal("recovery preview blocked", why)
	}
	if why := s.Place(o, i, true); why != "" || !s.CanCultivate(plot) || s.Routes() != "" {
		t.Fatal("recovery move blocked", why)
	}
	if err := SaveRiverObserved(path, s, &rev); err != nil {
		t.Fatal(err)
	}
	archive, err := os.ReadFile(path + riverLegacySuffix)
	if err != nil || !bytes.Equal(archive, raw) {
		t.Fatal("migration backup did not preserve original legacy bytes", err)
	}
	s, _, err = OpenRiverObserved(path)
	if err != nil {
		t.Fatal(err)
	}
	i = s.Index(clear)
	if i < 0 || s.Objects[i].Stored != 9 || s.Fields[plot.ID()] != old || !s.CanCultivate(plot) || s.Use(r.Reap, plot, d, 0) != 1 ||
		s.Use(r.Sow, plot, d, 0) != 1 || s.Fields[plot.ID()].Moist != old.Moist {
		t.Fatal("reopened recovered field lost its harvest, future planting or stored material")
	}
}
