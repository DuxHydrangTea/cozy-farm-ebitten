package client

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/auth"
	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/farmdelta"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/server"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/realtime"
	r "cozyfarm.local/golang/internal/world/river"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// Actual client adapter, real authenticated HTTP/WS/cadence service and
// local disposable PostgreSQL schema. No player save/account is read.
func TestPostgresClientCadenceRuntime(t *testing.T) {
	testPostgresClientCadenceRuntime(t, false, false)
}
func TestPostgresClientCadenceV3Runtime(t *testing.T) {
	testPostgresClientCadenceRuntime(t, true, false)
}
func TestPostgresClientCadenceV31Runtime(t *testing.T) {
	testPostgresClientCadenceRuntime(t, true, true)
}
func testPostgresClientCadenceRuntime(t *testing.T, v3, delta bool) {
	t.Setenv("COZY_MMO_FARM_WS_V3_CLIENT", "")
	t.Setenv("COZY_MMO_FARM_WS_V3_SERVER", "")
	t.Setenv("COZY_MMO_FARM_WS_V31_CLIENT", "")
	t.Setenv("COZY_MMO_FARM_WS_V31_SERVER", "")
	if delta {
		t.Setenv("COZY_MMO_FARM_WS_V31_CLIENT", "1")
		t.Setenv("COZY_MMO_FARM_WS_V31_SERVER", "1")
	}
	if v3 {
		t.Setenv("COZY_MMO_FARM_WS_V3_CLIENT", "1")
		t.Setenv("COZY_MMO_FARM_WS_V3_SERVER", "1")
	}

	dsn := os.Getenv("COZYFARM_MMO_TEST_DSN")
	if dsn == "" {
		t.Skip("local disposable PG required")
	}
	cfg, e := pgx.ParseConfig(dsn)
	local := func(s string) bool { ip := net.ParseIP(s); return ip != nil && ip.IsLoopback() }
	if e != nil || !local(cfg.Host) || !(cfg.Database == "cozyfarm_mmo_dev" || strings.HasSuffix(cfg.Database, "_test")) {
		t.Fatal("unsafe database")
	}
	for _, fb := range cfg.Fallbacks {
		if fb == nil || !local(fb.Host) {
			t.Fatal("unsafe fallback")
		}
	}
	timeout := 120 * time.Second
	if v3 && os.Getenv("COZY_MMO_V3_MIXED_COUNT") != "" {
		timeout = 12 * time.Minute
	}
	ctx, stop := context.WithTimeout(context.Background(), timeout)
	defer stop()
	admin := stdlib.OpenDB(*cfg)
	defer admin.Close()
	var nonce [8]byte
	if _, e = rand.Read(nonce[:]); e != nil {
		t.Fatal(e)
	}
	schema := "cozyfarm_cadence_client_" + hex.EncodeToString(nonce[:])
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, e = admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); e != nil {
		t.Fatal("create schema")
	}
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if _, e := admin.ExecContext(c, "DROP SCHEMA "+quoted+" CASCADE"); e != nil {
			t.Error("cleanup schema")
		}
	}()
	cfg = cfg.Copy()
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	db.SetMaxOpenConns(8)
	var current string
	if e = db.QueryRowContext(ctx, "SELECT current_schema()").Scan(&current); e != nil || current != schema {
		t.Fatal("not owned schema")
	}
	repo := storage.New(db)
	if e = repo.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	epoch := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	clock := realtime.NewFakeClock(epoch)
	h, e := server.NewCadenceTownHTTP(ctx, repo, clock, auth.ServiceOptions{}, town.NewService(town.RiverNavigator{}))
	if e != nil {
		t.Fatal(e)
	}
	httpServer := httptest.NewServer(h)
	defer httpServer.Close()
	defer h.Close()
	api, e := New(httpServer.URL)
	if e != nil {
		t.Fatal(e)
	}
	pw, e := auth.GenerateToken()
	if e != nil {
		t.Fatal(e)
	}
	a, e := api.Register(ctx, "pink_cadence_a", pw)
	if e != nil {
		t.Fatal("register", e)
	}
	fetch := func(a Auth) (Auth, Loaded, *r.State) {
		t.Helper()
		next, loaded, e := Fetch(ctx, api, a)
		if e != nil {
			t.Fatal("read", e)
		}
		s, e := domain.Decode(domain.Farm{SchemaVersion: loaded.Farm.SchemaVersion, LastSimulatedAt: loaded.Farm.LastSimulatedAt, Data: loaded.Farm.Snapshot})
		if e != nil {
			t.Fatal("decode", e)
		}
		return next, loaded, s
	}
	open := func(a Auth) (*FarmSocket, CadenceTransport, CadenceLease) {
		t.Helper()
		opener := api.OpenFarmSocket
		if v3 {
			opener = api.OpenFarmPredictionSocket
		}
		s, e := opener(ctx, a)
		if e == nil && ((s.v3 != nil) != v3 || s.CadenceDeltaEnabled() != delta) {
			t.Fatal("wrong negotiated cadence version")
		}
		if e != nil {
			t.Fatal("socket", e)
		}
		t.Cleanup(s.Close)
		transport, e := api.BindFarmActions(s, a)
		if e != nil {
			t.Fatal("bind", e)
		}
		l, ok := transport.CadenceLease()
		if !ok {
			t.Fatal("lease")
		}
		return s, transport, l
	}
	socket, transport, lease := open(a)
	defer socket.Close()
	a, loaded, state := fetch(a)
	tile := r.At(59, 94)
	seed := r.SeedItem(r.CropWheat)
	produce := r.ProduceItem(r.CropWheat)
	initialSeed := state.BagQty(seed)
	// Real cancel-tombstone before a delayed ARM under the same generation.
	q, _ := NewToolIntent(loaded.Farm.Revision, protocol.CommandSow, tile.Row, tile.Col, 0)
	var absent CadenceTracker
	late, e := absent.Begin(q, lease)
	if e != nil {
		t.Fatal(e)
	}
	absent.Fail(*late)
	st := absent.Status(lease)
	raw, e := transport.SendCadence(ctx, *st)
	if e != nil {
		t.Fatal("absent status", e)
	}
	tomb, read, e := absent.Accept(*st, raw)
	if e != nil || read || tomb == nil || tomb.Operation != CadenceCancel {
		t.Fatal("tombstone required", e)
	}
	raw, e = transport.SendCadence(ctx, *tomb)
	if e != nil {
		t.Fatal("cancel tombstone", e)
	}
	if _, read, e = absent.Accept(*tomb, raw); e != nil || !read {
		t.Fatal("tombstone terminal", e)
	}
	a, loaded, state = fetch(a)
	if !absent.ConfirmRead(lease, loaded.Farm.Revision) {
		t.Fatal("tombstone read")
	}
	lateRaw, lateErr := transport.SendCadence(ctx, *late)
	if lateErr == nil {
		var ack protocol.FarmActionAck
		if json.Unmarshal(lateRaw, &ack) != nil || ack.Phase != protocol.ActionCancelled {
			t.Fatal("delayed ARM not refused")
		}
	}
	a, loaded, state = fetch(a)
	if loaded.Farm.Revision != q.ExpectedRevision || state.BagQty(seed) != initialSeed || state.Fields[tile.ID()].Planted {
		t.Fatal("late arm changed state")
	}
	var cancelledCount int
	if e = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", a.FarmID, q.RequestID).Scan(&cancelledCount); e != nil || cancelledCount != 0 {
		t.Fatal("tombstone minted receipt")
	}
	// Direct timed command must fail, not use the compatibility path.
	direct, _ := NewToolIntent(loaded.Farm.Revision, protocol.CommandSow, tile.Row, tile.Col, 0)
	if _, e = api.Command(ctx, a.AccessToken, direct); e == nil {
		t.Fatal("direct tool bypass")
	}
	var he *Error
	if !errors.As(e, &he) || he.Code != "CADENCE_REQUIRED" {
		t.Fatal("unexpected direct rejection", e)
	}

	// All actual tool effects use arm+release+status and authoritative GET.
	run := func(a Auth, loaded Loaded, transport CadenceTransport, lease CadenceLease, kind protocol.CommandType, target r.Cell, hold time.Duration, surface SurfaceReceiptWitness) (Auth, Loaded, *r.State, protocol.CommandRequest, []byte) {
		t.Helper()
		q, e := NewToolIntent(loaded.Farm.Revision, kind, target.Row, target.Col, 0)
		if e != nil {
			t.Fatal("intent", e)
		}
		var tracker CadenceTracker
		arm, e := tracker.BeginWithSurface(q, lease, surface)
		if e != nil {
			t.Fatal("tracker begin", e)
		}
		if delta {
			transport.(*BoundFarmActions).socket.PrepareCadenceDelta(*arm, loaded)
		}
		raw, e := transport.SendCadence(ctx, *arm)
		if e != nil {
			var coded *ActionFailure
			if errors.As(e, &coded) {
				t.Fatalf("actual arm %s status=%d code=%s", kind, coded.Status, coded.Code)
			}
			t.Fatal("actual arm", kind, e)
		}
		if _, read, e := tracker.Accept(*arm, raw); e != nil || read || tracker.Phase() != CadenceArmed {
			t.Fatal("actual arm ACK", kind, e)
		}
		if hold > 0 {
			time.Sleep(hold)
		}
		rel := tracker.Release(lease)
		if rel == nil {
			t.Fatal("release ticket")
		}
		releaseAt := time.Now()
		raw, e = transport.SendCadence(ctx, *rel)
		if e != nil {
			t.Fatal("actual release", kind, e)
		}
		if _, read, e := tracker.Accept(*rel, raw); e != nil || read || tracker.Phase() != CadenceScheduled {
			t.Fatal("scheduled not pending", kind, e)
		}
		// Poll no faster than the real account command limiter; do not
		// infer a commit from an elapsed visual swing.
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			if v3 {
				bound := transport.(*BoundFarmActions)
				for !bound.socket.CadenceReceiptReady(q) && time.Now().Before(deadline) {
					time.Sleep(2 * time.Millisecond)
				}
				if !bound.socket.CadenceReceiptReady(q) {
					t.Fatal("no committed push", kind, bound.socket.Err())
				}
			} else {
				time.Sleep(250 * time.Millisecond)
			}
			s := tracker.Status(lease)
			if s == nil {
				t.Fatal("status ticket", tracker.Phase())
			}
			raw, e = transport.SendCadence(ctx, *s)
			if e != nil {
				tracker.Fail(*s)
				continue
			}
			next, read, e := tracker.Accept(*s, raw)
			if e != nil {
				t.Fatal("status invalid", kind, e)
			}
			if next != nil {
				t.Fatal("unexpected terminal absence/tombstone after actual release", kind)
			}
			if read {
				if kind == protocol.CommandHarvest {
					t.Logf("v3=%v harvest release->receipt=%s receipt=%dB", v3, time.Since(releaseAt), len(raw))
				}
				rec, ok := tracker.Receipt()
				if !ok {
					t.Fatal("action canceled unexpectedly", kind)
				}
				var reconstructed Loaded
				if delta {
					bound := transport.(*BoundFarmActions)
					d := bound.socket.TakeCadenceDelta(&tracker)
					if d == nil {
						t.Fatal("no delta for valid starter action", kind)
					}
					reconstructed, e = d.Apply(a, loaded)
					if e != nil {
						t.Fatal("delta apply", kind, e)
					}
					t.Logf("v3.1 %s patch=%dB receipt=%dB", kind, len(d.event.Patch), len(raw))
				}
				// Lose the response locally, query the exact old intent.
				again, e := transport.SendCadence(ctx, CadenceTicket{Operation: CadenceStatus, Intent: q, Lease: lease})
				if e != nil || !bytes.Equal(again, raw) {
					t.Fatal("receipt replay changed", kind, e)
				}
				nextA, newLoaded, state := fetch(a)
				if delta {
					got, _, de := farmdelta.Canonical(reconstructed.Farm.Snapshot)
					want, _, we := farmdelta.Canonical(newLoaded.Farm.Snapshot)
					if de != nil || we != nil || !bytes.Equal(got, want) || reconstructed.Farm.Revision != newLoaded.Farm.Revision || !reconstructed.Farm.LastSimulatedAt.Equal(newLoaded.Farm.LastSimulatedAt) {
						t.Fatal("delta/full projection mismatch", kind, de, we)
					}
				}
				if newLoaded.Farm.Revision < rec.Revision || !tracker.ConfirmRead(lease, newLoaded.Farm.Revision) {
					t.Fatal("read floor", kind)
				}
				time.Sleep(450 * time.Millisecond)      // native recovery, not a client timestamp
				clock.Set(clock.Now().Add(time.Second)) // trusted QA UTC progresses; game clock is otherwise pinned
				return nextA, newLoaded, state, q, raw
			}
		}
		t.Fatalf("timed out awaiting %s", kind)
		return Auth{}, Loaded{}, nil, protocol.CommandRequest{}, nil
	}
	a, loaded, state, sowID, sowReceipt := run(a, loaded, transport, lease, protocol.CommandSow, tile, 0, SurfaceReceiptWitness{})
	if !state.Fields[tile.ID()].Planted || state.BagQty(seed) != initialSeed-1 {
		t.Fatal("sow delta")
	}
	a, loaded, state, _, _ = run(a, loaded, transport, lease, protocol.CommandWater, tile, 450*time.Millisecond, SurfaceReceiptWitness{})
	if state.Fields[tile.ID()].Moist != 100 {
		t.Fatal("water delta")
	}
	// Select a genuine ready hoe target from the committed QA projection.
	pose, _ := socket.LatestPose()
	var hoe r.Cell
	found := false
	for row := tile.Row - 4; row <= tile.Row+4 && !found; row++ {
		for col := tile.Col - 4; col <= tile.Col+4; col++ {
			at := r.At(row, col)
			if !at.Valid() || state.Fields[at.ID()].Planted {
				continue
			}
			test, _ := NewToolIntent(loaded.Farm.Revision, protocol.CommandHoe, row, col, 0)
			i, e := domain.PrepareToolIntent(protocol.ToolActionRequest(test))
			if e != nil {
				continue
			}
			if _, e = domain.LockTool(state, state.Player, i); e == nil {
				hoe = at
				found = true
				break
			}
		}
	}
	if !found {
		t.Fatal("no valid hoe target near actual player", pose.X, pose.Y)
	}
	a, loaded, state, _, _ = run(a, loaded, transport, lease, protocol.CommandHoe, hoe, 0, SurfaceReceiptWitness{})
	if _, ok := state.Fields[hoe.ID()]; !ok {
		t.Fatal("hoe did not create plot")
	}
	// New authenticated socket generation cannot re-arm the prior intent.
	socket.Close()
	socket2, transport2, lease2 := open(a)
	defer socket2.Close()
	if lease2.Generation == lease.Generation {
		t.Fatal("generation did not change")
	}
	replay, e := transport2.SendCadence(ctx, CadenceTicket{Operation: CadenceStatus, Intent: sowID, Lease: lease2})
	if e != nil || !bytes.Equal(replay, sowReceipt) {
		t.Fatal("cross-generation receipt lookup", e)
	}
	oldAccess := a.AccessToken
	clock.Set(epoch.Add(301 * time.Minute))
	a, loaded, state = fetch(a)
	if a.AccessToken == oldAccess {
		t.Fatal("QA clock advance should force token refresh")
	}
	// A refreshed token never inherits an old socket generation.
	socket2.Close()
	socket3, transport3, lease3 := open(a)
	defer socket3.Close()
	if lease3.Generation == lease2.Generation {
		t.Fatal("refresh retained old generation")
	}
	replay, e = transport3.SendCadence(ctx, CadenceTicket{Operation: CadenceStatus, Intent: sowID, Lease: lease3})
	if e != nil || !bytes.Equal(replay, sowReceipt) {
		t.Fatal("receipt after refresh/reconnect", e)
	}
	a, loaded, state, _, _ = run(a, loaded, transport3, lease3, protocol.CommandHarvest, tile, 0, SurfaceReceiptWitness{})
	if state.BagQty(produce) != 100 || state.Fields[tile.ID()].Planted {
		t.Fatal("harvest delta")
	}
	// Fresh headerless plain M2 commands are forbidden, even with a live
	// socket. Verify the rejected distinct UUID leaves no receipt or mutation.
	base := loaded.Farm.Revision
	before := bytes.Clone(loaded.Farm.Snapshot)
	denied, e := NewShipmentCommand(base, protocol.CommandShip, int(produce), 40)
	if e != nil {
		t.Fatal("denied shipment fixture", e)
	}
	if _, e = api.Command(ctx, a.AccessToken, denied); e == nil || !errors.As(e, &he) || he.Status != 403 || he.Code != "FORBIDDEN" {
		t.Fatal("fresh headerless M2 shipment was not forbidden", e)
	}
	a, loaded, state = fetch(a)
	if loaded.Farm.Revision != base || !bytes.Equal(loaded.Farm.Snapshot, before) || state.BagQty(produce) != 100 || state.ShipQty(produce) != 0 {
		t.Fatal("rejected headerless shipment mutated authoritative snapshot")
	}
	var deniedCount int
	if e = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", a.FarmID, denied.RequestID).Scan(&deniedCount); e != nil || deniedCount != 0 {
		t.Fatal("rejected headerless shipment minted receipt")
	}

	// Plain M2 inventory uses the exact original live socket binding and
	// clientreceipt.Validate. The fresh successful request has a new UUID.
	ship, e := NewShipmentCommand(base, protocol.CommandShip, int(produce), 40)
	if e != nil || ship.RequestID == denied.RequestID {
		t.Fatal("fresh shipment fixture", e)
	}
	var intent ModeCommandIntent
	deadline := time.Now().Add(2 * time.Second)
	for {
		pose, witness, ok := socket3.StoppedWitness()
		if ok && witness == lease3 && pose.Revision == base {
			intent, e = NewModeCommandIntent(a, loaded, ModeFarm, ship, socket3, nil)
			if e == nil {
				break
			}
			if !errors.Is(e, ErrIndoorNotReady) && !errors.Is(e, ErrModeNotReady) {
				t.Fatal("shipment binding", e)
			}
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			t.Fatal("original post-harvest stopped lease not witnessed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if intent.binding != (commandBinding{lease3.Connection, lease3.Generation}) || intent.owner != a.Account.ID || intent.farm != a.FarmID {
		t.Fatal("shipment intent substituted original socket or owner")
	}
	// A periodic Stop can overlap owned GET preflight. Only positively
	// unsent preflight may be tried again on the SAME immutable binding;
	// never repeat an uncertain or server-rejected fresh POST.
	var o CommandOutcome
	deadline = time.Now().Add(2 * time.Second)
	for {
		o = ExecuteModeCommand(ctx, api, a, intent, socket3, nil, false)
		if !modeNotSent(o.CommandErr) || o.RetrySame || o.Receipt != nil || o.Auth != a || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if o.Receipt == nil || o.Receipt.Revision != base+1 || o.ReadErr != nil || o.CommandErr != nil || o.Loaded.Farm.Revision != base+1 {
		t.Fatal("bound shipment", o.CommandErr, o.ReadErr)
	}
	a, loaded, state = fetch(o.Auth)
	if loaded.Farm.Revision != base+1 || state.BagQty(produce) != 60 || state.ShipQty(produce) != 40 {
		t.Fatal("bound shipment actual delta")
	}
	if e = api.Logout(ctx, a); e != nil {
		t.Fatal(e)
	}
	// Separate synthetic strike fixture starts at a genuine reachable
	// authored resource contact, set only by trusted QA storage before WS.
	b, e := api.Register(ctx, "pink_cadence_strike", pw)
	if e != nil {
		t.Fatal("strike register", e)
	}
	b, bLoaded, bState := fetch(b)
	var node r.SurfaceResource
	found = false
	bState.SurfaceResources(func(n r.SurfaceResource) bool {
		if found {
			return false
		}
		for row := n.Anchor.Row - 2; row <= n.Anchor.Row+2 && !found; row++ {
			for col := n.Anchor.Col - 2; col <= n.Anchor.Col+2; col++ {
				at := r.At(row, col)
				if !at.Valid() {
					continue
				}
				candidate := *bState
				if !candidate.FarmSweepClear(at.Center(), at.Center()) {
					continue
				}
				intentQ, _ := NewToolIntent(bLoaded.Farm.Revision, protocol.CommandStrikeSurface, n.Anchor.Row, n.Anchor.Col, 0)
				i, e := domain.PrepareToolIntent(protocol.ToolActionRequest(intentQ))
				if e != nil {
					continue
				}
				if _, e = domain.LockTool(&candidate, at.Center(), i); e != nil {
					continue
				}
				if !bState.CommitFarmPose(at.Center()) {
					continue
				}
				node = n
				found = true
				break
			}
		}
		return !found
	})
	if !found {
		t.Fatal("no legitimate resource contact fixture")
	}
	encoded, e := json.Marshal(bState)
	if e != nil {
		t.Fatal(e)
	}
	_, e = repo.Apply(ctx, b.Account.ID, b.FarmID, "__qa_fixture_pose", bLoaded.Farm.Revision, sha256.Sum256([]byte("qa trusted surface fixture")), func(s storage.Snapshot) (storage.Snapshot, []byte, error) {
		s.Data = encoded
		return s, []byte(`{"fixture":true}`), nil
	})
	if e != nil {
		t.Fatal("trusted fixture", e)
	}
	b, bLoaded, bState = fetch(b)
	bs, bt, bl := open(b)
	defer bs.Close()
	startQty := bState.BagQty(node.Item)
	witness := SurfaceReceiptWitness{ItemID: int(node.Item), Quantity: node.Quantity}
	for hit := 1; hit <= node.Remaining; hit++ {
		b, bLoaded, bState, _, _ = run(b, bLoaded, bt, bl, protocol.CommandStrikeSurface, node.Anchor, 0, witness)
		current, ok := bState.SurfaceResourceAt(node.Anchor)
		if hit < node.Remaining {
			if !ok || current.Remaining != node.Remaining-hit || bState.BagQty(node.Item) != startQty {
				t.Fatal("one strike must damage exactly once, no early reward")
			}
		} else if bState.BagQty(node.Item) != startQty+node.Quantity {
			t.Fatal("depletion reward not exact")
		}
	}
	if e = api.Logout(ctx, b); e != nil {
		t.Fatal(e)
	}
	if v3 {
		t.Run("mixed-v2-v3-fault-proxy", func(t *testing.T) {
			var proxyCounts v3ProxyCounts
			proxy := proxyCounts.newProxy(t, httpServer.URL, h)
			defer proxy.Close()
			v3API, e := New(proxy.URL)
			if e != nil {
				t.Fatal(e)
			}
			v2API, e := New(proxy.URL)
			if e != nil {
				t.Fatal(e)
			}
			v2API.cadenceV3 = false
			c, e := v3API.Register(ctx, "mai_v3_fault", pw)
			if e != nil {
				t.Fatal(e)
			}
			d, e := v2API.Register(ctx, "mai_v2_peer", pw)
			if e != nil {
				t.Fatal(e)
			}
			_, cl, cs := fetch(c)
			_, dl, ds := fetch(d)
			beforeOther, e := repo.GetFarm(ctx, d.Account.ID, d.FarmID)
			if e != nil {
				t.Fatal(e)
			}
			// Different accounts share the same server; v2 keeps old wire/HTTP.
			dsock, e := v2API.OpenFarmPredictionSocket(ctx, d)
			if e != nil {
				t.Fatal(e)
			}
			defer dsock.Close()
			if dsock.v3 != nil || !dsock.prediction {
				t.Fatal("legacy peer negotiated v3")
			}
			dbound, e := v2API.BindFarmActions(dsock, d)
			if e != nil {
				t.Fatal(e)
			}
			dlease, _ := dbound.CadenceLease()
			reject, _ := NewToolIntent(dl.Farm.Revision, protocol.CommandHarvest, 0, 0, 0)
			if _, e = dbound.SendCadence(ctx, CadenceTicket{Operation: CadenceArm, Intent: reject, Lease: dlease}); e == nil {
				t.Fatal("legacy reject")
			}
			sock, bound, lease := v3Reopen(t, ctx, v3API, c, CadenceLease{})
			defer sock.Close()
			q, _ := NewToolIntent(cl.Farm.Revision, protocol.CommandSow, tile.Row, tile.Col, 0)
			var tracker CadenceTracker
			arm, e := tracker.Begin(q, lease)
			if e != nil {
				t.Fatal(e)
			}
			raw, e := bound.SendCadence(ctx, *arm)
			if e != nil {
				t.Fatal(e)
			}
			if _, _, e = tracker.Accept(*arm, raw); e != nil || tracker.Phase() != CadenceArmed {
				t.Fatal("arm", e)
			}
			// Drop RELEASE before it reaches server: no commit/receipt or seed loss.
			proxyCounts.mode.Store(v3DropRelease)
			rel := tracker.Release(lease)
			if _, e = bound.SendCadence(ctx, *rel); e == nil {
				t.Fatal("dropped release succeeded")
			}
			tracker.Fail(*rel)
			v3WaitClosed(t, sock)
			sock2, bound2, lease2 := v3Reopen(t, ctx, v3API, c, lease)
			defer sock2.Close()
			status := tracker.Status(lease2)
			if status == nil {
				t.Fatal("recovery status")
			}
			raw, e = bound2.SendCadence(ctx, *status)
			if e != nil {
				t.Fatal(e)
			}
			if _, read, e := tracker.Accept(*status, raw); e != nil || !read {
				t.Fatal("old generation did not resolve absence", e)
			}
			c, cl, newState := fetch(c)
			if !tracker.ConfirmRead(lease2, cl.Farm.Revision) || cl.Farm.Revision != q.ExpectedRevision || newState.BagQty(seed) != cs.BagQty(seed) || newState.Fields[tile.ID()].Planted {
				t.Fatal("precommit disconnect mutated farm")
			}
			var receipts int
			if e = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", c.FarmID, q.RequestID).Scan(&receipts); e != nil || receipts != 0 {
				t.Fatal("precommit receipt", receipts, e)
			}
			// Commit a new intent but drop its committed event on the wire. No
			// application gets the receipt via WS; status after reconnect must replay it.
			q2, _ := NewToolIntent(cl.Farm.Revision, protocol.CommandSow, tile.Row, tile.Col, 0)
			arm, e = tracker.Begin(q2, lease2)
			if e != nil {
				t.Fatal(e)
			}
			if delta {
				sock2.PrepareCadenceDelta(*arm, cl)
			}
			raw, e = bound2.SendCadence(ctx, *arm)
			if e != nil {
				t.Fatal(e)
			}
			if _, _, e = tracker.Accept(*arm, raw); e != nil {
				t.Fatal(e)
			}
			proxyCounts.mode.Store(v3DropCommit)
			rel = tracker.Release(lease2)
			raw, e = bound2.SendCadence(ctx, *rel)
			if e == nil {
				if _, _, e = tracker.Accept(*rel, raw); e != nil {
					t.Fatal(e)
				}
			} else {
				tracker.Fail(*rel)
			}
			v3WaitClosed(t, sock2)
			if sock2.CadenceReceiptReady(q2) || proxyCounts.dropped.Load() != 2 || delta && proxyCounts.deltaEvents.Load() != 1 {
				t.Fatal("fault proxy didn't drop exact commit")
			}
			tracker.Disconnect()
			sock3, bound3, lease3 := v3Reopen(t, ctx, v3API, c, lease2)
			defer sock3.Close()
			status = tracker.Status(lease3)
			if status == nil {
				t.Fatal("postcommit status")
			}
			raw = v3VerifyHTTPReplay(t, ctx, bound3, lease3, q2, nil)
			if _, read, e := tracker.Accept(*status, raw); e != nil || !read {
				t.Fatal("commit replay not accepted", e)
			}
			replay := v3VerifyHTTPReplay(t, ctx, bound3, lease3, q2, raw)
			if !bytes.Equal(raw, replay) {
				t.Fatal("replay drift")
			}
			c, cl, newState = fetch(c)
			if !tracker.ConfirmRead(lease3, cl.Farm.Revision) || cl.Farm.Revision != q2.ExpectedRevision+1 || !newState.Fields[tile.ID()].Planted || newState.BagQty(seed) != cs.BagQty(seed)-1 {
				t.Fatal("postcommit replay wrong delta")
			}
			if e = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", c.FarmID, q2.RequestID).Scan(&receipts); e != nil || receipts != 1 {
				t.Fatal("postcommit receipt count", receipts, e)
			}
			if delta {
				// Wrong base hash cannot invalidate a legitimate action;
				// exact receipt remains with a receipt-only reason.
				time.Sleep(450 * time.Millisecond)
				clock.Set(clock.Now().Add(time.Second))
				badBase, _ := NewToolIntent(cl.Farm.Revision, protocol.CommandWater, tile.Row, tile.Col, 0)
				arm, e = tracker.Begin(badBase, lease3)
				if e != nil {
					t.Fatal(e)
				}
				sock3.PrepareCadenceDelta(*arm, cl)
				sock3.v3.mu.Lock()
				sock3.v3.deltaPrime.hash = "sha256:" + strings.Repeat("0", 64)
				sock3.v3.mu.Unlock()
				raw, e = bound3.SendCadence(ctx, *arm)
				if e != nil {
					t.Fatal(e)
				}
				if _, _, e = tracker.Accept(*arm, raw); e != nil {
					t.Fatal(e)
				}
				rel = tracker.Release(lease3)
				raw, e = bound3.SendCadence(ctx, *rel)
				if e != nil {
					t.Fatal(e)
				}
				if _, _, e = tracker.Accept(*rel, raw); e != nil {
					t.Fatal(e)
				}
				wait := time.Now().Add(5 * time.Second)
				for !sock3.CadenceReceiptReady(badBase) && time.Now().Before(wait) {
					time.Sleep(3 * time.Millisecond)
				}
				status = tracker.Status(lease3)
				if status == nil {
					t.Fatal("missing fallback status")
				}
				raw, e = bound3.SendCadence(ctx, *status)
				if e != nil {
					t.Fatal(e)
				}
				if _, read, e := tracker.Accept(*status, raw); e != nil || !read {
					t.Fatal("base mismatch receipt", e)
				}
				if sock3.TakeCadenceDelta(&tracker) != nil || proxyCounts.lastDeltaFallback.Load() != "base_mismatch" {
					t.Fatal("wrong base not fallback", proxyCounts.lastDeltaFallback.Load())
				}
				c, cl, newState = fetch(c)
				if !tracker.ConfirmRead(lease3, cl.Farm.Revision) || newState.Fields[tile.ID()].Moist != 100 || cl.Farm.Revision != badBase.ExpectedRevision+1 {
					t.Fatal("valid water lost after base mismatch")
				}
				// Correct delta with a corrupted result hash: retain receipt,
				// discard detached candidate, full GET recovers exact commit.
				time.Sleep(450 * time.Millisecond)
				clock.Set(clock.Now().Add(time.Second))
				var target r.Cell
				found := false
				for row := tile.Row - 3; row <= tile.Row+3 && !found; row++ {
					for col := tile.Col - 3; col <= tile.Col+3; col++ {
						at := r.At(row, col)
						if !at.Valid() || newState.Fields[at.ID()].Planted {
							continue
						}
						test, _ := NewToolIntent(cl.Farm.Revision, protocol.CommandHoe, row, col, 0)
						intent, e := domain.PrepareToolIntent(protocol.ToolActionRequest(test))
						if e == nil {
							if _, e = domain.LockTool(newState, newState.Player, intent); e == nil {
								target = at
								found = true
								break
							}
						}
					}
				}
				if !found {
					t.Fatal("no valid hoe")
				}
				badResult, _ := NewToolIntent(cl.Farm.Revision, protocol.CommandHoe, target.Row, target.Col, 0)
				arm, e = tracker.Begin(badResult, lease3)
				if e != nil {
					t.Fatal(e)
				}
				sock3.PrepareCadenceDelta(*arm, cl)
				raw, e = bound3.SendCadence(ctx, *arm)
				if e != nil {
					t.Fatal(e)
				}
				if _, _, e = tracker.Accept(*arm, raw); e != nil {
					t.Fatal(e)
				}
				proxyCounts.mode.Store(v31CorruptDelta)
				rel = tracker.Release(lease3)
				raw, e = bound3.SendCadence(ctx, *rel)
				if e != nil {
					t.Fatal(e)
				}
				if _, _, e = tracker.Accept(*rel, raw); e != nil {
					t.Fatal(e)
				}
				wait = time.Now().Add(5 * time.Second)
				for !sock3.CadenceReceiptReady(badResult) && time.Now().Before(wait) {
					time.Sleep(3 * time.Millisecond)
				}
				status = tracker.Status(lease3)
				if status == nil {
					t.Fatal("missing corrupted status")
				}
				raw, e = bound3.SendCadence(ctx, *status)
				if e != nil {
					t.Fatal(e)
				}
				if _, read, e := tracker.Accept(*status, raw); e != nil || !read {
					t.Fatal("corrupt delta receipt invalid", e)
				}
				corrupted := sock3.TakeCadenceDelta(&tracker)
				if corrupted == nil || proxyCounts.corrupted.Load() != 1 {
					t.Fatal("proxy did not exercise corrupt delta")
				}
				if _, e = corrupted.Apply(c, cl); e == nil {
					t.Fatal("corrupt result hash installed")
				}
				c, cl, newState = fetch(c)
				if !tracker.ConfirmRead(lease3, cl.Farm.Revision) || cl.Farm.Revision != badResult.ExpectedRevision+1 {
					t.Fatal("corrupt delta failed recovery")
				}
				for _, intent := range []protocol.CommandRequest{badBase, badResult} {
					if e = db.QueryRowContext(ctx, "SELECT count(*) FROM farm_command_receipts WHERE farm_id=$1 AND request_id=$2", c.FarmID, intent.RequestID).Scan(&receipts); e != nil || receipts != 1 {
						t.Fatal("corrupt fallback receipt count", receipts, e)
					}
				}
				t.Log("delta actual PG fault proxy: committed delta dropped, mismatched base receipt-only, forged result hash rejected then exactly-once full GET")
			}
			afterOther, e := repo.GetFarm(ctx, d.Account.ID, d.FarmID)
			if e != nil || afterOther.Revision != beforeOther.Revision || !bytes.Equal(afterOther.Data, beforeOther.Data) || ds.BagQty(seed) != initialSeed {
				t.Fatal("v2 peer mutated or cross-owner event")
			}
			if _, ok := dsock.LatestPose(); !ok {
				t.Fatal("v2 peer disconnected")
			}
			t.Logf("mixed v2/v3 fault proxy: before RELEASE and committed event dropped; HTTP recovery exact one receipt, other farm byte-identical; counts=%v", proxyCounts.counts())
		})
	}
	if v3 {
		if fixture := os.Getenv("COZY_MMO_V3_QA_FIXTURE"); fixture != "" {
			t.Run("dense-harvest-ab", func(t *testing.T) { testDenseV3Harvest(t, ctx, fixture, httpServer.URL, h, repo, clock, pw, delta) })
			if delta && os.Getenv("COZY_MMO_V31_SLOT_LOAD") == "1" {
				t.Run("dense-slot-contention", func(t *testing.T) { testDenseV31Contention(t, ctx, fixture, httpServer.URL, h, repo, clock, pw, delta) })
			}
		}
	}
	if v3 {
		if count := os.Getenv("COZY_MMO_V3_MIXED_COUNT"); count != "" {
			n, e := strconv.Atoi(count)
			if e != nil {
				t.Fatal(e)
			}
			t.Run("many-mixed-sockets", func(t *testing.T) { testV3MixedMany(t, ctx, httpServer.URL, pw, n, repo, clock, delta) })
		}
	}
	t.Log("actual PG + TCP/WS client: late ARM tombstone, no direct bypass, sow/water/hoe/harvest, exact replay across generation, ship40, single strikes/depletion exact reward PASS")
}
