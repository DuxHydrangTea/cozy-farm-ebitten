//go:build !js

package desktop

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/collection"
	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func journalContextQA(t *testing.T) mmoJournalContext {
	t.Helper()
	f := mmoTestSnapshot(t)
	s, e := decodeMMOFarm(f)
	if e != nil {
		t.Fatal(e)
	}
	now := f.ServerTime
	pos := r.At(19, 10).Center()
	return mmoJournalContext{State: s, Account: "qa", Farm: f.FarmID, Epoch: 3, ReadSerial: 4, Revision: f.Revision, Mode: "town", NatureReady: true, LocalNatureReady: true, Fresh: true, Idle: true, Now: now, Lease: client.FishingLease{TownGeneration: 9}, TownFrame: client.TownFrame{Received: now, Self: protocol.TownPeer{PublicActorID: "qa-public", X: pos.X, Y: pos.Y, Facing: protocol.DirectionRight, Motion: protocol.MotionIdle}}}
}
func journalStep(j *mmoJournalUI, c mmoJournalContext, in mmoJournalInput) (*mmoJournalIntent, bool) {
	in.Focused = true
	return j.Update(in, c)
}
func TestMMOJournalNatureRequiresNewOwnedReadAndStableConfirmation(t *testing.T) {
	c := journalContextQA(t)
	before, _ := json.Marshal(c.State)
	var j mmoJournalUI
	if !j.Open(c) {
		t.Fatal("open")
	}
	j.group = "nature"
	j.focus = "observe:meadow-gold"
	if _, ok := journalFind(j.rows(c), "observe:meadow-gold"); ok {
		t.Fatal("write before new read")
	}
	if _, read := journalStep(&j, c, mmoJournalInput{Neutral: true}); !read {
		t.Fatal("missing read request")
	}
	c.ReadSerial++
	for _, id := range []string{"observe:meadow-gold", "observe:garden-butterfly"} {
		if _, ok := journalFind(j.rows(c), id); !ok {
			t.Fatal("missing explicit shared-tile fixture", id)
		}
	}
	if out, _ := journalStep(&j, c, mmoJournalInput{Activate: true}); out != nil || j.confirm != "observe:meadow-gold" || j.focus != "back" {
		t.Fatal("preview must default cancel")
	}
	if out, _ := journalStep(&j, c, mmoJournalInput{Activate: true}); out != nil {
		t.Fatal("held activation")
	}
	journalStep(&j, c, mmoJournalInput{Neutral: true})
	journalStep(&j, c, mmoJournalInput{DX: 1})
	if j.focus != "accept" {
		t.Fatal("keyboard confirmation inaccessible")
	}
	out, _ := journalStep(&j, c, mmoJournalInput{Activate: true})
	if out == nil || out.Type != protocol.CommandCollectionObserve || out.Revision != c.Revision || out.Lease != c.Lease || string(out.Payload) != `{"fixture_id":"meadow-gold"}` {
		t.Fatalf("typed intent %+v", out)
	}
	after, _ := json.Marshal(c.State)
	if !bytes.Equal(before, after) {
		t.Fatal("local mutation")
	}
}
func TestMMOJournalNatureFreshnessReadinessAndModeFailClosed(t *testing.T) {
	for name, mutate := range map[string]func(*mmoJournalContext){
		"asset":      func(c *mmoJournalContext) { c.LocalNatureReady = false },
		"server":     func(c *mmoJournalContext) { c.NatureReady = false },
		"notFresh":   func(c *mmoJournalContext) { c.Fresh = false },
		"moving":     func(c *mmoJournalContext) { c.TownFrame.Self.Motion = protocol.MotionWalk },
		"staleFrame": func(c *mmoJournalContext) { c.Now = c.Now.Add(2 * time.Second) },
		"lease":      func(c *mmoJournalContext) { c.Lease = client.FishingLease{} },
		"far":        func(c *mmoJournalContext) { c.TownFrame.Self.X += 500 },
		"busy":       func(c *mmoJournalContext) { c.Busy = true },
	} {
		t.Run(name, func(t *testing.T) {
			c := journalContextQA(t)
			var j mmoJournalUI
			j.Open(c)
			c.ReadSerial++
			j.group = "nature"
			mutate(&c)
			if _, ok := journalFind(j.rows(c), "observe:meadow-gold"); ok {
				t.Fatal("unsafe observation")
			}
		})
	}
	c := journalContextQA(t)
	var j mmoJournalUI
	j.Open(c)
	c.ReadSerial++
	j.group = "nature"
	j.focus = "observe:meadow-gold"
	journalStep(&j, c, mmoJournalInput{Neutral: true})
	journalStep(&j, c, mmoJournalInput{Activate: true})
	c.Lease.TownGeneration++
	if out, _ := journalStep(&j, c, mmoJournalInput{Activate: true}); out != nil || j.confirm != "" {
		t.Fatal("stale lease confirm")
	}
	c.Mode = "farm"
	if _, _ = journalStep(&j, c, mmoJournalInput{}); j.open {
		t.Fatal("mode transition retained modal")
	}
}
func TestMMOJournalNatureClaimExactDenominator(t *testing.T) {
	c := journalContextQA(t)
	s := c.State
	s.Collection = &collection.State{Schema: collection.UnitSchemaVersion, Milestones: map[string]collection.Milestone{"nature:25": {EarnedCount: 1, TotalAtEarn: 4, Reward: collection.Reward{Coins: 300}}}}
	g := r.CollectionGroupView{ID: "nature", Total: 4, Discovered: 1}
	m := r.CollectionMilestoneView{ID: "nature:25", Percent: 25, Required: 1, Coins: 300, Earned: true}
	if !journalNatureClaim(s, g, m) {
		t.Fatal("valid entitlement blocked")
	}
	n := s.Collection.Milestones[m.ID]
	n.TotalAtEarn = 1
	s.Collection.Milestones[m.ID] = n
	if journalNatureClaim(s, g, m) {
		t.Fatal("small denominator accepted")
	}
}

func TestMMOJournalResidentStoryAndPinWithoutLocalWrite(t *testing.T) {
	c := journalContextQA(t)
	c.Mode = "farm"
	c.Lease = client.FishingLease{}
	s := c.State
	s.Economy.ResidentOrders = &r.ResidentOrderProgress{Met: map[string]bool{"lien": true}, Book: r.ResidentOrderBook{Offers: []r.ResidentOrderOffer{{ID: "resident-order/test/1", ResidentID: "lien", RewardCoins: 100}}}}
	s.Economy.Affinity = &r.AffinityProgress{Residents: map[string]r.AffinityRecord{"lien": {Score: 25}}}
	before, _ := json.Marshal(s)
	var j mmoJournalUI
	j.Open(c)
	c.ReadSerial++
	j.tab = "residents"
	j.resident = "lien"
	j.focus = "story:0"
	journalStep(&j, c, mmoJournalInput{Neutral: true})
	journalStep(&j, c, mmoJournalInput{Activate: true})
	journalStep(&j, c, mmoJournalInput{Neutral: true})
	journalStep(&j, c, mmoJournalInput{DX: 1})
	out, _ := journalStep(&j, c, mmoJournalInput{Activate: true})
	if out == nil || out.Type != protocol.CommandResidentStory || string(out.Payload) != `{"resident_id":"lien","milestone":0}` {
		t.Fatalf("story %+v", out)
	}
	c.ReadSerial++ // successful story reconciliation supplies new view
	j.tab = "orders"
	j.focus = "pin:resident-order/test/1"
	journalStep(&j, c, mmoJournalInput{Neutral: true})
	journalStep(&j, c, mmoJournalInput{Activate: true})
	journalStep(&j, c, mmoJournalInput{Neutral: true})
	journalStep(&j, c, mmoJournalInput{DX: 1})
	out, _ = journalStep(&j, c, mmoJournalInput{Activate: true})
	if out == nil || out.Type != protocol.CommandResidentPin || string(out.Payload) != `{"offer_id":"resident-order/test/1","pinned":true}` {
		t.Fatalf("pin %+v", out)
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) {
		t.Fatal("journal changed durable state")
	}
}

func TestMMOJournalMouseReleaseAndFocusGuard(t *testing.T) {
	c := journalContextQA(t)
	var j mmoJournalUI
	j.Open(c)
	c.ReadSerial++
	j.group = "nature"
	journalStep(&j, c, mmoJournalInput{Neutral: true})
	row, ok := journalFind(j.rows(c), "observe:meadow-gold")
	if !ok {
		t.Fatal("fixture")
	}
	x, y := row.control.b.x+10, row.control.b.y+10
	journalStep(&j, c, mmoJournalInput{Down: true, X: x, Y: y})
	j.Update(mmoJournalInput{}, c)
	journalStep(&j, c, mmoJournalInput{Neutral: true})
	if out, _ := journalStep(&j, c, mmoJournalInput{Up: true, X: x, Y: y}); out != nil || j.confirm != "" {
		t.Fatal("focus loss retained press")
	}
	journalStep(&j, c, mmoJournalInput{Down: true, X: x, Y: y})
	journalStep(&j, c, mmoJournalInput{Up: true, X: x, Y: y})
	if j.confirm == "" {
		t.Fatal("mouse preview")
	}
	c.Revision++
	journalStep(&j, c, mmoJournalInput{Neutral: true})
	if j.confirm != "" {
		t.Fatal("stale revision retained preview")
	}
}

func TestMMOJournalSameRevisionReplacedViewInvalidatesExactPin(t *testing.T) {
	for _, variant := range []string{"newSerial", "newPointer", "inPlacePayload"} {
		t.Run(variant, func(t *testing.T) {
			c := journalContextQA(t)
			c.Mode = "farm"
			c.Lease = client.FishingLease{}
			c.State.Economy.ResidentOrders = &r.ResidentOrderProgress{Book: r.ResidentOrderBook{Offers: []r.ResidentOrderOffer{{ID: "resident-order/test/1", ResidentID: "lien"}}}}
			var j mmoJournalUI
			j.Open(c)
			c.ReadSerial++
			j.tab = "orders"
			j.focus = "pin:resident-order/test/1"
			journalStep(&j, c, mmoJournalInput{Neutral: true})
			journalStep(&j, c, mmoJournalInput{Activate: true})
			if j.confirmLabel != "Ghim" || j.confirmIntent == nil || string(j.confirmIntent.Payload) != `{"offer_id":"resident-order/test/1","pinned":true}` {
				t.Fatal("wrong immutable preview")
			}
			journalStep(&j, c, mmoJournalInput{Neutral: true})
			journalStep(&j, c, mmoJournalInput{DX: 1})
			switch variant {
			case "newSerial":
				c.ReadSerial++
			case "newPointer":
				cp := *c.State
				c.State = &cp
			}
			c.State.Economy.ResidentOrders.Book.Offers[0].Pinned = true
			if out, _ := journalStep(&j, c, mmoJournalInput{Activate: true}); out != nil || j.confirm != "" {
				t.Fatal("replaced/changed view reinterpreted pin", out)
			}
		})
	}
}
func TestMMOJournalRequiresNewReadAfterEmissionAndRejectsReplacedPress(t *testing.T) {
	c := journalContextQA(t)
	var j mmoJournalUI
	j.Open(c)
	c.ReadSerial++
	j.group = "nature"
	j.focus = "observe:meadow-gold"
	journalStep(&j, c, mmoJournalInput{Neutral: true})
	journalStep(&j, c, mmoJournalInput{Activate: true})
	journalStep(&j, c, mmoJournalInput{Neutral: true})
	journalStep(&j, c, mmoJournalInput{DX: 1})
	if out, _ := journalStep(&j, c, mmoJournalInput{Activate: true}); out == nil {
		t.Fatal("first action")
	}
	if _, ok := journalFind(j.rows(c), "observe:garden-butterfly"); ok {
		t.Fatal("second action in old read")
	}
	if out, need := journalStep(&j, c, mmoJournalInput{Neutral: true}); out != nil || !need {
		t.Fatal("missing mandatory post-action read")
	}
	c.ReadSerial++
	row, ok := journalFind(j.rows(c), "observe:garden-butterfly")
	if !ok {
		t.Fatal("new view disabled")
	}
	x, y := row.control.b.x+10, row.control.b.y+10
	journalStep(&j, c, mmoJournalInput{Down: true, X: x, Y: y})
	c.ReadSerial++
	if out, _ := journalStep(&j, c, mmoJournalInput{Up: true, X: x, Y: y}); out != nil || j.confirm != "" {
		t.Fatal("press survived view changed")
	}
}
