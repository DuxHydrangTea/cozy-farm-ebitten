package diagnostics

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"
)

// Report là hợp đồng chỉ đọc. Không sao chép đối tượng của game vào báo cáo.
type Report struct {
	Schema      string          `json:"schema"`
	At          time.Time       `json:"at_utc"`
	Reason      string          `json:"reason"`
	Tick        int             `json:"tick"`
	Player      PlayerInfo      `json:"player"`
	World       WorldInfo       `json:"world"`
	Net         NetworkInfo     `json:"network"`
	Perf        PerformanceInfo `json:"performance"`
	Events      []Event         `json:"timeline"`
	Recent      []Record        `json:"logs"`
	Dropped     uint64          `json:"log_dropped"`
	Failures    uint64          `json:"log_errors"`
	Skipped     uint64          `json:"snapshot_skipped"`
	WriteErrors uint64          `json:"snapshot_errors"`
	Stack       []string        `json:"stack,omitempty"`
}

func (r Report) Validate() error {
	if r.Schema != Schema || r.Tick < 0 || r.At.IsZero() {
		return errors.New("invalid schema, time or tick")
	}
	switch r.Reason {
	case "periodic", "manual", "stop", "error", "panic":
	default:
		return errors.New("unknown reason")
	}
	for i, e := range r.Events {
		if e.Tick > r.Tick || e.Tick < 0 || e.Sequence == 0 || i > 0 && (e.Sequence != r.Events[i-1].Sequence+1 || e.Tick < r.Events[i-1].Tick) {
			return errors.New("invalid timeline order")
		}
	}
	return nil
}

// Frames bỏ đường dẫn, giá trị panic và đối số hàm.
func Frames() []string {
	var pcs [32]uintptr
	n := runtime.Callers(2, pcs[:])
	it := runtime.CallersFrames(pcs[:n])
	var lines []string
	for {
		f, more := it.Next()
		lines = append(lines, fmt.Sprintf("%s:%d", f.Function, f.Line))
		if !more {
			break
		}
	}
	return lines
}

type Exporter struct {
	dir               string
	jobs              chan Report
	done              chan struct{}
	skipped, failures atomic.Uint64
}

// NewExporter dùng một thư mục riêng cho mỗi lần chạy.
func NewExporter(dir string) *Exporter {
	e := &Exporter{dir: dir, jobs: make(chan Report, 2), done: make(chan struct{})}
	go func() {
		defer close(e.done)
		for r := range e.jobs {
			if err := e.write(r); err != nil {
				e.failures.Add(1)
			}
		}
	}()
	return e
}

func (e *Exporter) write(r Report) error {
	if err := r.Validate(); err != nil {
		return err
	}
	name := "latest.json"
	switch r.Reason {
	case "manual":
		name = "manual.json"
	case "panic", "error":
		name = "crash.json"
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	path := filepath.Join(e.dir, name)
	tmp := path + ".part"
	if err = os.WriteFile(tmp, append(b, 10), 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Try chuyển quyền sở hữu các slice cho worker, không chặn game.
func (e *Exporter) Try(r Report) bool {
	select {
	case e.jobs <- r:
		return true
	default:
		e.skipped.Add(1)
		return false
	}
}

func (e *Exporter) Stats() (uint64, uint64) { return e.skipped.Load(), e.failures.Load() }

// Finish gọi đúng một lần sau khi ngừng Try, chờ ghi xong bản cuối.
func (e *Exporter) Finish(r Report) error {
	e.jobs <- r
	close(e.jobs)
	<-e.done
	if e.failures.Load() != 0 {
		return errors.New("diagnostic export failed")
	}
	return nil
}
