package client

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/protocol"
	"github.com/coder/websocket"
)

const (
	v3DropNone int32 = iota
	v3DropRelease
	v3DropCommit
	v31CorruptDelta
)

type v3ProxyCounts struct {
	mode                                                                 atomic.Int32
	dropped                                                              atomic.Int32
	deltaEvents, corrupted                                               atomic.Int32
	lastDeltaFallback                                                    atomic.Value
	actionHTTP, readHTTP, actionWS, eventWS                              atomic.Int64
	requestHTTPBytes, responseHTTPBytes, requestWSBytes, responseWSBytes atomic.Int64
}
type v3CountWriter struct {
	http.ResponseWriter
	n *atomic.Int64
}

func (w v3CountWriter) Write(p []byte) (int, error) {
	n, e := w.ResponseWriter.Write(p)
	w.n.Add(int64(n))
	return n, e
}
func (w v3CountWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (c *v3ProxyCounts) newProxy(t *testing.T, upstream string, handler http.Handler) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != protocol.RouteFarmWS {
			switch r.URL.Path {
			case protocol.RouteFarmActionArm, protocol.RouteFarmActionRelease, protocol.RouteFarmActionStatus, protocol.RouteFarmActionCancel:
				c.actionHTTP.Add(1)
				if r.ContentLength > 0 {
					c.requestHTTPBytes.Add(r.ContentLength)
				}
				w = v3CountWriter{w, &c.responseHTTPBytes}
			case protocol.RouteFarm:
				c.readHTTP.Add(1)
				w = v3CountWriter{w, &c.responseHTTPBytes}
			}
			handler.ServeHTTP(w, r)
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		options := &websocket.DialOptions{HTTPHeader: http.Header{"Authorization": r.Header.Values("Authorization")}, CompressionMode: websocket.CompressionDisabled}
		if offered := r.Header.Get("Sec-WebSocket-Protocol"); offered != "" {
			for _, s := range strings.Split(offered, ",") {
				options.Subprotocols = append(options.Subprotocols, strings.TrimSpace(s))
			}
		}
		up, resp, e := websocket.Dial(ctx, strings.Replace(upstream, "http://", "ws://", 1)+r.URL.Path, options)
		if e != nil {
			if resp != nil && resp.Body != nil {
				resp.Body.Close()
			}
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		defer up.CloseNow()
		accept := &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled}
		if up.Subprotocol() != "" {
			accept.Subprotocols = []string{up.Subprotocol()}
		}
		down, e := websocket.Accept(w, r, accept)
		if e != nil {
			return
		}
		defer down.CloseNow()
		up.SetReadLimit(protocol.MaxFarmV3EventBytes)
		down.SetReadLimit(protocol.MaxFarmV3ActionBytes)
		done := make(chan struct{})
		go func() {
			defer close(done)
			defer cancel()
			for {
				typ, raw, e := down.Read(ctx)
				if e != nil {
					return
				}
				var envelope struct{ Type, Op string }
				_ = json.Unmarshal(raw, &envelope)
				if envelope.Type == protocol.FarmV3ActionType {
					c.actionWS.Add(1)
					c.requestWSBytes.Add(int64(len(raw)))
					if envelope.Op == "release" && c.mode.CompareAndSwap(v3DropRelease, v3DropNone) {
						c.dropped.Add(1)
						return
					}
				}
				if up.Write(ctx, typ, raw) != nil {
					return
				}
			}
		}()
		defer func() { cancel(); _ = up.CloseNow(); _ = down.CloseNow(); <-done }()
		for {
			typ, raw, e := up.Read(ctx)
			if e != nil {
				return
			}
			var envelope struct{ Type string }
			_ = json.Unmarshal(raw, &envelope)
			switch envelope.Type {
			case protocol.FarmV3AckType, protocol.FarmV3RejectType, protocol.FarmV3UnknownType, protocol.FarmV3CommittedType:
				if envelope.Type == protocol.FarmV3CommittedType && up.Subprotocol() == protocol.FarmCadenceV31Subprotocol {
					v, e := protocol.DecodeFarmV31Event(raw)
					if e == nil {
						if v.PatchMode == "delta_v1" {
							c.deltaEvents.Add(1)
							if c.mode.CompareAndSwap(v31CorruptDelta, v3DropNone) {
								v.ResultViewHash = "sha256:" + strings.Repeat("0", 64)
								raw, _ = json.Marshal(v)
								c.corrupted.Add(1)
							}
						} else {
							c.lastDeltaFallback.Store(v.Reason)
						}
					}
				}
				c.eventWS.Add(1)
				c.responseWSBytes.Add(int64(len(raw)))
				if envelope.Type == protocol.FarmV3CommittedType && c.mode.CompareAndSwap(v3DropCommit, v3DropNone) {
					c.dropped.Add(1)
					return
				}
			}
			if down.Write(ctx, typ, raw) != nil {
				return
			}
		}
	}))
}
func (c *v3ProxyCounts) counts() [8]int64 {
	return [8]int64{c.actionHTTP.Load(), c.readHTTP.Load(), c.actionWS.Load(), c.eventWS.Load(), c.requestHTTPBytes.Load(), c.responseHTTPBytes.Load(), c.requestWSBytes.Load(), c.responseWSBytes.Load()}
}
func v3CountDelta(after, before [8]int64) (out [8]int64) {
	for i := range out {
		out[i] = after[i] - before[i]
	}
	return
}
func v3WaitClosed(t *testing.T, s *FarmSocket) {
	t.Helper()
	select {
	case <-s.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("socket did not close")
	}
}
func v3Reopen(t *testing.T, ctx context.Context, api *HTTP, a Auth, old CadenceLease) (*FarmSocket, CadenceTransport, CadenceLease) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s, e := api.OpenFarmPredictionSocket(ctx, a)
		if e == nil {
			b, e := api.BindFarmActions(s, a)
			l, ok := s.CadenceLease()
			if e == nil && ok && l.Generation != old.Generation {
				t.Cleanup(s.Close)
				return s, b, l
			}
			s.Close()
		}
		if time.Now().After(deadline) {
			t.Fatal("cannot reopen after fault", e)
		}
		time.Sleep(25 * time.Millisecond)
	}
}
func v3VerifyHTTPReplay(t *testing.T, ctx context.Context, b CadenceTransport, l CadenceLease, q protocol.CommandRequest, want []byte) []byte {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		raw, e := b.SendCadence(ctx, CadenceTicket{Operation: CadenceStatus, Intent: q, Lease: l})
		if e == nil {
			if want != nil && !bytes.Equal(raw, want) {
				t.Fatal("receipt replay not byte-exact")
			}
			return raw
		}
		if time.Now().After(deadline) {
			t.Fatal("status recovery", e)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

var _ io.Writer = v3CountWriter{}
