package client

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cozyfarm.local/golang/internal/mmo/protocol"
)

func TestFarmGzipTCPAndDecodedLimit(t *testing.T) {
	for _, scenario := range []string{"ordinary", "conditional", "oversize-ordinary", "oversize-conditional"} {
		t.Run(scenario, func(t *testing.T) {
			a, f := fixtureAuth(), fixtureFarm()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != protocol.RouteFarm || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || r.Header.Get("Authorization") != "Bearer "+a.AccessToken {
					w.WriteHeader(400)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Content-Encoding", "gzip")
				if strings.HasSuffix(scenario, "conditional") {
					w.Header().Set(protocol.FarmViewHeader, qaToken(7))
				}
				z := gzip.NewWriter(w)
				defer z.Close()
				if strings.HasPrefix(scenario, "oversize") {
					chunk := bytes.Repeat([]byte{'x'}, 64<<10)
					for i := 0; i <= maxResponse/len(chunk); i++ {
						if _, err := z.Write(chunk); err != nil {
							return
						}
					}
					return
				}
				_ = json.NewEncoder(z).Encode(f)
			}))
			defer srv.Close()
			h, err := New(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			var got Farm
			if strings.HasSuffix(scenario, "conditional") {
				var view FarmViewResult
				view, err = h.FarmView(context.Background(), a, FarmViewScope{FarmViewFarm, 1, 2, f.Revision}, nil)
				if err == nil {
					var ok bool
					got, ok = view.Full()
					if !ok {
						t.Fatal("not full")
					}
				}
			} else {
				got, err = h.Farm(context.Background(), a.AccessToken)
			}
			if strings.HasPrefix(scenario, "oversize") {
				if !errors.Is(err, ErrResponse) || got.FarmID != "" {
					t.Fatal("decompressed over-limit body accepted", err)
				}
				return
			}
			if err != nil || got.FarmID != f.FarmID || got.Revision != f.Revision || !bytes.Equal(got.Snapshot, f.Snapshot) {
				t.Fatal("gzip full response mismatch", err)
			}
		})
	}
}
