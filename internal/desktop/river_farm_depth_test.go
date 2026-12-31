package desktop

import (
	"math/rand"
	"reflect"
	"sort"
	"testing"

	r "cozyfarm.local/golang/internal/world/river"
)

// Independent pre-P3-C oracle: use the original crop iteration, capture
// snapshots in a callback each and stable-sort the complete queue at once.
func legacyFarmCropDepth(fields map[int]r.Plot, ox, oy, width, height int, draw func(riverFarmCropLayer)) []riverFarmDepthLayer {
	layers := make([]riverFarmDepthLayer, 0, 128)
	for row := oy / 16; row <= min(r.Rows-1, (oy+height+64)/16); row++ {
		for col := max(0, (ox-32)/16); col <= min(r.Cols-1, (ox+width+32)/16); col++ {
			p := r.At(row, col)
			f := fields[p.ID()]
			if f.Bare || !f.Planted {
				continue
			}
			layers = append(layers, riverFarmDepthLayer{foot: row*16 + 12, draw: func() { draw(riverFarmCropLayer{p, f}) }})
		}
	}
	return layers
}

func TestRiverFarmDepthStableCropMerge(t *testing.T) {
	var s = r.New()
	// Fill deterministic synthetic cells; mix all visibility states. The
	// renderer only requires the plot map and view, not a persisted save.
	for row := 0; row < r.Rows; row++ {
		for col := 0; col < r.Cols; col++ {
			p := r.At(row, col)
			if (row+col)%5 == 0 {
				continue
			}
			s.Fields[p.ID()] = r.Plot{Crop: r.CropWheat, Growth: float64((row+col)%5) / 4, Moist: 100, Planted: (row*3+col)%7 != 0, Bare: (row+col*2)%13 == 0}
		}
	}
	type mark struct {
		crop   riverFarmCropLayer
		object int
	}
	rng := rand.New(rand.NewSource(43))
	camera := [][2]int{{0, 0}, {0, 1688}, {2560, 0}, {2560, 1688}, {1312, 768}, {1313, 769}, {1471, 914}}
	for range 45 {
		camera = append(camera, [2]int{rng.Intn(2561), rng.Intn(1689)})
	}
	scratch := make([]riverFarmCropLayer, 0, riverFarmCropScratchMax)
	for i, cam := range camera {
		ox, oy := cam[0], cam[1]
		var want, got []mark
		legacy := legacyFarmCropDepth(s.Fields, ox, oy, 640, 360, func(c riverFarmCropLayer) { want = append(want, mark{crop: c, object: -1}) })
		// Equal feet, negative/zero, before-first and after-last crop;
		// preserve insertion order even when noncrop entries arrive unsorted.
		var other []riverFarmDepthLayer
		for j := 0; j < 100; j++ {
			foot := rng.Intn(650) + oy - 140
			if j%3 == 0 {
				foot = (oy/16+rng.Intn(28))*16 + 12
			}
			if j == 0 {
				foot = -1
			}
			if j == 1 {
				foot = 10_000
			}
			legacy = append(legacy, riverFarmDepthLayer{foot: foot, draw: func() { want = append(want, mark{object: j}) }})
			other = append(other, riverFarmDepthLayer{foot: foot, draw: func() { got = append(got, mark{object: j}) }})
		}
		sort.SliceStable(legacy, func(i, j int) bool { return legacy[i].foot < legacy[j].foot })
		for _, z := range legacy {
			z.draw()
		}
		crops := collectRiverFarmCrops(scratch[:0], s.Fields, ox, oy, 640, 360)
		if cap(crops) != riverFarmCropScratchMax {
			t.Fatalf("camera %d grew scratch cap %d", i, cap(crops))
		}
		// Both queues must snapshot the plot at enqueue, not at draw time.
		if len(crops) != 0 {
			first := crops[0]
			s.Fields[first.cell.ID()] = r.Plot{Bare: true}
			if crops[0] != first {
				t.Fatal("crop references mutable world")
			}
			s.Fields[first.cell.ID()] = first.plot
		}
		drawRiverFarmDepth(crops, other, func(c riverFarmCropLayer) { got = append(got, mark{crop: c, object: -1}) })
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("camera %d %v depth order or crop snapshot changed (%d != %d entries)", i, cam, len(got), len(want))
		}
		clear(crops)
		for _, c := range crops {
			if c != (riverFarmCropLayer{}) {
				t.Fatal("scratch retained a crop")
			}
		}
	}
	t.Logf("%d viewports exact complete stable order, equal depths and snapshot witness; bounded scratch %d entries/%d bytes", len(camera), cap(scratch), uintptr(cap(scratch))*reflect.TypeOf(riverFarmCropLayer{}).Size())
}

var farmDepthBenchSink float64

// Measure only the queue collection and ordering, not GPU submission. The
// actual view has 8,500 occupied field-map entries on a deterministic area.
func BenchmarkRiverFarmCropDepth(b *testing.B) {
	fields := make(map[int]r.Plot, 8500)
	for row := 22; row < 107 && len(fields) < 8500; row++ {
		for col := 44; col < 144 && len(fields) < 8500; col++ {
			fields[r.At(row, col).ID()] = r.Plot{Crop: r.CropWheat, Growth: 1, Moist: 100, Planted: true}
		}
	}
	ox, oy := 1312, 768
	var others []riverFarmDepthLayer
	for i := 0; i < 160; i++ {
		others = append(others, riverFarmDepthLayer{foot: oy - 50 + (i*137)%600, draw: func() { farmDepthBenchSink += float64(i) }})
	}
	drawCrop := func(c riverFarmCropLayer) {
		farmDepthBenchSink += float64(c.cell.Col*16-ox+8) + float64(c.cell.Row*16-oy+8) + c.plot.Growth
	}
	b.Run("legacy-closures", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			layers := legacyFarmCropDepth(fields, ox, oy, 640, 360, drawCrop)
			layers = append(layers, others...)
			sort.SliceStable(layers, func(i, j int) bool { return layers[i].foot < layers[j].foot })
			for _, z := range layers {
				z.draw()
			}
		}
	})
	b.Run("typed-scratch-stable-merge", func(b *testing.B) {
		scratch := make([]riverFarmCropLayer, 0, riverFarmCropScratchMax)
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			crops := collectRiverFarmCrops(scratch[:0], fields, ox, oy, 640, 360)
			layers := append(make([]riverFarmDepthLayer, 0, 128), others...)
			drawRiverFarmDepth(crops, layers, drawCrop)
			clear(crops)
		}
	})
	// Mirror the warmed gameplay path. Keep the allocating comparison above
	// so a capacity miss in the benchmark fixture remains distinguishable.
	b.Run("warmed-gameplay", func(b *testing.B) {
		scratch := make([]riverFarmCropLayer, 0, riverFarmCropScratchMax)
		layers := make([]riverFarmDepthLayer, 0, len(others))
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			crops := collectRiverFarmCrops(scratch[:0], fields, ox, oy, 640, 360)
			layers = append(layers[:0], others...)
			drawRiverFarmDepth(crops, layers, drawCrop)
			clear(crops)
			clear(layers)
		}
	})
}
