//go:build cozydev && !js

package desktop

import "testing"

func TestDevPlayer(t *testing.T) {
	var g mmoShell
	if g.devPlayer().Scene != "login" {
		t.Fatal("login")
	}
	g.auth.AccessToken = "placeholder"
	g.player.Current.action = playerFishing
	g.movement.hasPose = true
	g.movement.pose.X = 18
	if v := g.devPlayer(); v.X != 18 || v.Scene != "farm" || v.Action != "fishing" {
		t.Fatal(v)
	}
	g.town.mode = "town"
	g.town.hasFrame = true
	g.town.frame.Self.X = 7
	if v := g.devPlayer(); v.X != 7 || v.Scene != "town" {
		t.Fatal(v)
	}
	g.town.mode = ""
	g.indoor.mode = "room"
	if v := g.devPlayer(); v.PoseValid || v.Scene != "indoor" {
		t.Fatal(v)
	}
}

func BenchmarkE23(b *testing.B) {
	var g mmoShell
	g.auth.AccessToken = "placeholder"
	for b.Loop() {
		g.devPlayer()
	}
}
