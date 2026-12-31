//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/actors"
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
	e "github.com/hajimehoshi/ebiten/v2"
)

// Test-only in-memory persistence. The production auth, route, movement,
// room service, account gate, client HTTP/WS and native shell are real.
// No local save or external PostgreSQL connection is reachable.
type townWireMemory struct {
	mu                 sync.Mutex
	accounts           map[string]storage.Account
	farms              map[string]storage.Snapshot
	sessions           map[string]storage.Session
	receipts           map[string]townWireSaved
	writes, toolWrites int
}
type townWireSaved struct {
	hash    [32]byte
	receipt storage.Receipt
}

func newTownWireMemory() *townWireMemory {
	return &townWireMemory{accounts: map[string]storage.Account{}, farms: map[string]storage.Snapshot{}, sessions: map[string]storage.Session{}, receipts: map[string]townWireSaved{}}
}
func towClone(s storage.Snapshot) storage.Snapshot { s.Data = bytes.Clone(s.Data); return s }
func towReceipt(s storage.Receipt) storage.Receipt { s.Response = bytes.Clone(s.Response); return s }
func (m *townWireMemory) CreateAccountAndFarm(_ context.Context, a storage.Account, s storage.Snapshot) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.OwnerID != a.ID || s.Revision != 0 {
		return storage.ErrInvalid
	}
	if _, ok := m.accounts[a.UsernameNorm]; ok {
		return storage.ErrConflict
	}
	m.accounts[a.UsernameNorm] = a
	m.farms[a.ID] = towClone(s)
	return nil
}
func (m *townWireMemory) AccountByUsername(_ context.Context, name string) (storage.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.accounts[name]
	if !ok {
		return storage.Account{}, storage.ErrNotFound
	}
	return a, nil
}
func (m *townWireMemory) AccountByID(_ context.Context, id string) (storage.Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, a := range m.accounts {
		if a.ID == id {
			return a, nil
		}
	}
	return storage.Account{}, storage.ErrNotFound
}
func (m *townWireMemory) FarmByOwner(_ context.Context, id string) (storage.Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.farms[id]
	if !ok {
		return storage.Snapshot{}, storage.ErrNotFound
	}
	return towClone(s), nil
}
func (m *townWireMemory) FarmIDByOwner(ctx context.Context, id string) (string, error) {
	s, e := m.FarmByOwner(ctx, id)
	return s.FarmID, e
}
func (m *townWireMemory) GetFarm(ctx context.Context, owner, id string) (storage.Snapshot, error) {
	s, e := m.FarmByOwner(ctx, owner)
	if e != nil {
		return storage.Snapshot{}, e
	}
	if s.FarmID != id || s.OwnerID != owner {
		return storage.Snapshot{}, storage.ErrForbidden
	}
	return s, nil
}
func (m *townWireMemory) Apply(ctx context.Context, owner, id, request string, rev int64, hash [32]byte, mutate storage.Mutator) (storage.Receipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, ok := m.farms[owner]
	if !ok || cur.FarmID != id || cur.OwnerID != owner {
		return storage.Receipt{}, storage.ErrForbidden
	}
	key := id + "|" + request
	if old, ok := m.receipts[key]; ok {
		if old.hash != hash || old.receipt.BaseRevision != rev {
			return storage.Receipt{}, storage.ErrRequestConflict
		}
		out := towReceipt(old.receipt)
		out.Replayed = true
		return out, nil
	}
	if rev != cur.Revision {
		return storage.Receipt{}, storage.ErrStaleRevision
	}
	next, raw, e := mutate(towClone(cur))
	if e != nil {
		return storage.Receipt{}, e
	}
	if e = ctx.Err(); e != nil {
		return storage.Receipt{}, e
	}
	if next.OwnerID != owner || next.FarmID != id || next.Revision != rev || next.LastSimulatedAt.Before(cur.LastSimulatedAt) || len(raw) == 0 {
		return storage.Receipt{}, storage.ErrInvalid
	}
	next.Revision++
	out := storage.Receipt{RequestID: request, BaseRevision: rev, Revision: next.Revision, Response: bytes.Clone(raw)}
	m.farms[owner] = towClone(next)
	m.receipts[key] = townWireSaved{hash, towReceipt(out)}
	m.writes++
	return out, nil
}
func (m *townWireMemory) CreateSession(_ context.Context, s storage.Session) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sessions[s.ID]; ok {
		return storage.ErrConflict
	}
	m.sessions[s.ID] = s
	return nil
}
func (m *townWireMemory) SessionByID(_ context.Context, id string) (storage.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return storage.Session{}, storage.ErrNotFound
	}
	return s, nil
}
func (m *townWireMemory) SessionByRefreshDigest(_ context.Context, d [32]byte) (storage.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.sessions {
		if s.RefreshDigest == d {
			return s, nil
		}
	}
	return storage.Session{}, storage.ErrNotFound
}
func (m *townWireMemory) RotateRefresh(_ context.Context, old, next [32]byte, now, expiry time.Time) (storage.Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, s := range m.sessions {
		if s.RefreshDigest == old && s.RevokedAt == nil && now.Before(s.ExpiresAt) {
			s.RefreshDigest = next
			s.ExpiresAt = expiry
			m.sessions[id] = s
			return s, nil
		}
	}
	return storage.Session{}, storage.ErrUnauthenticated
}
func (m *townWireMemory) RevokeSession(_ context.Context, owner, id string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok || s.AccountID != owner {
		return storage.ErrForbidden
	}
	if s.RevokedAt == nil {
		s.RevokedAt = &now
		m.sessions[id] = s
	}
	return nil
}
func (m *townWireMemory) NextActionNotBefore(ctx context.Context, owner, id string) (time.Time, error) {
	_, e := m.GetFarm(ctx, owner, id)
	return time.Time{}, e
}

// No tool mutations are part of this town witness. Fail closed and record
// any attempted tool impact; no fake success/cooldown implementation.
func (m *townWireMemory) ApplyWithCooldown(context.Context, string, string, string, int64, [32]byte, storage.CooldownPolicy, storage.Mutator) (storage.Receipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.toolWrites++
	return storage.Receipt{}, storage.ErrUnavailable
}

type townWireFixture struct {
	repo                 *townWireMemory
	api                  *client.HTTP
	auth                 [2]client.Auth
	baseline             [2]storage.Snapshot
	exterior             [2]world.Vec
	staleGet             atomic.Bool
	staleHits            atomic.Int64
	corruptIndoorReceipt atomic.Bool
	corruptIndoorHits    atomic.Int64
}

func newTownWireFixture(t *testing.T) *townWireFixture {
	t.Helper()
	return newTownWireFixtureWithNavigator(t, nil)
}
func newTownWireFixtureWithNavigator(t *testing.T, factory func(time.Time) town.Navigator) *townWireFixture {
	t.Helper()
	old := rc.Active()
	pack, e := rc.LoadDir("../../content/river")
	if e != nil {
		t.Fatal(e)
	}
	if e = rc.Activate(pack); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := rc.Activate(old); e != nil {
			t.Error(e)
		}
	})
	fixture := &townWireFixture{repo: newTownWireMemory()}
	ctx, cancel := context.WithCancel(context.Background())
	clock := realtime.NewFakeClock(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC))
	// Real allocator advertises a second room only when the first is full.
	// Materialize it before listener startup using temporary test-only
	// reservations, then remove every reservation. Only the two authenticated
	// wire accounts participate in any visible room/snapshot during the test.
	var navigator town.Navigator = town.RiverNavigator{}
	if factory != nil {
		navigator = factory(clock.Now())
	}
	rooms := town.NewService(navigator)
	reservations := make([]town.Identity, protocol.MaxTownPeers+1)
	for i := range reservations {
		reservations[i] = town.Identity{AccountID: fmt.Sprintf("qa-reservation-%d", i), SessionID: fmt.Sprintf("qa-slot-%d", i), DisplayName: "qa temporary slot"}
		joined, e := rooms.Join(reservations[i], "")
		if e != nil || (i == protocol.MaxTownPeers && joined.ChannelID != "town-002") {
			cancel()
			t.Fatal("native channel allocator fixture", joined, e)
		}
	}
	for _, id := range reservations {
		if e := rooms.Leave(id); e != nil {
			cancel()
			t.Fatal(e)
		}
	}
	channels := rooms.Channels().Channels
	if len(channels) != 2 || channels[0].Online != 0 || channels[1].Online != 0 {
		cancel()
		t.Fatal("empty real channel fixture", channels)
	}
	h, e := server.NewCadenceTownHTTP(ctx, fixture.repo, clock, auth.ServiceOptions{}, rooms)
	if e != nil {
		cancel()
		t.Fatal(e)
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		cancel()
		h.Close()
		t.Skip("loopback unavailable for native shell witness")
	}
	// Fault only a single actual successful owned GET after B's accepted
	// channel join. Never alter the repository's committed revision.
	wrap := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		// Only explicitly armed indoor QA fault: after the real handler has
		// committed, corrupt its response. Ledger and owner state untouched.
		if req.Method == http.MethodPost && req.URL.Path == protocol.RouteFarmCommands && req.Header.Get(protocol.IndoorGenerationHeader) != "" && fixture.corruptIndoorReceipt.CompareAndSwap(true, false) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			for k, values := range rec.Header() {
				for _, v := range values {
					w.Header().Add(k, v)
				}
			}
			w.Header().Del("Content-Length")
			if rec.Code == 200 {
				var response protocol.CommandResponse
				if json.Unmarshal(rec.Body.Bytes(), &response) != nil {
					w.WriteHeader(500)
					return
				}
				response.Result = json.RawMessage(`{"affected":1,"unexpected":true}`)
				fixture.corruptIndoorHits.Add(1)
				w.WriteHeader(200)
				_ = json.NewEncoder(w).Encode(response)
			} else {
				w.WriteHeader(rec.Code)
				_, _ = w.Write(rec.Body.Bytes())
			}
			return
		}
		if req.Method == http.MethodGet && req.URL.Path == protocol.RouteFarm && fixture.staleGet.Load() && req.Header.Get("Authorization") == "Bearer "+fixture.auth[1].AccessToken && fixture.staleGet.CompareAndSwap(true, false) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, nativeFarmFaultIdentity(req))
			for k, values := range rec.Header() {
				for _, v := range values {
					w.Header().Add(k, v)
				}
			}
			if rec.Code == 200 {
				var f protocol.FarmResponse
				if json.Unmarshal(rec.Body.Bytes(), &f) != nil || f.Revision < 1 {
					w.WriteHeader(500)
					return
				}
				f.Revision--
				fixture.staleHits.Add(1)
				w.WriteHeader(200)
				_ = json.NewEncoder(w).Encode(f)
			} else {
				w.WriteHeader(rec.Code)
				_, _ = w.Write(rec.Body.Bytes())
			}
			return
		}
		h.ServeHTTP(w, req)
	})
	srv := server.HTTPServer(ln.Addr().String(), wrap)
	stopped := make(chan struct{})
	go func() { defer close(stopped); _ = srv.Serve(ln) }()
	t.Cleanup(func() {
		cancel()
		_ = srv.Close()
		done := make(chan struct{})
		go func() { h.Close(); close(done) }()
		select {
		case <-done:
		case <-time.After(8 * time.Second):
			t.Error("server close timeout")
		}
		<-stopped
	})
	fixture.api, e = client.New("http://" + ln.Addr().String())
	if e != nil {
		t.Fatal(e)
	}
	op, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	for i, name := range []string{"qa_town_wire_a", "qa_town_wire_b"} {
		a, e := fixture.api.Register(op, name, "qa-town-wire-only-123!")
		if e != nil {
			t.Fatal("synthetic account register", e)
		}
		fixture.auth[i] = a
		// Trusted test setup only, revision 1 at a real native gate. Distinct
		// fractional feet prove exact return without client-supplied coordinates.
		p := r.FarmTownGate().Center()
		p.X += float64(i+1) * 1.25
		fixture.exterior[i] = p
		var hash [32]byte
		hash[0] = byte(i + 1)
		rec, e := fixture.repo.Apply(op, a.Account.ID, a.FarmID, "qa-town-private-gate", 0, hash, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			f, e := domain.CheckpointPose(op, domain.Farm{SchemaVersion: before.SchemaVersion, LastSimulatedAt: before.LastSimulatedAt, Data: before.Data}, p)
			if e != nil {
				return storage.Snapshot{}, nil, e
			}
			st, e := domain.Decode(f)
			if e != nil || !st.NearTravel() {
				return storage.Snapshot{}, nil, domain.ErrInvalidAction
			}
			before.Data = f.Data
			return before, []byte(`{"qa_gate":true}`), nil
		})
		if e != nil || rec.Revision != 1 {
			t.Fatal("native gate fixture", e)
		}
		fixture.baseline[i], e = fixture.repo.GetFarm(op, a.Account.ID, a.FarmID)
		if e != nil {
			t.Fatal(e)
		}
	}
	return fixture
}

// The same asynchronous native-shell action callbacks are used by headless
// and optional GPU witnesses. No direct service movement/selector state set.
type townWireRun struct {
	f                *townWireFixture
	shells           [2]*mmoShell
	loaded           [2]mmoSnapshotResult
	headless         bool
	phase            int
	started, phaseAt time.Time
	err              error
	capture          string
	oldFrame         client.TownFrame
	oldGeneration    uint64
	startMove        world.Vec
	moveDir          protocol.Direction
}

func newTownWireRun(t *testing.T, f *townWireFixture, headless bool, root string) *townWireRun {
	t.Helper()
	q := &townWireRun{f: f, headless: headless, started: time.Now(), phaseAt: time.Now()}
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	for i, a := range f.auth {
		res := loadMMO(ctx, f.api, a)
		if res.err != nil {
			t.Fatal("owned bootstrap", res.err)
		}
		q.loaded[i] = res
		ui := &Game{riverMetrics: &riverTextMetrics{}}
		var sprites *actors.Sprites
		if !headless {
			face, e := riverSessionFace(nil)
			if e != nil {
				t.Fatal(e)
			}
			ui.font = face
			sprites, _ = actors.Load(root)
		}
		q.shells[i] = &mmoShell{
			mmoSession:          mmoSession{auth: a},
			mmoNetwork:          mmoNetwork{api: f.api},
			mmoPlayerController: mmoPlayerController{movement: mmoMovementUI{enabled: true}},
			mmoPresentation:     mmoPresentation{ui: ui, sprites: sprites, root: root},
		}
	}
	return q
}
func (q *townWireRun) close() {
	for _, g := range q.shells {
		g.cancel()
		g.resetMMOTown()
		g.closeFarmMovement()
	}
}
func (q *townWireRun) fail(msg string) {
	if q.err == nil {
		q.err = fmt.Errorf("town wire phase %d: %s", q.phase, msg)
	}
}
func (q *townWireRun) advance() { q.phase++; q.phaseAt = time.Now() }
func (q *townWireRun) mark(name string) {
	if !q.headless {
		q.capture = name
	}
	q.advance()
}
func townWireModeReady(g *mmoShell, channel string) bool {
	t := &g.town
	return g.pending == nil && t.mode == "town" && t.hasFrame && t.conn != nil && t.joined.ChannelID == channel && t.frame.Snapshot.ChannelID == channel && t.panel.channels.Current() == channel && freshTownFrame(time.Now(), t.frame)
}
func townWirePeer(g *mmoShell, id string) (protocol.TownPeer, bool) {
	if !g.town.hasFrame {
		return protocol.TownPeer{}, false
	}
	for _, p := range g.town.frame.Snapshot.Peers {
		if p.PublicActorID == id {
			return p, true
		}
	}
	return protocol.TownPeer{}, false
}
func townWirePresented(g *mmoShell, id string) bool {
	if g.town.panel == nil {
		return false
	}
	for _, p := range g.town.panel.peers.Poses(time.Now()) {
		if p.ID == id {
			return true
		}
	}
	return false
}
func townWireChoose(g *mmoShell, channel string) error {
	epoch, e := g.town.panel.channels.BeginJoin(channel)
	if e != nil {
		return e
	}
	g.town.panel.join(epoch, channel) // same real UI selector callback
	return nil
}
func townWireInput(g *mmoShell, d protocol.Direction) {
	g.town.pump.set(g.stepTownPlayer(d, true, false))
}
func townWireSnapshotBytes(g *mmoShell) ([]byte, error) {
	if g.preview == nil || g.preview.s == nil {
		return nil, errors.New("missing preview")
	}
	if g.preview.path != "" || g.preview.s.InTown() || g.preview.s.InInterior() {
		return nil, errors.New("offline path or durable visit")
	}
	return json.Marshal(g.preview.s)
}
func (q *townWireRun) step() {
	if q.err != nil || q.phase == 15 {
		return
	}
	if time.Since(q.started) > 75*time.Second || time.Since(q.phaseAt) > 15*time.Second {
		b := q.shells[1]
		current := ""
		if b.town.panel != nil {
			current = b.town.panel.channels.Current()
		}
		q.fail(fmt.Sprintf("bounded witness timeout: B mode=%q pending=%t frame=%t conn=%t joined=%q target=%q current=%q notice=%q", b.town.mode, b.pending != nil, b.town.hasFrame, b.town.conn != nil, b.town.joined.ChannelID, b.town.target, current, b.notice))
		return
	}
	for _, g := range q.shells {
		g.poll()
		g.pollTownStream()
		g.frame++
	}
	if q.capture != "" {
		return
	}
	a, b := q.shells[0], q.shells[1]
	switch q.phase {
	case 0:
		for i, g := range q.shells {
			res := q.loaded[i]
			if q.headless {
				// Only presentation holder, not fake terrain, sprite or draw. Actual
				// install/poll/owner/room methods below are unchanged.
				g.cachedPreview = &riverGame{s: res.state, ui: g.ui}
			}
			if !g.installMMOSnapshot(res.loaded, res.state) {
				q.fail("owned bootstrap install failed: " + g.notice)
				return
			}
			g.openFarmMovement()
		}
		q.advance()
	case 1:
		if !a.canJoinTown() || !b.canJoinTown() {
			return
		}
		a.openTownChooser()
		b.openTownChooser() // F6's actual shell handler
		if a.town.mode != "choose" || b.town.mode != "choose" {
			q.fail("chooser not entered")
			return
		}
		q.mark("chooser")
	case 2:
		if a.pending != nil || b.pending != nil || a.town.panel.loading || b.town.panel.loading {
			return
		}
		if e := townWireChoose(a, "town-001"); e != nil {
			q.fail("A selection: " + e.Error())
			return
		}
		if e := townWireChoose(b, "town-001"); e != nil {
			q.fail("B selection: " + e.Error())
			return
		}
		q.advance()
	case 3:
		if !townWireModeReady(a, "town-001") || !townWireModeReady(b, "town-001") {
			return
		}
		if a.town.joined.PublicActorID == b.town.joined.PublicActorID {
			q.fail("self identities alias")
			return
		}
		if !townWirePresented(a, b.town.joined.PublicActorID) || !townWirePresented(b, a.town.joined.PublicActorID) {
			return
		}
		if townWirePresented(a, a.town.joined.PublicActorID) || townWirePresented(b, b.town.joined.PublicActorID) {
			q.fail("own actor duplicated into peers")
			return
		}
		for _, g := range q.shells {
			before, e := townWireSnapshotBytes(g)
			if e != nil {
				q.fail(e.Error())
				return
			}
			projection, ok := mmoTownProjection(g.preview.s, g.town.frame)
			after, _ := townWireSnapshotBytes(g)
			if !ok || !projection.InTown() || !bytes.Equal(before, after) {
				q.fail("authoritative render projection mutated durable farm")
				return
			}
		}
		q.startMove = world.Vec{X: b.town.frame.Self.X, Y: b.town.frame.Self.Y}
		for _, dir := range []struct {
			d      protocol.Direction
			dx, dy float64
		}{{protocol.DirectionRight, 26.25, 0}, {protocol.DirectionLeft, -26.25, 0}, {protocol.DirectionUp, 0, -26.25}, {protocol.DirectionDown, 0, 26.25}} {
			if r.TownSweepClear(q.startMove, q.startMove.Add(world.Vec{X: dir.dx, Y: dir.dy})) {
				q.moveDir = dir.d
				break
			}
		}
		if q.moveDir == "" {
			q.fail("no native movement direction from arrival")
			return
		}
		townWireInput(b, protocol.DirectionStop)
		townWireInput(b, q.moveDir)
		q.advance()
	case 4:
		if !townWireModeReady(a, "town-001") || !townWireModeReady(b, "town-001") {
			return
		}
		peer, ok := townWirePeer(a, b.town.joined.PublicActorID)
		if !ok || world.Dist2(q.startMove, world.Vec{X: peer.X, Y: peer.Y}) < 18*18 {
			return
		}
		townWireInput(b, protocol.DirectionStop)
		q.advance()
	case 5:
		if !townWireModeReady(a, "town-001") || !townWireModeReady(b, "town-001") || b.town.frame.Self.Motion != protocol.MotionIdle {
			return
		}
		peer, ok := townWirePeer(a, b.town.joined.PublicActorID)
		if !ok || peer.Motion != protocol.MotionIdle || world.Dist2(q.startMove, world.Vec{X: peer.X, Y: peer.Y}) < 18*18 {
			return
		}
		// Assert actual interpolation/nameplate presentation has separated
		// peer feet before capturing, not just raw server membership.
		separated := func(g *mmoShell, id string) bool {
			pos := world.Vec{X: g.town.frame.Self.X, Y: g.town.frame.Self.Y}
			for _, p := range g.town.panel.peers.Poses(time.Now()) {
				if p.ID == id {
					return world.Dist2(pos, world.Vec{X: p.X, Y: p.Y}) >= 14*14
				}
			}
			return false
		}
		if !separated(a, b.town.joined.PublicActorID) || !separated(b, a.town.joined.PublicActorID) {
			return
		}
		q.mark("same-channel")
	case 6:
		// F6 while in town opens the existing channel panel; actual selector
		// still requires a valid fetched occupancy row before join callback.
		b.town.panel.open = true
		b.town.panel.refreshChannels()
		q.advance()
	case 7:
		if b.pending != nil || b.town.panel.loading {
			return
		}
		q.f.staleGet.Store(true)
		if e := townWireChoose(b, "town-002"); e != nil {
			q.fail("B switch selection: " + e.Error())
			return
		}
		q.advance()
	case 8:
		// Simulate a deliberate retry rather than spending a shared join/WS
		// burst several times in the same instant. Real limiter is 2/s.
		if b.pending != nil || b.town.mode != "recover_join" || time.Since(q.phaseAt) < 1100*time.Millisecond {
			return
		}
		if q.f.staleHits.Load() != 1 || b.town.revisionFloor < q.f.baseline[1].Revision || b.town.hasFrame || b.town.conn != nil || b.movement.socket != nil || !b.townBlocksFarm() || len(b.town.panel.peers.Poses(time.Now())) != 0 {
			q.fail("stale post-join read did not fail closed at retained floor")
			return
		}
		b.tickMMORecovery(time.Now())
		if b.preview != nil || !b.recovery.active {
			q.fail("auto town recovery did not quarantine stale view")
			return
		}
		b.tickMMORecovery(b.recovery.next)
		q.advance()
	case 9:
		if !townWireModeReady(a, "town-001") || !townWireModeReady(b, "town-002") {
			return
		}
		if len(a.town.panel.peers.Poses(time.Now())) != 0 || len(b.town.panel.peers.Poses(time.Now())) != 0 {
			return
		}
		if b.loaded.Farm.Revision < q.f.baseline[1].Revision {
			q.fail("retry presented stale farm revision")
			return
		}
		b.tickMMORecovery(time.Now())
		q.mark("isolated-channels")
	case 10:
		if !townWireModeReady(b, "town-002") {
			return
		}
		q.oldFrame = b.town.frame
		q.oldGeneration = b.town.conn.Generation()
		// Actual socket shutdown; subsequent queued/terminal stream events
		// pass through the native poller, not direct selector replacement.
		until := time.Now().Add(300 * time.Millisecond)
		for len(b.town.frames) == 0 && time.Now().Before(until) {
			time.Sleep(5 * time.Millisecond)
		}
		if len(b.town.frames) == 0 {
			q.fail("no real buffered frame before close")
			return
		}
		_ = b.town.conn.Close()
		until = time.Now().Add(time.Second)
		for len(b.town.terminal) == 0 && time.Now().Before(until) {
			time.Sleep(5 * time.Millisecond)
		}
		if len(b.town.terminal) == 0 || len(b.town.frames) == 0 {
			q.fail("no simultaneous actual terminal and buffered frame")
			return
		}
		q.advance()
	case 11:
		if b.town.mode != "recover_join" || time.Since(q.phaseAt) < 1100*time.Millisecond {
			return
		}
		if b.town.hasFrame || b.town.conn != nil || len(b.town.panel.peers.Poses(time.Now())) != 0 || !b.townBlocksFarm() {
			q.fail("terminal exposed stale frame or farm input")
			return
		}
		b.tickMMORecovery(time.Now())
		if b.preview != nil || !b.recovery.active {
			q.fail("auto town recovery did not quarantine stale view")
			return
		}
		b.tickMMORecovery(b.recovery.next)
		q.advance()
	case 12:
		if !townWireModeReady(b, "town-002") {
			return
		}
		b.tickMMORecovery(time.Now())
		if b.town.conn.Generation() == q.oldGeneration {
			q.fail("old local generation reused")
			return
		}
		if accepted, e := b.town.panel.acceptSnapshot(q.oldGeneration, q.oldFrame.Snapshot, time.Now()); accepted || e != nil {
			q.fail("old generation resurrected")
			return
		}
		// Real town portal is south of arrival. Confirm native cardinal route
		// (destination cell itself can be a portal, stopping inside reach).
		feet := world.Vec{X: b.town.frame.Self.X, Y: b.town.frame.Self.Y}
		if r.TownPortalReach(feet) {
			townWireInput(b, protocol.DirectionStop)
		} else {
			townWireInput(b, protocol.DirectionStop)
			townWireInput(b, protocol.DirectionDown)
		}
		q.advance()
	case 13:
		if !townWireModeReady(b, "town-002") {
			return
		}
		feet := world.Vec{X: b.town.frame.Self.X, Y: b.town.frame.Self.Y}
		if r.TownPortalReach(feet) {
			townWireInput(b, protocol.DirectionStop)
		}
		if !b.townCanReturn() {
			return
		}
		b.beginTownLeave(false)
		q.advance()
	case 14:
		if b.pending != nil || b.town.mode != "" || b.movement.socket == nil || !b.farmMovementReady() {
			return
		}
		p, ok := b.movement.socket.LatestPose()
		if !ok || world.Dist2(q.f.exterior[1], world.Vec{X: p.X, Y: p.Y}) != 0 || b.preview.s.Player != q.f.exterior[1] || b.preview.s.TownVisit != nil || b.loaded.Farm.Revision != q.f.baseline[1].Revision {
			q.fail("return did not restore exact owned gate")
			return
		}
		if !townWireModeReady(a, "town-001") || len(a.town.panel.peers.Poses(time.Now())) != 0 {
			return
		}
		for i, g := range q.shells {
			before, e := townWireSnapshotBytes(g)
			if e != nil {
				q.fail(e.Error())
				return
			}
			actual, e := q.f.repo.GetFarm(context.Background(), g.auth.Account.ID, g.auth.FarmID)
			base := q.f.baseline[i]
			if e != nil || actual.Revision != base.Revision || !actual.LastSimulatedAt.Equal(base.LastSimulatedAt) || !bytes.Equal(actual.Data, base.Data) {
				q.fail("test-owned farm durable data changed")
				return
			}
			state, e := domain.Decode(domain.Farm{SchemaVersion: actual.SchemaVersion, LastSimulatedAt: actual.LastSimulatedAt, Data: actual.Data})
			if e != nil || state.Player != q.f.exterior[i] || state.InTown() || state.InInterior() || len(before) == 0 {
				q.fail("private checkpoint invalid")
				return
			}
			expected, e := json.Marshal(state)
			if e != nil || !bytes.Equal(before, expected) {
				q.fail("shell private snapshot diverged from owned committed data")
				return
			}
		}
		q.f.repo.mu.Lock()
		writes, tool := q.f.repo.writes, q.f.repo.toolWrites
		q.f.repo.mu.Unlock()
		if writes != 2 || tool != 0 {
			q.fail(fmt.Sprintf("unexpected durable writes=%d tool=%d", writes, tool))
			return
		}
		q.mark("private-return")
	}
}

// Actual shell callbacks and real local TCP end-to-end. It does not call Draw,
// allocate textures or pretend physical input; renderer testing is separate.
func TestMMOTownNativeShellRealTCP(t *testing.T) {
	f := newTownWireFixture(t)
	q := newTownWireRun(t, f, true, "")
	defer q.close()
	for q.err == nil && q.phase != 15 {
		q.step()
		time.Sleep(10 * time.Millisecond)
	}
	if q.err != nil || q.phase != 15 {
		t.Fatalf("shell witness failed: %v", q.err)
	}
	t.Log("two synthetic accounts, actual production auth/HTTP/WS, same-channel peers, switched room and stale GET/terminal recovery, exact portal return; no renderer or physical input")
}

type townWireGPU struct {
	q             *townWireRun
	width, height int
	out           string
	off           *e.Image
}

func (w *townWireGPU) Layout(_, _ int) (int, int) { return 1280, 720 }
func (w *townWireGPU) Update() error {
	w.q.step()
	if w.q.err != nil {
		return w.q.err
	}
	if w.q.phase == 15 && w.q.capture == "" {
		return e.Termination
	}
	return nil
}
func (w *townWireGPU) Draw(dst *e.Image) {
	if w.q.err != nil {
		return
	}
	for i, g := range w.q.shells {
		if g.preview == nil {
			continue
		}
		before, e := townWireSnapshotBytes(g)
		if e != nil {
			w.q.err = e
			return
		}
		target := dst
		if i == 1 {
			if w.off == nil {
				w.off = eImageTownWire()
			}
			target = w.off
		}
		g.Draw(target)
		after, e := townWireSnapshotBytes(g)
		if e != nil || !bytes.Equal(before, after) {
			w.q.fail("actual Draw altered private snapshot")
			return
		}
		if w.q.capture != "" {
			writer := mmoNativeWitness{out: w.out, width: w.width, height: w.height}
			if e = writer.write(target, fmt.Sprintf("town-wire-%s-%d", w.q.capture, i+1)); e != nil {
				w.q.err = e
				return
			}
		}
	}
	w.q.capture = ""
}
func eImageTownWire() *e.Image { return e.NewImage(1280, 720) }

// Optional genuine renderer witness with local owner-authorized artwork.
// No generated fixture textures, fake pixel capture or publication.
func TestMMOTownNativeGPU(t *testing.T) {
	if os.Getenv("COZY_MMO_TOWN_GPU") != "1" {
		t.Skip("opt-in native two-client town renderer witness")
	}
	assets, out := os.Getenv("COZY_QA_ASSETS"), os.Getenv("COZY_QA_PRIVATE_OUTPUT")
	if assets == "" || out == "" {
		t.Skip("requires authorized private assets and output directory")
	}
	if st, e := os.Stat(out); e != nil || !st.IsDir() {
		t.Fatal("private output directory missing")
	}
	width, height := 1280, 720
	if os.Getenv("COZY_MMO_WIDTH") == "960" {
		width, height = 960, 600
	}
	f := newTownWireFixture(t)
	q := newTownWireRun(t, f, false, assets)
	defer q.close()
	w := &townWireGPU{q: q, width: width, height: height, out: out}
	e.SetWindowSize(width, height)
	e.SetRunnableOnUnfocused(true)
	if err := e.RunGame(w); err != nil {
		t.Fatal(err)
	}
	if q.err != nil || q.phase != 15 || q.capture != "" {
		t.Fatalf("native renderer witness incomplete: phase=%d error=%v", q.phase, q.err)
	}
}
