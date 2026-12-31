// Package diagnostics cung cấp dữ liệu chẩn đoán có giới hạn cho game và công cụ đọc.
package diagnostics

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

const Schema = "cozykit.devtools/v1"

// Code giới hạn nội dung log. Không chuyển text từ người chơi hoặc server vào đây.
type Code uint8

const (
	Started Code = iota
	Stopped
	StateChanged
	SceneChanged
	RequestStarted
	RequestEnded
	RevisionChanged
	LinkChanged
	FrameSlow
	Fault
	PrimaryInput
	InteractInput
	CommandBusy
	TransportFailure
)

var codes = [...]string{"session.start", "session.stop", "player.state", "world.scene", "network.pending", "network.complete", "world.revision", "network.link", "performance.slow", "runtime.fault", "input.primary", "input.interact", "network.command_busy", "network.failure"}

func (c Code) String() string {
	if int(c) >= len(codes) {
		return "unknown"
	}
	return codes[c]
}

type Record struct {
	Tick  int        `json:"tick"`
	Level slog.Level `json:"level"`
	Event string     `json:"event"`
	Value int64      `json:"value"`
}

type Ring[T any] struct {
	items       []T
	next, count int
}

func NewRing[T any](n int) Ring[T] { return Ring[T]{items: make([]T, max(1, n))} }

func (r *Ring[T]) Push(v T) {
	r.items[r.next] = v
	r.next = (r.next + 1) % len(r.items)
	r.count = min(r.count+1, len(r.items))
}

func (r *Ring[T]) Clear() { clear(r.items); r.next = 0; r.count = 0 }

// AppendTo sao chép từ cũ tới mới. Ring thuộc về một luồng.
func (r *Ring[T]) AppendTo(dst []T) []T {
	i := (r.next + len(r.items) - r.count) % len(r.items)
	n := min(len(r.items)-i, r.count)
	dst = append(dst, r.items[i:i+n]...)
	return append(dst, r.items[:r.count-n]...)
}

// Log không chờ đĩa khi ghi. Close chỉ gọi khi kết thúc phiên.
type Log struct {
	mu       sync.Mutex
	history  Ring[Record]
	queue    chan Record
	done     chan struct{}
	level    slog.Level
	closed   bool
	dropped  atomic.Uint64
	failures atomic.Uint64
}

func NewLog(capacity int) *Log { return &Log{history: NewRing[Record](capacity)} }

func (l *Log) SetLevel(v slog.Level) { l.mu.Lock(); l.level = v; l.mu.Unlock() }

func (l *Log) Recent(dst []Record) []Record {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.history.AppendTo(dst)
}

func (l *Log) Clear() { l.mu.Lock(); l.history.Clear(); l.mu.Unlock() }

func (l *Log) Dropped() uint64 { return l.dropped.Load() }

func (l *Log) Failures() uint64 { return l.failures.Load() }

func (l *Log) Write(tick int, level slog.Level, code Code, value int64) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || level < l.level {
		return
	}
	v := Record{tick, level, code.String(), value}
	l.history.Push(v)
	if l.queue != nil {
		select {
		case l.queue <- v:
		default:
			l.dropped.Add(1)
		}
	}
}

func (l *Log) Close() {
	l.mu.Lock()
	if !l.closed && l.queue != nil {
		close(l.queue)
	}
	l.closed = true
	done := l.done
	l.mu.Unlock()
	if done != nil {
		<-done
	}
}

// OpenLog ghi vào đường dẫn riêng của phiên, giữ một bản .1.
func OpenLog(path string, capacity int, limit int64) (*Log, error) {
	if limit < 256 {
		return nil, errors.New("log limit below 256 bytes")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	l := NewLog(capacity)
	l.queue = make(chan Record, cap(l.history.items))
	l.done = make(chan struct{})
	go func() {
		defer close(l.done)
		w := &rotator{path: path, file: f, limit: limit}
		h := slog.NewJSONHandler(w, nil)
		for v := range l.queue {
			rec := slog.NewRecord(time.Now().UTC(), v.Level, v.Event, 0)
			rec.AddAttrs(slog.String("schema", Schema), slog.Int("tick", v.Tick), slog.Int64("value", v.Value))
			if err := h.Handle(context.Background(), rec); err != nil {
				l.failures.Add(1)
			}
		}
		if w.file != nil {
			if err := w.file.Close(); err != nil {
				l.failures.Add(1)
			}
		}
	}()
	return l, nil
}

type rotator struct {
	path        string
	file        *os.File
	limit, size int64
}

func (w *rotator) Write(p []byte) (int, error) {
	if w.file == nil {
		return 0, os.ErrClosed
	}
	if int64(len(p)) > w.limit {
		return 0, errors.New("oversized record")
	}
	if w.size+int64(len(p)) > w.limit {
		err := w.file.Close()
		w.file = nil
		if err != nil {
			return 0, err
		}
		if err = os.Rename(w.path, w.path+".1"); err != nil {
			return 0, err
		}
		w.file, err = os.OpenFile(w.path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return 0, err
		}
		w.size = 0
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}
