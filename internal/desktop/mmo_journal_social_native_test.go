//go:build !js

package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/domain"
	"cozyfarm.local/golang/internal/mmo/protocol"
	"cozyfarm.local/golang/internal/mmo/storage"
	"cozyfarm.local/golang/internal/mmo/town"
	"cozyfarm.local/golang/internal/world"
	r "cozyfarm.local/golang/internal/world/river"
)

type journalSocialNavigator struct {
	town.RiverNavigator
	spawn world.Vec
}

func (n journalSocialNavigator) Spawn() world.Vec { return n.spawn }

// Only fixture spawn changes, to a real collision-checked stance at the real
// authored NPC or garden board. Server movement, auth, mode, domain and actual
// wire POST/receipt/read remain production code. No purchased art.
func TestMMOJournalNearbyActualHoaGreetGift(t *testing.T) {
	f := newTownWireFixtureWithNavigator(t, func(now time.Time) town.Navigator {
		raw, e := domain.NewFarm(context.Background(), now)
		if e != nil {
			t.Fatal(e)
		}
		s, e := domain.Decode(raw)
		if e != nil {
			t.Fatal(e)
		}
		s.Player = r.FarmTownGate().Center()
		if !s.TryTravel() {
			t.Fatal("gate")
		}
		clock := r.RealtimeTownPoseTime(float64(time.Unix(s.Realtime.AppliedUnix, 0).UTC().Second()))
		pos, ok := s.AffinityResidentPositionAt("hoa", clock)
		if !ok {
			t.Fatal("Hoa schedule unavailable")
		}
		cell := r.Locate(pos)
		for dr := -1; dr <= 1; dr++ {
			for dc := -1; dc <= 1; dc++ {
				p := r.At(cell.Row+dr, cell.Col+dc).Center()
				s.Player = p
				if s.Fits(p) && s.NearbyAffinityResidentAt(clock) == "hoa" {
					return journalSocialNavigator{spawn: p}
				}
			}
		}
		t.Fatal("no authored reachable Hoa stance")
		return town.RiverNavigator{}
	})
	a := f.auth[0]
	item := r.ProduceItem(r.CropStrawberry)
	_, err := f.repo.Apply(context.Background(), a.Account.ID, a.FarmID, "qa-social-owned-gift", f.baseline[0].Revision, [32]byte{88}, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
		s, e := domain.Decode(domain.Farm{SchemaVersion: before.SchemaVersion, LastSimulatedAt: before.LastSimulatedAt, Data: before.Data})
		if e != nil {
			return storage.Snapshot{}, nil, e
		}
		s.Economy.Bag[item] = 3
		if e = s.ValidateLoaded(); e != nil {
			return storage.Snapshot{}, nil, e
		}
		before.Data, e = json.Marshal(s)
		return before, []byte(`{"qa_gift":true}`), e
	})
	if err != nil {
		t.Fatal(err)
	}
	q := newTownWireRun(t, f, true, "")
	defer q.close()
	g := q.shells[0]
	res := q.loaded[0]
	g.cachedPreview = &riverGame{s: res.state, ui: g.ui}
	if !g.installMMOSnapshot(res.loaded, res.state) {
		t.Fatal(g.notice)
	}
	g.openFarmMovement()
	wait := func(label string, ready func() bool) {
		t.Helper()
		end := time.Now().Add(12 * time.Second)
		for time.Now().Before(end) {
			g.poll()
			g.pollTownStream()
			if g.movement.socket != nil {
				if p, ok := g.movement.socket.LatestPose(); ok {
					g.acceptFarmPose(p)
				}
				g.movement.socket.SetDirection(protocol.DirectionStop)
			}
			if ready() {
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatalf("%s mode=%s notice=%s pending=%v", label, g.town.mode, g.notice, g.pending != nil)
	}
	wait("farm gate", g.canJoinTown)
	g.openTownChooser()
	wait("channels", func() bool { return g.pending == nil && !g.town.panel.loading })
	if e := townWireChoose(g, "town-001"); e != nil {
		t.Fatal(e)
	}
	wait("town ready", func() bool { return townWireModeReady(g, "town-001") && g.pending == nil })
	socket := g.town.conn
	feet := g.preview.s.Player
	perform := func(id string, kind protocol.CommandType) {
		t.Helper()
		// Open exact nearby F3/E helper; no synthetic client pose or local action.
		if !g.openMMONearbySocial() {
			t.Fatal("open nearby", id, g.notice)
		}
		serial := g.journal.readSerial
		g.startJournalRead(g.journal.scope)
		wait("owned nearby GET", func() bool {
			return g.pending == nil && g.journal.readSerial > serial && g.journal.ui.ready(g.journalContext(time.Now()))
		})
		c := g.journalContext(time.Now())
		j := &g.journal.ui
		j.focus = id
		if _, ok := journalFind(j.rows(c), id); !ok {
			t.Fatal("missing real nearby action", id)
		}
		journalStep(j, c, mmoJournalInput{Neutral: true})
		journalStep(j, c, mmoJournalInput{Activate: true})
		journalStep(j, c, mmoJournalInput{Neutral: true})
		journalStep(j, c, mmoJournalInput{DX: 1})
		intent, _ := journalStep(j, c, mmoJournalInput{Activate: true})
		if intent == nil || intent.Type != kind || intent.Lease.TownGeneration == 0 {
			t.Fatal("intent mismatch", intent)
		}
		rev := g.loaded.Farm.Revision
		if !g.submitMMOJournalIntent(g.journal.scope, c, intent) {
			t.Fatal("send", g.notice)
		}
		wait("owned receipt and read", func() bool { return g.pending == nil && g.loaded.Farm.Revision == rev+1 })
		if g.preview.s.Player != feet || g.town.conn != socket || g.movement.socket != nil || g.acknowledgedFloor[g.commandOwner()] != rev+1 {
			t.Fatal("private farm/town lease changed")
		}
	}
	if g.preview.s.KitchenUnlocks().MetChef {
		t.Fatal("unexpected prior meeting")
	}
	perform("greet:hoa", protocol.CommandResidentGreet)
	if !g.preview.s.KitchenUnlocks().MetChef || g.preview.s.ResidentAffinity("hoa", 0).Score != 1 {
		t.Fatal("greet did not unlock chef")
	}
	perform(fmt.Sprintf("gift:hoa:%d", item), protocol.CommandResidentGift)
	v := g.preview.s.ResidentAffinity("hoa", 0)
	if v.Score != 6 || !v.GiftToday || g.preview.s.BagQty(item) != 2 {
		t.Fatal("gift did not consume exactly one real unit", v.Score, g.preview.s.BagQty(item))
	}
}

func TestMMOJournalNearbyGardenActualDonateClaimCeremony(t *testing.T) {
	f := newTownWireFixtureWithNavigator(t, func(time.Time) town.Navigator { return journalSocialNavigator{spawn: r.At(4, 43).Center()} })
	for i, a := range f.auth {
		_, err := f.repo.Apply(context.Background(), a.Account.ID, a.FarmID, "qa-garden-owned-setup", f.baseline[i].Revision, [32]byte{byte(41 + i)}, func(before storage.Snapshot) (storage.Snapshot, []byte, error) {
			s, e := domain.Decode(domain.Farm{SchemaVersion: before.SchemaVersion, LastSimulatedAt: before.LastSimulatedAt, Data: before.Data})
			if e != nil {
				return storage.Snapshot{}, nil, e
			}
			s.Wood = 5
			if i == 1 {
				// Trusted completed project fixture. This bypasses only prior setup,
				// not current claim eligibility, transaction, ceremony or wire transport.
				costs := r.GardenAmounts{Wood: 20, Stone: 8, Wheat: 600, Coins: 12000}
				s.CommunityGarden = &r.GardenProgress{ID: r.GardenProjectID, SchemaVersion: 1, UnitEconomy: true, Phase: r.GardenCompleted, Cost: costs, Donated: costs, FundedMinute: 1, ReadyMinute: 360, CompletedMinute: 360, NextClaimDawnDay: 0}
			}
			if e = s.ValidateLoaded(); e != nil {
				return storage.Snapshot{}, nil, e
			}
			before.Data, e = json.Marshal(s)
			return before, []byte(`{"qa_garden":true}`), e
		})
		if err != nil {
			t.Fatal("garden fixture", i, err)
		}
	}
	q := newTownWireRun(t, f, true, "")
	defer q.close()
	for i, g := range q.shells {
		res := q.loaded[i]
		g.cachedPreview = &riverGame{s: res.state, ui: g.ui}
		if !g.installMMOSnapshot(res.loaded, res.state) {
			t.Fatal(g.notice)
		}
		g.openFarmMovement()
		wait := func(label string, ready func() bool) {
			t.Helper()
			end := time.Now().Add(12 * time.Second)
			for time.Now().Before(end) {
				g.poll()
				g.pollTownStream()
				if g.movement.socket != nil {
					if p, ok := g.movement.socket.LatestPose(); ok {
						g.acceptFarmPose(p)
					}
					g.movement.socket.SetDirection(protocol.DirectionStop)
				}
				if ready() {
					return
				}
				time.Sleep(15 * time.Millisecond)
			}
			t.Fatalf("%s mode=%s notice=%s pending=%v", label, g.town.mode, g.notice, g.pending != nil)
		}
		wait("garden gate", g.canJoinTown)
		g.openTownChooser()
		wait("channels", func() bool { return g.pending == nil && !g.town.panel.loading })
		if e := townWireChoose(g, "town-001"); e != nil {
			t.Fatal(e)
		}
		wait("garden town", func() bool { return townWireModeReady(g, "town-001") && g.pending == nil })
		socket := g.town.conn
		feet := g.preview.s.Player
		perform := func(id string, kind protocol.CommandType) {
			t.Helper()
			if !g.openMMONearbySocial() {
				t.Fatal("open garden board", g.notice)
			}
			serial := g.journal.readSerial
			g.startJournalRead(g.journal.scope)
			wait("owned garden GET", func() bool {
				return g.pending == nil && g.journal.readSerial > serial && g.journal.ui.ready(g.journalContext(time.Now()))
			})
			c := g.journalContext(time.Now())
			j := &g.journal.ui
			j.nearbyMode = "garden"
			j.focus = id
			if id == "donate:wood" {
				j.gardenMaterial = r.GardenWood
				j.gardenQuantity = 3
			}
			if _, ok := journalFind(j.rows(c), id); !ok {
				t.Fatal("missing garden action", id)
			}
			journalStep(j, c, mmoJournalInput{Neutral: true})
			journalStep(j, c, mmoJournalInput{Activate: true})
			journalStep(j, c, mmoJournalInput{Neutral: true})
			journalStep(j, c, mmoJournalInput{DX: 1})
			intent, _ := journalStep(j, c, mmoJournalInput{Activate: true})
			if intent == nil || intent.Type != kind || intent.Lease.TownGeneration == 0 {
				t.Fatal("garden intent", intent)
			}
			rev := g.loaded.Farm.Revision
			if !g.submitMMOJournalIntent(g.journal.scope, c, intent) {
				t.Fatal("garden bound send", g.notice)
			}
			wait("garden receipt and read", func() bool { return g.pending == nil && g.loaded.Farm.Revision == rev+1 })
			if g.preview.s.Player != feet || g.town.conn != socket || g.movement.socket != nil {
				t.Fatal("garden private pose altered")
			}
		}
		if i == 0 {
			perform("donate:wood", protocol.CommandGardenDonate)
			if g.preview.s.Wood != 2 || g.preview.s.CommunityGarden.Donated.Wood != 3 {
				t.Fatal("garden exact donation")
			}
		} else {
			seed := r.SeedItem(r.CropWheat)
			before := g.preview.s.BagQty(seed)
			perform("garden:claim", protocol.CommandGardenClaim)
			if g.preview.s.BagQty(seed) != before+3 || g.preview.s.CommunityGarden.LastClaimDawnDay == nil {
				t.Fatal("garden actual reward")
			}
			perform("garden:ceremony", protocol.CommandGardenInauguration)
			if !g.preview.s.CommunityGarden.InaugurationSeen {
				t.Fatal("garden actual ceremony")
			}
		}
	}
}
