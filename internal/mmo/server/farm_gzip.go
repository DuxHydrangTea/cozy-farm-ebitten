package server

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

const farmGzipThreshold = 4096

var farmGzipWriters = sync.Pool{New: func() any {
	// BestSpeed is a fixed valid level. The pooled writer never retains a
	// response writer after returning to the pool.
	w, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
	return w
}}

// gzipAccepted requires an explicit, positive gzip coding. Unknown/malformed
// quality values, duplicate gzip codings and q=0 conservatively use identity.
// An unrelated wildcard is not enough to opt a legacy client into gzip.
func gzipAccepted(h http.Header) bool {
	found := false
	for _, field := range h.Values("Accept-Encoding") {
		for _, entry := range strings.Split(field, ",") {
			name, tail, parameter := strings.Cut(entry, ";")
			if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
				continue
			}
			if found {
				return false
			}
			found = true
			if !parameter {
				continue
			}
			key, value, ok := strings.Cut(strings.TrimSpace(tail), "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(key), "q") || !positiveGzipQuality(strings.TrimSpace(value)) {
				return false
			}
		}
	}
	return found
}

// RFC qvalues are 0 or 1, with at most three decimal digits. In particular,
// NaN, scientific notation and out-of-range values cannot opt in.
func positiveGzipQuality(q string) bool {
	if len(q) == 0 || len(q) > 5 || q[0] != '0' && q[0] != '1' {
		return false
	}
	if len(q) == 1 {
		return q == "1"
	}
	if q[1] != '.' {
		return false
	}
	positive := q[0] == '1'
	for i := 2; i < len(q); i++ {
		if q[i] < '0' || q[i] > '9' || q[0] == '1' && q[i] != '0' {
			return false
		}
		positive = positive || q[i] != '0'
	}
	return positive
}

// writeFarmSnapshot is only called for a fully validated successful GET farm
// response after its account gate has been released. It never compresses auth
// replies, command receipts, error envelopes or the small unchanged union.
func writeFarmSnapshot(w http.ResponseWriter, r *http.Request, v protocol.FarmResponse) {
	b, err := json.Marshal(v)
	if err != nil {
		writeError(w, protocol.CodeInternal)
		return
	}
	writeFarmBytes(w, r, b)
}
func writeFarmBytes(w http.ResponseWriter, r *http.Request, b []byte) {
	w.Header().Add("Vary", "Accept-Encoding")
	if len(b) < farmGzipThreshold || !gzipAccepted(r.Header) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(b)
		return
	}
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Del("Content-Length")
	w.WriteHeader(http.StatusOK)
	z := farmGzipWriters.Get().(*gzip.Writer)
	z.Reset(w)
	defer func() { z.Reset(io.Discard); farmGzipWriters.Put(z) }()
	_, _ = z.Write(b)
	_ = z.Close()
}
