package desktop

import (
	r "cozyfarm.local/golang/internal/world/river"
	"testing"
)

func TestRiverToolIconContext(t *testing.T) {
	g := riverGame{s: r.New(), aim: r.At(58, 95)}
	g.s.SelectedCrop = r.CropCarrot
	g.s.Fields[g.aim.ID()] = r.Plot{Planted: true, Crop: r.CropTomato}
	if key, crop := g.toolIcon(r.Sow); key != "" || crop != r.CropCarrot {
		t.Fatal("seed changed with target")
	}
	if key, crop := g.toolIcon(r.Reap); key != "" || crop != r.CropTomato {
		t.Fatal("wrong crop preview")
	}
	g.aim = r.At(-1, -1)
	if _, crop := g.toolIcon(r.Reap); crop != r.CropCarrot {
		t.Fatal("missing default produce")
	}
	for tool, want := range map[r.Tool]string{r.Hoe: "hoe", r.Pour: "wateringCan", r.Clear: "axe"} {
		if got, _ := g.toolIcon(tool); got != want {
			t.Fatal(tool, got)
		}
	}
	for _, o := range g.s.Objects {
		if o.Kind == r.Rock {
			g.aim = o.Foot
			if got, _ := g.toolIcon(r.Clear); got != "pickaxe" {
				t.Fatal(got)
			}
			return
		}
	}
	t.Fatal("missing rock fixture")
}
