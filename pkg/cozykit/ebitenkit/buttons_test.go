package ebitenkit

import (
	"image"
	"testing"

	"cozyfarm.local/golang/pkg/cozykit/ui"
)

func TestButtons(t *testing.T) {
	b := Buttons{Row: ui.CenteredRow(22, 0, 2, 10, 10, 2)}
	for i, in := range []ButtonInput{
		{Step: -1, Confirm: true}, {Press: true}, {Cursor: image.Pt(10, 2), Release: true}, {Press: true}, {Cancel: true}, {Release: true}, {Press: true}, {Cursor: image.Pt(9, 9), Release: true},
	} {
		if got := b.Update(in); got != []int{1, -1, -1, -1, -1, -1, -1, 0}[i] {
			t.Fatal(i, got)
		}
	}
}

func BenchmarkE10(b *testing.B) {
	row := Buttons{Row: ui.CenteredRow(800, 0, 8, 80, 60, 4)}
	for b.Loop() {
		row.Update(ButtonInput{Press: true, Cursor: image.Pt(100, 3)})
		row.Update(ButtonInput{Release: true, Cursor: image.Pt(100, 3)})
	}
}
