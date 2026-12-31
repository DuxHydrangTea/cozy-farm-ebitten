package diagnostics

import "testing"

func TestTimeline(t *testing.T) {
	tl := NewTimeline(3, nil)
	p := PlayerInfo{Scene: "farm", Action: "idle"}
	tl.Observe(1, p, NetworkInfo{}, 0)
	tl.Observe(2, p, NetworkInfo{}, 0)
	p.Action = "move"
	tl.Observe(3, p, NetworkInfo{Pending: true}, 0)
	v := tl.Recent(nil)
	if len(v) != 3 || v[0].Sequence != 2 || v[1].Tick != 3 || v[1].Before != "idle" || v[1].After != "move" || v[2].Sequence != 4 {
		t.Fatal(v)
	}
	tl.Mark(4, Stopped, 0)
	if v[2].Tick != 3 {
		t.Fatal("alias")
	}
}

func BenchmarkE26(b *testing.B) {
	tl := NewTimeline(128, nil)
	p := PlayerInfo{Scene: "farm", Action: "idle"}
	for b.Loop() {
		tl.Observe(1, p, NetworkInfo{}, 1)
	}
}

func TestTimelineLevels(t *testing.T) {
	l := NewLog(8)
	tl := NewTimeline(8, l)
	tl.Mark(1, PrimaryInput, 1)
	tl.Observe(1, PlayerInfo{}, NetworkInfo{Errors: 2, Command: true}, 0)
	events, logs := tl.Recent(nil), l.Recent(nil)
	if len(events) != 3 || len(logs) != 2 || logs[0].Event != "network.failure" || logs[0].Value != 2 {
		t.Fatal(events, logs)
	}
}
