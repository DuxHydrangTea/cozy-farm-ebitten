package ebitenkit

import (
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

func TestActions(t *testing.T) {
	a := &Action{Binding: Binding{Keys: []ebiten.Key{ebiten.KeySpace}, Buttons: []ebiten.StandardGamepadButton{ebiten.StandardGamepadButtonRightBottom}}}
	m := Actions{"use": a}
	for i, mask := range []int{0, 1, 3, 2, 0, 2, 2, 2, 0, 2} {
		m.Sample(i != 6, func(b Binding) bool { return len(b.Keys) > 0 && mask&1 != 0 || len(b.Buttons) > 0 && mask&2 != 0 })
		if a.Pressed() != (i == 1 || i == 5 || i == 9) || a.Released != (i == 4) {
			t.Fatal(i, *a)
		}
	}
}

func BenchmarkE05(b *testing.B) {
	m := Actions{"left": {}, "right": {}, "use": {}, "cancel": {}}
	for b.Loop() {
		m.Sample(true, func(Binding) bool { return true })
	}
}
