package diagnostics

import "log/slog"

type Event struct {
	Sequence uint64 `json:"seq"`
	Tick     int    `json:"tick"`
	Name     string `json:"event"`
	Before   string `json:"before,omitempty"`
	After    string `json:"after,omitempty"`
	Value    int64  `json:"value"`
}
type TimelineInfo struct {
	ring     Ring[Event]
	seq      uint64
	log      *Log
	player   PlayerInfo
	net      NetworkInfo
	revision int64
}

func NewTimeline(capacity int, l *Log) *TimelineInfo {
	return &TimelineInfo{ring: NewRing[Event](capacity), log: l}
}

func (t *TimelineInfo) Recent(dst []Event) []Event { return t.ring.AppendTo(dst) }

func (t *TimelineInfo) emit(tick int, c Code, from, to string, n int64) {
	t.seq++
	t.ring.Push(Event{t.seq, tick, c.String(), from, to, n})
	level := slog.LevelInfo
	if c == PrimaryInput || c == InteractInput {
		level = slog.LevelDebug
	}
	if c == FrameSlow || c == TransportFailure {
		level = slog.LevelWarn
	}
	if c == Fault {
		level = slog.LevelError
	}
	t.log.Write(tick, level, c, n)
}

// Mark chỉ ghi mã sự kiện đã biết và một giá trị số.
func (t *TimelineInfo) Mark(tick int, c Code, value int64) { t.emit(tick, c, "", "", value) }

// Observe ghi chênh lệch cuối tick. Không suy diễn command thành công từ việc hết chờ.
func (t *TimelineInfo) Observe(tick int, p PlayerInfo, v NetworkInfo, revision int64) {
	if t.player.Scene != p.Scene {
		t.emit(tick, SceneChanged, t.player.Scene, p.Scene, 0)
	}
	if t.player.Action != p.Action {
		t.emit(tick, StateChanged, t.player.Action, p.Action, 0)
	}
	if v.Pending != t.net.Pending {
		if v.Pending {
			t.Mark(tick, RequestStarted, 1)
		} else {
			t.Mark(tick, RequestEnded, 0)
		}
	}
	if v.Errors > t.net.Errors {
		t.Mark(tick, TransportFailure, int64(v.Errors-t.net.Errors))
	}
	if v.Command != t.net.Command {
		var flag int64
		if v.Command {
			flag = 1
		}
		t.Mark(tick, CommandBusy, flag)
	}
	if v.Link != t.net.Link {
		var n int64
		if v.Link {
			n = 1
		}
		t.Mark(tick, LinkChanged, n)
	}
	if revision != t.revision {
		t.Mark(tick, RevisionChanged, revision)
	}
	t.player = p
	t.net = v
	t.revision = revision
}
