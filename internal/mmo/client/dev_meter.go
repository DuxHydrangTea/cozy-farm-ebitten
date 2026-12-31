//go:build cozydev && !js

package client

import (
	"io"
	"net/http"
	"time"

	d "cozyfarm.local/golang/pkg/cozykit/diagnostics"
)

// Observe chỉ gắn trước khi có request đầu tiên.
func (h *HTTP) Observe(m *d.Meter) {
	h.http.Transport = measuredTransport{h.http.Transport, m}
}

type measuredTransport struct {
	base http.RoundTripper
	m    *d.Meter
}

func (t measuredTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	start := time.Now()
	res, err := t.base.RoundTrip(r)
	status := 0
	if res != nil {
		status = res.StatusCode
	}
	t.m.Headers(status, time.Since(start))
	t.m.Bytes(false, true, int(r.ContentLength))
	if res != nil && res.Body != nil {
		if status == http.StatusSwitchingProtocols {
			if rw, ok := res.Body.(io.ReadWriteCloser); ok {
				res.Body = &wsCounter{rw, t.m}
			}
		} else {
			res.Body = &bodyCounter{res.Body, t.m}
		}
	}
	return res, err
}

func (t measuredTransport) CloseIdleConnections() {
	if c, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

type bodyCounter struct {
	io.ReadCloser
	m *d.Meter
}

func (b *bodyCounter) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.m.Bytes(false, false, n)
	return n, err
}

type wsCounter struct {
	io.ReadWriteCloser
	m *d.Meter
}

func (w *wsCounter) Read(p []byte) (int, error) {
	n, err := w.ReadWriteCloser.Read(p)
	w.m.Bytes(true, false, n)
	return n, err
}

func (w *wsCounter) Write(p []byte) (int, error) {
	n, err := w.ReadWriteCloser.Write(p)
	w.m.Bytes(true, true, n)
	return n, err
}
