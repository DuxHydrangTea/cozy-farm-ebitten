//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

// Actual HTTP and WebSocket, synthetic server-owned domain fixture. The
// server applies the command once and holds its immutable receipt; no
// user save, root assets, real token or external listener is involved.
func TestMMOCommandReadErrClosesSameTokenLease(t *testing.T) {
	for _, failure := range []string{"malformed", "stale", "unknown-malformed"} {
		t.Run(failure, func(t *testing.T) {
			f := mmoTestSnapshot(t)
			f.Revision = 10
			f.ModeCommandsBound = true
			s, err := decodeMMOFarm(f)
			if err != nil {
				t.Fatal(err)
			}
			item := r.ProduceItem(r.CropWheat)
			s.Economy.Bag[item] = 200
			f.Snapshot, err = json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			oldRaw := bytes.Clone(f.Snapshot)
			initialShip := s.ShipQty(item)
			aToken, err := auth.GenerateToken()
			if err != nil {
				t.Fatal(err)
			}
			rToken, err := auth.GenerateToken()
			if err != nil {
				t.Fatal(err)
			}
			a := client.Auth{Account: client.Account{ID: "p2-account", Username: "qa_p2"}, FarmID: f.FarmID, AccessToken: aToken, RefreshToken: rToken, AccessExpiresAt: f.ServerTime.Add(time.Hour), RefreshExpiresAt: f.ServerTime.Add(2 * time.Hour)}
			profile := client.Profile{Account: a.Account, FarmID: a.FarmID, AppearanceID: protocol.DefaultAppearanceKey}
			var mu sync.Mutex
			var posts, grants, reads, wsOpens, refreshes atomic.Int32
			var recoverRead atomic.Bool
			current := f
			wireState := s
			var accepted protocol.CommandRequest
			var receipt protocol.CommandResponse
			disconnect := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if req.URL.Path == protocol.RouteRefresh {
					refreshes.Add(1)
					w.WriteHeader(401)
					return
				}
				if req.Header.Get("Authorization") != "Bearer "+a.AccessToken {
					w.WriteHeader(401)
					return
				}
				switch req.URL.Path {
				case protocol.RouteMe:
					json.NewEncoder(w).Encode(profile)
				case protocol.RouteFarm:
					reads.Add(1)
					if req.Header.Get(protocol.FarmViewHeader) != "" {
						t.Error("unexpected idle view")
						w.WriteHeader(400)
						return
					}
					mu.Lock()
					v := current
					mu.Unlock()
					if posts.Load() > 0 && !recoverRead.Load() {
						if failure == "stale" {
							v = f
						} else {
							w.Write([]byte("{not-json"))
							return
						}
					}
					json.NewEncoder(w).Encode(v)
				case protocol.RouteFarmWS:
					wsOpens.Add(1)
					mu.Lock()
					state, revision := wireState, current.Revision
					mu.Unlock()
					serveMovementWitness(w, req, state, revision, disconnect)
				case protocol.RouteFarmCommands:
					q, e := protocol.DecodeCommand(req.Body)
					if e != nil {
						t.Error(e)
						w.WriteHeader(400)
						return
					}
					n := posts.Add(1)
					mu.Lock()
					defer mu.Unlock()
					if n > 1 {
						if !sameMMORequest(q, accepted) || req.Header.Get(protocol.FarmGenerationHeader) != "" || req.Header.Get(protocol.TownGenerationHeader) != "" {
							t.Error("replay changed UUID/payload or attached live authority")
							w.WriteHeader(403)
							return
						}
						json.NewEncoder(w).Encode(receipt)
						return
					}
					if q.ExpectedRevision != f.Revision || q.Type != protocol.CommandShip || req.Header.Get(protocol.FarmGenerationHeader) != strconv.FormatUint(7, 10) {
						t.Error("new POST lacked exact original farm lease")
						w.WriteHeader(403)
						return
					}
					prep, e := domain.PrepareCommand(req.Context(), f.ServerTime, q.ExpectedRevision, domain.Command{Type: string(q.Type), Payload: q.Payload})
					if e != nil {
						t.Error(e)
						w.WriteHeader(400)
						return
					}
					next, result, e := prep.MutateAt(domain.Farm{SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: f.Snapshot}, s.Player)
					if e != nil {
						t.Error(e)
						w.WriteHeader(400)
						return
					}
					current.Snapshot, current.LastSimulatedAt, current.Revision = next.Data, next.LastSimulatedAt, f.Revision+1
					state, e := decodeMMOFarm(current)
					if e != nil {
						t.Error(e)
						w.WriteHeader(500)
						return
					}
					wireState = state
					accepted = q
					receipt = protocol.CommandResponse{Revision: current.Revision, ServerTime: f.ServerTime, Result: result}
					grants.Add(1)
					if failure == "unknown-malformed" {
						w.WriteHeader(400)
						w.Write([]byte("unknown proxy reply"))
						return
					}
					json.NewEncoder(w).Encode(receipt)
				default:
					t.Error("unexpected route", req.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			api, err := client.New(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			p := &riverGame{s: s}
			g := &mmoShell{
				mmoSession:          mmoSession{auth: a},
				mmoWorldView:        mmoWorldView{preview: p, cachedPreview: p},
				mmoNetwork:          mmoNetwork{api: api},
				mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
			}
			defer g.closeFarmMovement()
			if !g.installMMOSnapshot(client.Loaded{Profile: profile, Farm: f}, s) {
				t.Fatal(g.notice)
			}
			g.openFarmMovement()
			pollStorageV2QA(t, g)
			old := g.movement.socket
			if old == nil || wsOpens.Load() != 1 {
				t.Fatal("no live original WS")
			}
			waitViewTestStopped(g)
			request, err := client.NewNonToolCommand(f.Revision, protocol.CommandShip, protocol.ItemQuantityPayload{ItemID: int(item), Quantity: 100})
			if err != nil {
				t.Fatal(err)
			}
			// A STOP heartbeat can overlap capability preflight. If
			// positively unsent, retry the same setup request only; never
			// retry after any actual POST here (R below owns that case).
			for attempt := 0; attempt < 4 && posts.Load() == 0; attempt++ {
				waitViewTestStopped(g)
				g.sendFarmCommand(request)
				pollStorageV2QA(t, g)
				if posts.Load() == 0 && g.commands.retry != nil {
					t.Fatal("unexpected uncertain unsent setup", g.notice)
				}
			}
			if posts.Load() != 1 || grants.Load() != 1 || g.auth.AccessToken != a.AccessToken || refreshes.Load() != 0 {
				t.Fatal("unexpected command/auth result", g.notice, posts.Load(), grants.Load())
			}
			if g.preview != nil || g.loaded.Farm.FarmID != "" || g.movement.socket != nil || g.cachedPreview == nil {
				t.Fatal("invalid GET retained stale view/lease", g.notice)
			}
			select {
			case <-old.Done():
			case <-time.After(time.Second):
				t.Fatal("old actual socket retained")
			}
			raw, _ := json.Marshal(s)
			if !bytes.Equal(raw, oldRaw) {
				t.Fatal("optimistic local mutation")
			}
			owner := g.commandOwner()
			if failure == "unknown-malformed" {
				if record := g.tracker.pending(owner); record == nil || record.intent == nil || g.commands.retry == nil || !sameMMORequest(*g.commands.retry, request) || !sameMMORequest(record.request, request) || !sameMMORequest(record.intent.Request(), request) || g.acknowledgedFloor[owner] != 0 {
					t.Fatal("uncertain UUID/provenance lost")
				}
			} else {
				if g.commands.retry != nil || g.hasRevision == false || g.lastRevision != 11 || g.acknowledgedFloor[owner] != 11 {
					t.Fatal("receipt floor lost")
				}
				if g.tracker.unresolved(owner) {
					t.Fatal("known receipt still unresolved")
				}
				// Repeating explicit R before server GET is fixed must not POST,
				// reopen the old lease, or lower the receipt floor.
				before := reads.Load()
				g.reconnect()
				pollStorageV2QA(t, g)
				if reads.Load() <= before || posts.Load() != 1 || grants.Load() != 1 || g.preview != nil || g.movement.socket != nil || g.lastRevision != 11 || wsOpens.Load() != 1 {
					t.Fatal("failed R replayed POST or restored stale state")
				}
			}
			recoverRead.Store(true)
			before := reads.Load()
			g.reconnect()
			pollStorageV2QA(t, g)
			wantPosts := int32(1)
			if failure == "unknown-malformed" {
				wantPosts = 2
			}
			if posts.Load() != wantPosts || grants.Load() != 1 || reads.Load() <= before || refreshes.Load() != 0 || g.commands.retry != nil || g.preview == nil || g.loaded.Farm.Revision != 11 || g.acknowledgedFloor[owner] != 11 || g.observedFloor[owner] != 11 || g.movement.socket == nil || g.movement.socket == old || wsOpens.Load() != 2 {
				t.Fatal("explicit recovery not exact", g.notice, posts.Load(), grants.Load(), wsOpens.Load())
			}
			if g.preview.s.BagQty(item) != 100 || g.preview.s.ShipQty(item) != initialShip+100 {
				t.Fatal("quantity granted twice or lost")
			}
		})
	}
}
