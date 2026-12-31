//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/server"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

// This fixture implements the real auth/storage contracts in memory. It is
// used only by this test, without file IO, assets, or user save data.
// The production server owns request admission, simulation, and mutations.
type nativeBoundReceipt struct {
	hash    [32]byte
	receipt storage.Receipt
}
type nativeBoundRepo struct {
	mu       sync.Mutex
	account  storage.Account
	farm     storage.Snapshot
	sessions map[string]storage.Session
	receipts map[string]nativeBoundReceipt
	commits  int
}

var _ auth.Repository = (*nativeBoundRepo)(nil)
var _ storage.CadenceRepository = (*nativeBoundRepo)(nil)

func cloneNativeBoundFarm(v storage.Snapshot) storage.Snapshot {
	v.Data = bytes.Clone(v.Data)
	return v
}
func cloneNativeBoundReceipt(v storage.Receipt) storage.Receipt {
	v.Response = bytes.Clone(v.Response)
	return v
}
func (repo *nativeBoundRepo) CreateAccountAndFarm(ctx context.Context, a storage.Account, f storage.Snapshot) error {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if repo.account.ID != "" {
		return storage.ErrConflict
	}
	s, e := domain.Decode(domain.Farm{SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: f.Data})
	if e != nil {
		return e
	}
	// Trusted isolated fixture: place the player at the authored farm gate
	// and add a small available wheat shipment. The public API gets no pose.
	s.Player = r.FarmTownGate().Center()
	s.Economy.Bag[r.ProduceItem(r.CropWheat)] = 5
	f.Data, e = json.Marshal(s)
	if e != nil {
		return e
	}
	if _, e = domain.Decode(domain.Farm{SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: f.Data}); e != nil {
		return e
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	repo.account = a
	repo.farm = cloneNativeBoundFarm(f)
	return nil
}
func (repo *nativeBoundRepo) AccountByUsername(_ context.Context, n string) (storage.Account, error) {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if repo.account.UsernameNorm != n || repo.account.ID == "" {
		return storage.Account{}, storage.ErrNotFound
	}
	return repo.account, nil
}
func (repo *nativeBoundRepo) AccountByID(_ context.Context, id string) (storage.Account, error) {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if repo.account.ID != id || id == "" {
		return storage.Account{}, storage.ErrNotFound
	}
	return repo.account, nil
}
func (repo *nativeBoundRepo) FarmIDByOwner(_ context.Context, id string) (string, error) {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if repo.farm.OwnerID != id || id == "" {
		return "", storage.ErrNotFound
	}
	return repo.farm.FarmID, nil
}
func (repo *nativeBoundRepo) CreateSession(_ context.Context, v storage.Session) error {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if v.AccountID != repo.account.ID {
		return storage.ErrForbidden
	}
	if _, ok := repo.sessions[v.ID]; ok {
		return storage.ErrConflict
	}
	repo.sessions[v.ID] = v
	return nil
}
func (repo *nativeBoundRepo) SessionByID(_ context.Context, id string) (storage.Session, error) {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	v, ok := repo.sessions[id]
	if !ok {
		return storage.Session{}, storage.ErrNotFound
	}
	return v, nil
}
func (repo *nativeBoundRepo) SessionByRefreshDigest(_ context.Context, d [32]byte) (storage.Session, error) {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	for _, v := range repo.sessions {
		if v.RefreshDigest == d {
			return v, nil
		}
	}
	return storage.Session{}, storage.ErrNotFound
}
func (repo *nativeBoundRepo) RotateRefresh(_ context.Context, old, new [32]byte, now, expiry time.Time) (storage.Session, error) {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	for id, v := range repo.sessions {
		if v.RefreshDigest == old && v.RevokedAt == nil && now.Before(v.ExpiresAt) {
			v.RefreshDigest = new
			v.ExpiresAt = expiry
			repo.sessions[id] = v
			return v, nil
		}
	}
	return storage.Session{}, storage.ErrUnauthenticated
}
func (repo *nativeBoundRepo) RevokeSession(_ context.Context, owner, id string, now time.Time) error {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	v, ok := repo.sessions[id]
	if !ok || v.AccountID != owner {
		return storage.ErrForbidden
	}
	v.RevokedAt = &now
	repo.sessions[id] = v
	return nil
}
func (repo *nativeBoundRepo) GetFarm(_ context.Context, owner, id string) (storage.Snapshot, error) {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if repo.farm.OwnerID != owner || repo.farm.FarmID != id || id == "" {
		return storage.Snapshot{}, storage.ErrForbidden
	}
	return cloneNativeBoundFarm(repo.farm), nil
}
func (repo *nativeBoundRepo) FarmByOwner(_ context.Context, owner string) (storage.Snapshot, error) {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if repo.farm.OwnerID != owner || owner == "" {
		return storage.Snapshot{}, storage.ErrForbidden
	}
	return cloneNativeBoundFarm(repo.farm), nil
}
func (repo *nativeBoundRepo) Apply(ctx context.Context, owner, id, request string, revision int64, hash [32]byte, mutate storage.Mutator) (storage.Receipt, error) {
	repo.mu.Lock()
	defer repo.mu.Unlock()
	if repo.farm.OwnerID != owner || repo.farm.FarmID != id || id == "" {
		return storage.Receipt{}, storage.ErrForbidden
	}
	if saved, ok := repo.receipts[request]; ok {
		if saved.hash != hash || saved.receipt.BaseRevision != revision {
			return storage.Receipt{}, storage.ErrRequestConflict
		}
		out := cloneNativeBoundReceipt(saved.receipt)
		out.Replayed = true
		return out, nil
	}
	if repo.farm.Revision != revision {
		return storage.Receipt{}, storage.ErrStaleRevision
	}
	f, raw, e := mutate(cloneNativeBoundFarm(repo.farm))
	if e != nil {
		return storage.Receipt{}, e
	}
	if ctx.Err() != nil {
		return storage.Receipt{}, ctx.Err()
	}
	if f.FarmID != id || f.OwnerID != owner || f.Revision != revision {
		return storage.Receipt{}, storage.ErrInvalid
	}
	f.Revision++
	rec := storage.Receipt{RequestID: request, BaseRevision: revision, Revision: f.Revision, Response: bytes.Clone(raw)}
	repo.farm = cloneNativeBoundFarm(f)
	repo.receipts[request] = nativeBoundReceipt{hash, cloneNativeBoundReceipt(rec)}
	repo.commits++
	return rec, nil
}
func (repo *nativeBoundRepo) NextActionNotBefore(ctx context.Context, owner, id string) (time.Time, error) {
	_, e := repo.GetFarm(ctx, owner, id)
	return time.Time{}, e
}
func (repo *nativeBoundRepo) ApplyWithCooldown(context.Context, string, string, string, int64, [32]byte, storage.CooldownPolicy, storage.Mutator) (storage.Receipt, error) {
	// This witness never submits a timed tool action.
	return storage.Receipt{}, storage.ErrUnavailable
}
func (repo *nativeBoundRepo) state(t *testing.T) (storage.Snapshot, *r.State, int) {
	t.Helper()
	repo.mu.Lock()
	f := cloneNativeBoundFarm(repo.farm)
	n := repo.commits
	repo.mu.Unlock()
	s, e := domain.Decode(domain.Farm{SchemaVersion: f.SchemaVersion, LastSimulatedAt: f.LastSimulatedAt, Data: f.Data})
	if e != nil {
		t.Fatal(e)
	}
	return f, s, n
}

// QA-only spawn at the real seed shop approach, with unmodified production
// sweep/collision. This is a typed-action witness, not a full portal walk.
type nativeBoundTownNav struct{ town.RiverNavigator }

func (nativeBoundTownNav) Spawn() world.Vec { return r.At(12, 8).Center() }

type nativeBoundPost struct {
	request            protocol.CommandRequest
	farm, town, indoor string
	status             int
	response           []byte
}
type nativeBoundFaults struct {
	mu             sync.Mutex
	handler        http.Handler
	posts          []nativeBoundPost
	omitCapability bool
	loseNext       bool
	holdAfterNext  bool
	hold           chan struct{}
	claimedHold    bool
	entered        chan struct{}
}

func (f *nativeBoundFaults) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	// All ordinary traffic including WebSockets reaches the production handler.
	// Inject faults only after real server handling, except a deliberate GET
	// wait before the owned reread. Never synthesize a successful receipt.
	if req.URL.Path == protocol.RouteFarmCommands && req.Method == http.MethodPost {
		b, e := io.ReadAll(io.LimitReader(req.Body, protocol.MaxCommandBodyBytes+1))
		if e != nil {
			w.WriteHeader(500)
			return
		}
		req.Body = io.NopCloser(bytes.NewReader(b))
		var q protocol.CommandRequest
		_ = json.Unmarshal(b, &q)
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		f.mu.Lock()
		f.posts = append(f.posts, nativeBoundPost{q, req.Header.Get(protocol.FarmGenerationHeader), req.Header.Get(protocol.TownGenerationHeader), req.Header.Get(protocol.IndoorGenerationHeader), rec.Code, bytes.Clone(rec.Body.Bytes())})
		lose := f.loseNext && rec.Code == 200
		if lose {
			f.loseNext = false
		}
		if f.holdAfterNext && rec.Code == 200 {
			f.holdAfterNext = false
			f.hold = make(chan struct{})
			f.claimedHold = false
			f.entered = make(chan struct{})
		}
		f.mu.Unlock()
		if lose {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"error":{"code":"UNAVAILABLE","message":"QA lost ACK"}}`))
			return
		}
		copyNativeBoundResponse(w, rec, nil)
		return
	}
	if req.URL.Path == protocol.RouteFarm && req.Method == http.MethodGet {
		f.mu.Lock()
		hold, entered, omit := f.hold, f.entered, f.omitCapability
		if f.claimedHold {
			hold = nil
		} else if hold != nil {
			f.claimedHold = true
			close(entered)
		}
		f.mu.Unlock()
		if hold != nil {
			select {
			case <-hold:
			case <-req.Context().Done():
				return
			}
		}
		if omit {
			rec := httptest.NewRecorder()
			f.handler.ServeHTTP(rec, nativeFarmFaultIdentity(req))
			var fields map[string]json.RawMessage
			if rec.Code == 200 && json.Unmarshal(rec.Body.Bytes(), &fields) == nil {
				delete(fields, "mode_commands_bound")
				raw, _ := json.Marshal(fields)
				copyNativeBoundResponse(w, rec, raw)
				return
			}
			copyNativeBoundResponse(w, rec, nil)
			return
		}
	}
	f.handler.ServeHTTP(w, req)
}

// Fault-injection proxies mutate the original JSON representation before
// returning it to the client. Negotiate identity only on the intercepted
// upstream request, leaving normal traffic and gzip TCP tests unchanged.
func nativeFarmFaultIdentity(req *http.Request) *http.Request {
	inner := req.Clone(req.Context())
	inner.Header.Set("Accept-Encoding", "identity")
	return inner
}

func copyNativeBoundResponse(w http.ResponseWriter, rec *httptest.ResponseRecorder, body []byte) {
	for k, values := range rec.Header() {
		if k == "Content-Length" {
			continue
		}
		for _, v := range values {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(rec.Code)
	if body == nil {
		body = rec.Body.Bytes()
	}
	_, _ = w.Write(body)
}
func (f *nativeBoundFaults) recorded() []nativeBoundPost {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]nativeBoundPost(nil), f.posts...)
}
func awaitNativeBoundPending(t *testing.T, g *mmoShell) {
	t.Helper()
	until := time.Now().Add(8 * time.Second)
	for g.pending != nil && time.Now().Before(until) {
		g.poll()
		time.Sleep(5 * time.Millisecond)
	}
	if g.pending != nil {
		t.Fatal("native sender worker did not finish")
	}
}
func currentNativeBoundFarm(t *testing.T, ctx context.Context, api *client.HTTP, a client.Auth) *client.FarmSocket {
	t.Helper()
	// A transient account cleanup 503 is not a new command, just reconnect.
	until := time.Now().Add(2 * time.Second)
	for {
		sock, e := api.OpenFarmSocket(ctx, a)
		if e == nil {
			return sock
		}
		var he *client.Error
		if !errors.As(e, &he) || he.Status != 503 || time.Now().After(until) {
			t.Fatal(e)
		}
		time.Sleep(30 * time.Millisecond)
	}
}
func nativeBoundTownSocket(t *testing.T, ctx context.Context, api *client.HTTP, a client.Auth, j protocol.JoinResponse) (*client.TownConnection, client.TownFrame) {
	t.Helper()
	// An old connection may still be releasing the exact account gate. Retry
	// only this explicit socket probe (never a command), using the same join.
	until := time.Now().Add(2 * time.Second)
	for {
		sock, err := api.DialTownFishing(ctx, a.AccessToken, j)
		if err == nil {
			first, e := sock.Read(ctx)
			if e == nil {
				return sock, first
			}
			_ = sock.Close()
			err = e
		}
		var he *client.Error
		if time.Now().After(until) || !(errors.Is(err, client.ErrTransport) || errors.As(err, &he) && he.Status == 503) {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Millisecond)
	}
}
func TestMMOBoundNativeSenderActualProductionServer(t *testing.T) {
	for _, townMode := range []bool{false, true} {
		name := "farm"
		if townMode {
			name = "town"
		}
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			epoch := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
			repo := &nativeBoundRepo{sessions: map[string]storage.Session{}, receipts: map[string]nativeBoundReceipt{}}
			rooms, e := town.NewServiceChecked(nativeBoundTownNav{})
			if e != nil {
				t.Fatal(e)
			}
			actual, e := server.NewCadenceTownHTTP(ctx, repo, realtime.NewFakeClock(epoch), auth.ServiceOptions{}, rooms)
			if e != nil {
				t.Fatal(e)
			}
			faults := &nativeBoundFaults{handler: actual, loseNext: true}
			srv := httptest.NewServer(faults)
			defer func() {
				// Release only this test's barrier on any failure.
				faults.mu.Lock()
				if faults.hold != nil {
					select {
					case <-faults.hold:
					default:
						close(faults.hold)
					}
				}
				faults.mu.Unlock()
				srv.Close()
				actual.Close()
			}()
			api, e := client.New(srv.URL)
			if e != nil {
				t.Fatal(e)
			}
			a, e := api.Register(ctx, "qa_native_bound", "qa-synthetic-passphrase-123")
			if e != nil {
				t.Fatal(e)
			}
			a, loaded, e := client.Fetch(ctx, api, a)
			if e != nil || !loaded.Farm.ModeCommandsBound {
				t.Fatal("bound backend missing", e)
			}
			state, e := decodeMMOFarm(loaded.Farm)
			if e != nil {
				t.Fatal(e)
			}
			g := &mmoShell{
				mmoSession:          mmoSession{auth: a},
				mmoWorldView:        mmoWorldView{loaded: loaded, preview: &riverGame{s: state}, lastRevision: loaded.Farm.Revision, hasRevision: true},
				mmoNetwork:          mmoNetwork{api: api},
				mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
			}
			g.cachedPreview = g.preview
			defer g.cancel()
			farm := currentNativeBoundFarm(t, ctx, api, a)
			defer farm.Close()
			p, _, ok := farm.StoppedWitness()
			deadline := time.Now().Add(time.Second)
			for !ok && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
				p, _, ok = farm.StoppedWitness()
			}
			if !ok {
				t.Fatal("farm stopped self")
			}
			g.movement.socket = farm
			g.acceptFarmPose(p)
			oldGeneration := p.Generation
			var joined protocol.JoinResponse
			kind := protocol.CommandShip
			item := r.ProduceItem(r.CropWheat)
			var payload any = protocol.ItemQuantityPayload{ItemID: int(item), Quantity: 2}
			if townMode {
				joined, e = api.Join(ctx, a.AccessToken, "town-001")
				if e != nil {
					t.Fatal(e)
				}
				g.closeFarmMovement()
				a, loaded, e = client.Fetch(ctx, api, a)
				if e != nil {
					t.Fatal(e)
				}
				state, e = decodeMMOFarm(loaded.Farm)
				if e != nil {
					t.Fatal(e)
				}
				g.auth = a
				g.loaded = loaded
				g.preview.s = state
				g.lastRevision = loaded.Farm.Revision
				c, frame := nativeBoundTownSocket(t, ctx, api, a, joined)
				defer c.Close()
				lease, ok := c.FishingModeLease()
				if !ok {
					t.Fatal("town actual lease absent")
				}
				oldGeneration = lease.TownGeneration
				g.town = mmoTownRuntime{mode: "town", joined: joined, conn: c, frame: frame, hasFrame: true, panel: newRiverMMOTown(100, 100, nil), pump: &mmoTownDirectionPump{desired: protocol.DirectionStop, changed: make(chan struct{}, 1)}}
				view, ok := g.townCommandProjection()
				if !ok || view.NearbyTownService() != "seed_shop" {
					t.Fatal("real authored counter absent")
				}
				kind = protocol.CommandTownTrade
				item = r.SeedItem(r.CropWheat)
				payload = protocol.TownTradePayload{Mode: "buy", ItemID: int(item), Quantity: 2}
			}
			before, oldState, commits := repo.state(t)
			oldRaw, _ := json.Marshal(g.preview.s)
			q, e := client.NewNonToolCommand(loaded.Farm.Revision, kind, payload)
			if e != nil {
				t.Fatal(e)
			}
			if townMode {
				g.sendTownCommand(q)
			} else {
				g.sendFarmCommand(q)
			}
			if g.pending == nil {
				t.Fatal("native send not pending", g.notice)
			}
			awaitNativeBoundPending(t, g)
			if g.commands.retry == nil || !sameMMORequest(*g.commands.retry, q) {
				t.Fatal("lost ACK did not retain exact intent", g.notice)
			}
			if raw, _ := json.Marshal(g.preview.s); !bytes.Equal(raw, oldRaw) {
				t.Fatal("optimistic local mutation after lost receipt")
			}
			committed, _, n := repo.state(t)
			if committed.Revision != before.Revision+1 || n != commits+1 {
				t.Fatal("actual server commit absent")
			}
			posts := faults.recorded()
			if len(posts) != 1 || posts[0].status != 200 || !sameMMORequest(posts[0].request, q) {
				t.Fatal("real first POST not exact")
			}
			wantGen := strconv.FormatUint(oldGeneration, 10)
			if townMode {
				if posts[0].town != wantGen || posts[0].farm != "" || posts[0].indoor != "" {
					t.Fatal("town header")
				}
			} else if posts[0].farm != wantGen || posts[0].town != "" || posts[0].indoor != "" {
				t.Fatal("farm header")
			}
			// A temporarily downgraded/legacy response cannot admit headerless
			// replay. Preserve the unresolved UUID and do not contact POST.
			faults.mu.Lock()
			faults.omitCapability = true
			faults.mu.Unlock()
			g.retryMMOCommand()
			awaitNativeBoundPending(t, g)
			if len(faults.recorded()) != 1 || g.commands.retry == nil || !sameMMORequest(*g.commands.retry, q) {
				t.Fatal("downgrade replay sent POST or lost intent")
			}
			faults.mu.Lock()
			faults.omitCapability = false
			faults.mu.Unlock()
			// Actual connected replacement has new server generation and may have
			// a newer revision than the unresolved old UI. Never rebind that UUID.
			if townMode {
				g.closeTownStream()
				c, frame := nativeBoundTownSocket(t, ctx, api, a, joined)
				defer c.Close()
				lease, ok := c.FishingModeLease()
				if !ok || lease.TownGeneration == oldGeneration {
					t.Fatal("town generation did not rotate")
				}
				g.town.conn = c
				g.town.frame = frame
				g.town.hasFrame = true
				g.town.pump = &mmoTownDirectionPump{desired: protocol.DirectionStop, changed: make(chan struct{}, 1)}
			} else {
				g.closeFarmMovement()
				c := currentNativeBoundFarm(t, ctx, api, a)
				defer c.Close()
				now, ok := c.LatestPose()
				if !ok || now.Generation == oldGeneration {
					t.Fatal("farm generation did not rotate")
				}
				g.movement.socket = c
				g.acceptFarmPose(now)
			}
			faults.mu.Lock()
			faults.holdAfterNext = true
			faults.mu.Unlock()
			g.retryMMOCommand()
			// Block the owned GET after the actual replay; the native state still
			// cannot display committed inventory until this authoritative read.
			var enter, release chan struct{}
			until := time.Now().Add(5 * time.Second)
			for time.Now().Before(until) {
				faults.mu.Lock()
				enter, release = faults.entered, faults.hold
				faults.mu.Unlock()
				if enter != nil {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			// GET may have consumed hold before the test observes it, so keep the
			// channel reference on the fixture until release.
			if enter == nil || release == nil {
				t.Fatal("replay did not reach owned GET barrier")
			}
			select {
			case <-enter:
			case <-time.After(3 * time.Second):
				t.Fatal("owned GET not entered")
			}
			if raw, _ := json.Marshal(g.preview.s); !bytes.Equal(raw, oldRaw) {
				t.Fatal("local inventory changed before authoritative GET")
			}
			close(release)
			awaitNativeBoundPending(t, g)
			posts = faults.recorded()
			if len(posts) != 2 || posts[1].farm != "" || posts[1].town != "" || posts[1].indoor != "" || !sameMMORequest(posts[1].request, q) || !bytes.Equal(posts[0].response, posts[1].response) {
				t.Fatal("replacement replay not exact headerless")
			}
			if g.preview == nil || g.commands.retry != nil || g.loaded.Farm.Revision != committed.Revision || g.acknowledgedFloor[g.commandOwner()] != committed.Revision {
				t.Fatal("native receipt/GET floor", g.notice)
			}
			final, actualState, n := repo.state(t)
			if n != commits+1 || final.Revision != committed.Revision || g.preview.s.BagQty(item) != actualState.BagQty(item) || g.preview.s.Coins != actualState.Coins || g.preview.s.Player != oldState.Player || g.preview.s.InTown() || g.preview.s.InInterior() {
				t.Fatal("authoritative reconciliation mismatch")
			}
			if townMode {
				if actualState.BagQty(item) != oldState.BagQty(item)+2 || actualState.Coins != oldState.Coins-400 {
					t.Fatal("trade economics")
				}
			} else if actualState.BagQty(item) != oldState.BagQty(item)-2 || actualState.ShipQty(item) != oldState.ShipQty(item)+2 || g.preview.s.ShipQty(item) != actualState.ShipQty(item) {
				t.Fatal("shipping economics")
			}
			// Delayed never-committed request from the old lease is denied by the
			// real server even though the current base revision and owner are valid.
			var followPayload any = protocol.ItemQuantityPayload{ItemID: int(item), Quantity: 1}
			followKind := protocol.CommandWithdrawShip
			if townMode {
				followKind = protocol.CommandTownTrade
				followPayload = protocol.TownTradePayload{Mode: "buy", ItemID: int(item), Quantity: 1}
			}
			stale, err := client.NewNonToolCommand(final.Revision, followKind, followPayload)
			if err != nil {
				t.Fatal(err)
			}
			wire, _ := json.Marshal(stale)
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, srv.URL+protocol.RouteFarmCommands, bytes.NewReader(wire))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+a.AccessToken)
			req.Header.Set("Content-Type", "application/json")
			header := protocol.FarmGenerationHeader
			if townMode {
				header = protocol.TownGenerationHeader
			}
			req.Header.Set(header, wantGen)
			denied, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			denied.Body.Close()
			if denied.StatusCode != 403 {
				t.Fatal("stale wire lease admitted", denied.StatusCode)
			}
			// The current snapshot still claims capability, but an old/replaced
			// server may omit it in the fresh preflight GET. Even a new UUID with
			// a verified current socket must not POST or become an unresolved
			// historical intent when preflight positively says it was not sent.
			if townMode {
				frame, err := g.town.conn.Read(ctx)
				if err != nil {
					t.Fatal(err)
				}
				g.town.frame = frame
				g.town.hasFrame = true
			} else {
				p, _, ok := g.movement.socket.StoppedWitness()
				until := time.Now().Add(time.Second)
				for !ok && time.Now().Before(until) {
					time.Sleep(10 * time.Millisecond)
					p, _, ok = g.movement.socket.StoppedWitness()
				}
				if !ok {
					t.Fatal("fresh stopped witness after replay")
				}
				g.acceptFarmPose(p)
			}
			fresh, err := client.NewNonToolCommand(final.Revision, followKind, followPayload)
			if err != nil {
				t.Fatal(err)
			}
			faults.mu.Lock()
			faults.omitCapability = true
			faults.mu.Unlock()
			if townMode {
				g.sendTownCommand(fresh)
			} else {
				g.sendFarmCommand(fresh)
			}
			if g.pending == nil {
				t.Fatal("fresh downgrade test did not reach preflight", g.notice)
			}
			awaitNativeBoundPending(t, g)
			if len(faults.recorded()) != 3 || g.commands.retry != nil || len(g.tracker.byOwner) != 0 {
				t.Fatal("fresh downgrade POSTed or latched unsent command", g.notice)
			}
			check, _, count := repo.state(t)
			if count != n || !bytes.Equal(check.Data, final.Data) {
				t.Fatal("stale or downgraded command mutated owner save")
			}

		})
	}
}
