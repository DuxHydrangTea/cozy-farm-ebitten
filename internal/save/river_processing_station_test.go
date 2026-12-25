package save

import (
	r "cozyfarm.local/golang/internal/world/river"
	"path/filepath"
	"testing"
)

func TestTimedStationSaveLoadAndCollectOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "river.json")
	s := r.New()
	s.Stock[r.Mill] = 1
	i := -1
	for row := 53; row <= 76 && i < 0; row++ {
		for col := 72; col <= 121; col++ {
			o := r.Object{Kind: r.Mill, Foot: r.At(row, col)}
			if !s.Fits(o.Door().Center()) || s.Place(o, -1, false) != "" || s.Place(o, -1, true) != "" {
				continue
			}
			i = s.Index(o.Foot)
			s.Player = o.Door().Center()
			break
		}
	}
	if i < 0 {
		t.Fatal("no valid mill")
	}
	foot := s.Objects[i].Foot
	s.Economy.Bag[r.ProduceItem(r.CropApple)] = 2
	s.Minutes = r.Day + 359
	ticket, err := s.PreviewStationStart(i, 1, r.CropApple, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitStationStart(i, ticket); err != nil {
		t.Fatal(err)
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	i = s.Index(foot)
	jobs := s.ProcessingJobs(i)
	if len(jobs) != 1 || s.NextProcessingStationID != 1 || jobs[0].ReadyMinute != r.Day+404 || s.BagQty(r.ProduceItem(r.CropApple)) != 0 || s.BagQty(r.FruitJuiceItem) != 0 {
		t.Fatal(jobs)
	}
	s.Advance(45)
	collect, err := s.PreviewStationCollect(i, jobs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CommitStationCollect(i, collect); err != nil {
		t.Fatal(err)
	}
	if err = SaveRiver(path, s); err != nil {
		t.Fatal(err)
	}
	s, err = OpenRiver(path)
	if err != nil {
		t.Fatal(err)
	}
	i = s.Index(foot)
	if len(s.ProcessingJobs(i)) != 0 || s.BagQty(r.FruitJuiceItem) != 1 || s.Economy.TransactionSeq != 2 {
		t.Fatal("save replay/output")
	}
	if _, err = s.CommitStationCollect(i, collect); err == nil {
		t.Fatal("replay")
	}
}
