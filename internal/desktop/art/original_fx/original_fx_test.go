package originalfx

import (
	"image"
	"reflect"
	"sync"
	"testing"
)

func TestReviewedEffectMetadataAndFrames(t *testing.T) {
	if err := Validate(); err != nil {
		t.Fatal(err)
	}
	want := []Spec{
		{"hoe_crumbs", 5, 6, 30, image.Pt(8, 13), false},
		{"forge_sparks", 5, 6, 30, image.Pt(8, 12), false},
		{"cooking_steam", 5, 9, 45, image.Pt(8, 14), true},
		{"discovery_twinkle", 5, 6, 30, image.Pt(8, 8), false},
	}
	keys := Names()
	if len(keys) != len(want) {
		t.Fatal(keys)
	}
	for i, s := range want {
		if keys[i] != s.Name {
			t.Fatal(keys)
		}
		fx, err := Load(s.Name)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(fx.Spec(), s) {
			t.Fatalf("%s spec %#v", s.Name, fx.Spec())
		}
		static := fx.Reduced()
		if static.Bounds() != image.Rect(0, 0, 16, 16) {
			t.Fatal(static.Bounds())
		}
		again, err := Load(s.Name)
		if err != nil || again.Reduced() != static {
			t.Fatalf("cache %s", s.Name)
		}
		for n := 0; n < s.Frames; n++ {
			im, err := fx.Frame(n)
			if err != nil {
				t.Fatal(err)
			}
			if im.Bounds() != image.Rect(0, 0, 16, 16) {
				t.Fatal(im.Bounds())
			}
			same, _ := again.Frame(n)
			if same != im {
				t.Fatal("frame cache")
			}
			if (static == im) != (s.Name == "cooking_steam" && n == 0) {
				t.Fatalf("unexpected static alias: %s frame %d", s.Name, n)
			}
			if _, ok := im.(interface {
				SubImage(image.Rectangle) image.Image
			}); ok {
				t.Fatal("mutable sub-image exposed")
			}
		}
		for _, n := range []int{-1, 5, 1000} {
			if _, err := fx.Frame(n); err == nil {
				t.Fatalf("accepted invalid frame %d", n)
			}
		}
		fx = Effect{}
		if again.Spec() != s {
			t.Fatal("cache mutated")
		}
	}
	keys[0] = "bad"
	if Names()[0] != "hoe_crumbs" {
		t.Fatal("key list mutated")
	}
	for _, k := range []string{"", "../hoe_crumbs", "hoe_crumbs_strip.png"} {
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
