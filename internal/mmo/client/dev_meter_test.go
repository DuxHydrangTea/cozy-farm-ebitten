//go:build cozydev && !js

package client

import (
	"bytes"
	"io"
	"net/http"
	"testing"
	"time"

	d "cozyfarm.local/golang/pkg/cozykit/diagnostics"
)

type devPipe struct{ bytes.Buffer }

func (*devPipe) Close() error { return nil }

type devTransport struct{}

func (devTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 101, Body: &devPipe{}}, nil
}

func TestDevMeter(t *testing.T) {
	var m d.Meter
	tr := measuredTransport{devTransport{}, &m}
	res, err := tr.RoundTrip(&http.Request{})
	if err != nil {
		t.Fatal(err)
	}
	rw := res.Body.(io.ReadWriteCloser)
	_, _ = rw.Write([]byte("sample"))
	p := make([]byte, 6)
	_, _ = io.ReadFull(rw, p)
	m.Headers(500, time.Millisecond)
	m.Headers(200, 3*time.Millisecond)
	v := m.Snapshot()
	if string(p) != "sample" || v.WSIn != 6 || v.WSOut != 6 || v.Upgrades != 1 || v.JitterUS != 2000 || v.Errors != 1 {
		t.Fatal(v)
	}
}

func BenchmarkE25(b *testing.B) {
	var m d.Meter
	for b.Loop() {
		m.Bytes(true, false, 128)
	}
}
