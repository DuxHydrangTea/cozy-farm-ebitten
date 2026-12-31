package ebitenkit

import (
	"errors"
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

type fakeVoice struct {
	busy, closed bool
	volume       float64
	err          error
}

func (v *fakeVoice) Play() { v.busy = true }

func (v *fakeVoice) IsPlaying() bool { return v.busy }

func (v *fakeVoice) Rewind() error { return v.err }

func (v *fakeVoice) SetVolume(x float64) { v.volume = x }

func (v *fakeVoice) PauseAndStopReading() { v.closed = true }

func TestSound(t *testing.T) {
	a, b := &fakeVoice{}, &fakeVoice{}
	s := Sound{[]voice{a, b}}
	for i, vol := range []float64{0, 2, .5, 1} {
		if ok, err := s.Play(vol); err != nil || ok != (i == 1 || i == 2) {
			t.Fatal(i)
		}
	}
	if a.volume != 1 || b.volume != .5 {
		t.Fatal(a, b)
	}
	a.busy = false
	a.err = errors.New("rewind")
	if ok, err := s.Play(1); err != a.err || ok {
		t.Fatal(err)
	}
	s.Close()
	s.Close()
	if !a.closed || !b.closed || len(s.voices) != 0 {
		t.Fatal("close")
	}
}

func TestImages(t *testing.T) {
	var a Images
	n := 0
	load := func(string) (*ebiten.Image, error) {
		n++
		if n == 1 {
			return nil, errors.New("missing")
		}
		return ebiten.NewImage(2, 2), nil
	}
	if _, err := a.Get("a", load); err == nil {
		t.Fatal("missing")
	}
	one, _ := a.Get("a", load)
	two, _ := a.Get("a", load)
	if one == nil || one != two || n != 2 {
		t.Fatal(n)
	}
	a.Clear()
	a.Clear()
	if len(a.byName) != 0 {
		t.Fatal("clear")
	}
}

func BenchmarkE11(b *testing.B) {
	v := &fakeVoice{}
	s := Sound{[]voice{&fakeVoice{busy: true}, v}}
	for b.Loop() {
		v.busy = false
		s.Play(.8)
	}
}
