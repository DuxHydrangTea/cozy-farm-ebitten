package originalui

import (
	"image"
	"image/color"
	"reflect"
	"sync"
	"testing"
)

func TestAllReviewedIcons(t *testing.T) {
	if err := Validate(); err != nil {
		t.Fatal(err)
	}
	want := []string{"resident_order", "collection_journal", "affinity_gift", "kitchen_recipe", "market_stall", "milestone_reward"}
	if !reflect.DeepEqual(Names(), want) {
		t.Fatalf("keys %v", Names())
	}
	n := Names()
	n[0] = "bad"
	if !reflect.DeepEqual(Names(), want) {
		t.Fatal("key list mutated")
	}
	for _, k := range want {
		im, err := Load(k)
		if err != nil {
			t.Fatal(err)
		}
		again, err := Load(k)
		if err != nil || again != im {
			t.Fatalf("cache %s", k)
		}
		if im.Bounds() != image.Rect(0, 0, 16, 16) {
			t.Fatal(im.Bounds())
		}
		if _, ok := im.(interface{ Set(int, int, color.Color) }); ok {
			t.Fatal("unexpected mutation API")
		}
		if _, ok := im.(interface {
			SubImage(image.Rectangle) image.Image
		}); ok {
			t.Fatal("mutable sub-image exposed")
		}
		if _, _, _, a := im.At(-1, 0).RGBA(); a != 0 {
			t.Fatal("out of bounds")
		}
	}
	for _, k := range []string{"", "../resident_order", "resident_order.png", "RESIDENT_ORDER"} {
		if _, err := Load(k); err == nil {
			t.Fatalf("accepted %q", k)
		}
	}
}

func TestConcurrentLoad(t *testing.T) {
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, k := range Names() {
				if _, err := Load(k); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
}
