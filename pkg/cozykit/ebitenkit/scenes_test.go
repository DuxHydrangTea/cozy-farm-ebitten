package ebitenkit

import (
	"testing"

	"github.com/hajimehoshi/ebiten/v2"
)

type sceneLog struct {
	name string
	log  *string
}

func (s sceneLog) Enter() { *s.log += "+" + s.name }

func (s sceneLog) Exit() { *s.log += "-" + s.name }

func (s sceneLog) Suspend() { *s.log += "~" + s.name }

func (s sceneLog) Resume() { *s.log += "!" + s.name }

func (s sceneLog) Draw(*ebiten.Image) { *s.log += s.name }

func (s sceneLog) Update() error {
	if s.log != nil {
		*s.log += "u" + s.name
	}
	return nil
}

func TestModal(t *testing.T) {
	var s Scenes
	var log string
	s.Push(sceneLog{"a", &log})
	s.Push(sceneLog{"b", &log})
	if err := s.Update(); err != nil {
		t.Fatal(err)
	}
	s.Draw(nil)
	s.Replace(sceneLog{"c", &log})
	s.Pop()
	s.Pop()
	if s.Pop() || s.Update() != ebiten.Termination || log != "+a~a+bubab-b+c-c!a-a" {
		t.Fatal(log)
	}
}

func BenchmarkE06(b *testing.B) {
	s := Scenes{stack: []Scene{sceneLog{}, sceneLog{}}}
	for b.Loop() {
		s.Update()
	}
}
