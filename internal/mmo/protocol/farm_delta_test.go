package protocol

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

func TestFarmDelta(t *testing.T) {
	token := base64.RawURLEncoding.EncodeToString(make([]byte, 32))
	next := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))
	now := time.Unix(100, 0).UTC()
	base := FarmResponse{FarmID: "farm", SchemaVersion: 1, Revision: 1, ServerTime: now, LastSimulatedAt: now}
	base.Snapshot, _ = json.Marshal(struct{ Data string }{string(bytes.Repeat([]byte("a"), 640000))})
	for _, diff := range []int{0, 4000, -4000} {
		f := base
		f.Revision++
		f.Snapshot = bytes.Clone(base.Snapshot)
		f.Snapshot[40000] = 'b'
		if diff != 0 {
			f.Snapshot = append(f.Snapshot[:len(f.Snapshot)-2], bytes.Repeat([]byte("a"), max(0, diff))...)
			f.Snapshot = append(f.Snapshot[:len(f.Snapshot)+min(0, diff)], '"', '}')
		}
		delta := IndexFarmView(base).Encode(token, next, f, IndexFarmView(f))
		raw, ok := ExpandFarmDelta(delta, base, token, next)
		want, _ := json.Marshal(f)
		if !ok || !bytes.Equal(raw, want) || len(delta) >= len(raw)/20 {
			t.Fatalf("diff=%d delta=%d full=%d", diff, len(delta), len(raw))
		}
		t.Logf("diff=%d delta=%d full=%d", diff, len(delta), len(raw))
		for _, bad := range [][]byte{delta[:len(delta)-1], bytes.Replace(delta, []byte(`"i":9`), []byte(`"i":-1`), 1), bytes.Replace(delta, []byte(`"base_revision":1`), []byte(`"base_revision":0`), 1)} {
			if _, ok := ExpandFarmDelta(bad, base, token, next); ok {
				t.Fatal("accepted bad delta")
			}
		}
		if _, ok := ExpandFarmDelta(delta, base, next, token); ok {
			t.Fatal("wrong token")
		}
		stale := base
		stale.Snapshot = bytes.Clone(base.Snapshot)
		stale.Snapshot[100] = 'z'
		if _, ok := ExpandFarmDelta(delta, stale, token, next); ok {
			t.Fatal("wrong baseline")
		}
	}
	if IndexFarmView(base).Encode(token, next, base, IndexFarmView(base)) != nil {
		t.Fatal("same revision must be full")
	}
}
