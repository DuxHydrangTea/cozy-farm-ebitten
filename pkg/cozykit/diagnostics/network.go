package diagnostics

import (
	"sync"
	"time"
)

type NetworkInfo struct {
	Predicted  bool    `json:"predicted_last_draw"`
	Requests   uint64  `json:"http_requests"`
	Errors     uint64  `json:"http_errors"`
	LastStatus int     `json:"last_status"`
	HeaderUS   int64   `json:"header_us"`
	JitterUS   int64   `json:"header_delta_us"`
	Upgrades   uint64  `json:"ws_upgrades"`
	HTTPIn     uint64  `json:"http_body_in"`
	HTTPOut    uint64  `json:"http_body_out"`
	WSIn       uint64  `json:"ws_bytes_in"`
	WSOut      uint64  `json:"ws_bytes_out"`
	Pending    bool    `json:"pending"`
	Command    bool    `json:"command_busy"`
	Link       bool    `json:"socket_present"`
	ServerTick uint64  `json:"server_tick"`
	Ack        uint64  `json:"ack_seq"`
	VisualGap  float64 `json:"visual_gap"`
}

// Meter chỉ nhận số đếm, không nhận URL, tiêu đề, token hay dữ liệu gói tin.
type Meter struct {
	mu sync.Mutex
	n  NetworkInfo
}

func (m *Meter) Headers(status int, elapsed time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := &m.n
	us := elapsed.Microseconds()
	if v.Requests != 0 {
		v.JitterUS = max(us, v.HeaderUS) - min(us, v.HeaderUS)
	}
	v.HeaderUS = us
	v.Requests++
	v.LastStatus = status
	if status == 0 || status >= 400 {
		v.Errors++
	}
	if status == 101 {
		v.Upgrades++
	}
}

func (m *Meter) Bytes(ws, out bool, n int) {
	if n <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	v := uint64(n)
	switch {
	case ws && out:
		m.n.WSOut += v
	case ws:
		m.n.WSIn += v
	case out:
		m.n.HTTPOut += v
	default:
		m.n.HTTPIn += v
	}
}

func (m *Meter) Snapshot() NetworkInfo { m.mu.Lock(); defer m.mu.Unlock(); return m.n }
