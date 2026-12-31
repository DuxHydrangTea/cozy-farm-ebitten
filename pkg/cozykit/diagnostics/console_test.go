package diagnostics

import "testing"

func TestConsole(t *testing.T) {
	var m Menu
	l := NewLog(3)
	if m.Run("player.teleport", l) || m.Export {
		t.Fatal("unsafe command")
	}
	for range commands {
		if !m.Run(m.Command(), l) {
			t.Fatal(m.Command())
		}
		m.Select()
	}
	if !m.Export || m.Selected != 0 {
		t.Fatal(m)
	}
}

func BenchmarkE21(b *testing.B) {
	var m Menu
	for b.Loop() {
		m.Run("player.inspect", nil)
	}
}
