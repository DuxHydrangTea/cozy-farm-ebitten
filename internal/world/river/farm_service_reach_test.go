package river

import (
	"testing"

	"cozyfarm.local/golang/internal/world"
)

func TestFarmServiceAtDoorRequiresSweep(t *testing.T) {
	s := cleanPastureFixture(t)
	s.Stock[Glass], s.Stock[Fence] = 1, 1
	o := Object{Kind: Glass, Foot: At(90, 130)}
	if err := s.Place(o, -1, true); err != "" {
		t.Fatal(err)
	}
	i := s.Index(o.Foot)
	d := o.Door()
	s.Player = d.Center().Add(world.Vec{X: 24})
	if !s.Fits(s.Player) || !s.Fits(d.Center()) || !s.FarmServiceAtDoor(i) {
		t.Fatal("missing valid starting sweep")
	}
	if err := s.Place(Object{Kind: Fence, Foot: d.Add(0, 1)}, -1, true); err != "" {
		t.Fatal(err)
	}
	if !s.Fits(s.Player) || !s.Fits(d.Center()) || s.FarmServiceAtDoor(i) {
		t.Fatal("individually free endpoints bypassed intervening fence")
	}
	if !s.Remove(s.Index(d.Add(0, 1))) || !s.FarmServiceAtDoor(i) {
		t.Fatal("clear reach not restored")
	}
	s.Player = d.Center().Add(world.Vec{X: 26})
	if s.FarmServiceAtDoor(i) {
		t.Fatal("beyond service range")
	}
}
