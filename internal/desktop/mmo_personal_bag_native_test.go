//go:build !js

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"cozyfarm.local/golang/internal/mmo/client"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

func TestMMOPersonalBagReadOnlyAndF2Isolation(t *testing.T) {
	g, m, _ := makeMMOCommandQA(t)
	s := g.preview.s
	item := r.ProduceItem(r.CropWheat)
	s.Economy.Bag[item] = 100
	s.Wood = 35
	s.Stock[r.Fence] = 10
	before, _ := json.Marshal(s)
	g.openMMOShipping()
	g.shipping.item = item
	g.shipping.count = 40
	g.shipping.armed = true
	if !g.updateMMOShipping(mmoPersonalBagBox.x+5, mmoPersonalBagBox.y+5, true, false) || !g.shipping.bag.open || g.shipping.armed || g.shipping.review != nil {
		t.Fatal("I did not invalidate F2 consent")
	}
	if got := mmoBagItems(s, mmoBagPersonal); len(got) < 2 || got[0].quick != r.QuickMaterials || got[0].quantity(s, mmoBagPersonal) != 35 {
		t.Fatal("material view", got)
	}
	g.updateMMOPersonalBag(mmoBagTabs[1].x+5, mmoBagTabs[1].y+5, true, false, false, false)
	found := false
	for _, a := range mmoBagItems(s, mmoBagProduce) {
		if a.item == item && a.quantity(s, mmoBagProduce) == 100 {
			found = true
		}
	}
	if !found {
		t.Fatal("server bag quantity missing")
	}
	// Neither old F2 hitbox nor a stale direct confirmation may submit.
	g.shipping.armed = true
	g.confirmMMOShipment()
	if g.pending != nil || len(m.requests) != 0 {
		t.Fatal("I sent shipment")
	}
	g.updateMMOPersonalBag(mmoBagTabs[2].x+5, mmoBagTabs[2].y+5, true, false, false, false)
	g.updateMMOPersonalBag(mmoBagWarehouseOpen.x+5, mmoBagWarehouseOpen.y+5, true, false, false, false)
	if g.productive.open {
		t.Fatal("legacy/no socket opened mutating warehouse")
	}
	g.updateMMOPersonalBag(0, 0, false, false, false, true)
	if !g.shipping.open || g.shipping.bag.open || g.shipping.armed || g.shipping.review != nil {
		t.Fatal("fresh F2 not isolated")
	}
	g.openMMOPersonalBag()
	g.movement.enabled = true
	g.updateMMOPersonalBag(0, 0, false, false, true, false)
	if g.shipping.open || !g.farmNeutral {
		t.Fatal("I close missed neutral latch")
	}
	after, _ := json.Marshal(s)
	if !bytes.Equal(before, after) || len(m.requests) != 0 {
		t.Fatal("inventory view mutated snapshot or issued POST")
	}
}

func TestMMOPersonalBagWarehouseNeedsLiveStoppedDoor(t *testing.T) {
	f := newMMOProductionFixture(t)
	target := f.serviceTarget(r.Shed)
	item := r.ProduceItem(r.CropWheat)
	f.s.Economy.Bag[item] = 200
	// Test the real existing domain handler; create warehouse goods before UI.
	p := f.serviceQuote(target, protocol.CommandWarehouseDeposit, mmoFarmServiceSelection{choice: mmoServiceChoice{item: item}, selected: true, quantity: 20})
	f.run(p.action, p.payload)
	var ok bool
	target, ok = mmoBagWarehouseTarget(f.view())
	if !ok || target.kind != r.Shed {
		t.Fatal("unresolved warehouse")
	}
	from := f.s.Player
	to := r.FarmTownGate().Center()
	if _, ok := mmoBagWarehouseTarget(mmoFarmActionView{state: f.s, position: to}); ok {
		t.Fatal("remote target admitted")
	}
	g, m, _ := makeMMOCommandQA(t)
	f.f.ModeCommandsBound = true
	f.f.Revision = 1
	f.f.Snapshot = f.raw()
	g.loaded = client.Loaded{Profile: client.Profile{Account: m.a.Account, FarmID: m.a.FarmID, AppearanceID: "default"}, Farm: f.f}
	g.preview.s = f.s
	g.movement.enabled = true
	var hold, changed atomic.Bool
	var seen, posts atomic.Uint64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Authorization") != "Bearer "+m.a.AccessToken {
			w.WriteHeader(401)
			return
		}
		if req.URL.Path == protocol.RouteFarmWS {
			serveShipmentACKWitness(w, req, from, to, 1, &hold, &changed, &seen)
			return
		}
		if req.Method == "POST" {
			posts.Add(1)
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	api, err := client.New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	g.api = api
	socket, err := api.OpenFarmSocket(context.Background(), g.auth)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	g.movement.socket = socket
	wait := func(fn func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			if p, ok := socket.LatestPose(); ok {
				g.acceptFarmPose(p)
			}
			if fn() {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("live witness timeout", g.notice)
	}
	wait(func() bool { _, ok := g.plainFarmView(); return ok })
	before := f.raw()
	g.openMMOPersonalBag()
	g.selectMMOBagTab(mmoBagWarehouse)
	if !g.openMMOWarehouseFromBag() || !g.productive.open || g.shipping.open || g.productive.target != target || g.productive.review != nil {
		t.Fatal("valid door did not enter existing service", g.notice)
	}
	if !bytes.Equal(before, f.raw()) || posts.Load() != 0 {
		t.Fatal("opening service mutated farm or made POST")
	}
	g.productive = mmoProductiveUI{}
	g.openMMOPersonalBag()
	g.selectMMOBagTab(mmoBagWarehouse)
	changed.Store(true)
	wait(func() bool { v, ok := g.plainFarmView(); return ok && v.position == to })
	if g.openMMOWarehouseFromBag() || g.productive.open || !g.shipping.bag.open || posts.Load() != 0 {
		t.Fatal("changed feet opened warehouse")
	}
}

func TestMMOPersonalBagLayout(t *testing.T) {
	for i := 0; i < mmoServicePageSize; i++ {
		a := mmoServiceChoiceArea(r.Shed, i)
		if a.h < 36 || a.y+a.h > mmoServicePagePrev.y || a.x < 190 || a.x+a.w > 1086 {
			t.Fatal("warehouse icon clipping", a)
		}
		for j := 0; j < i; j++ {
			if mmoFarmHUDOverlaps(a, mmoServiceChoiceArea(r.Shed, j)) {
				t.Fatal("warehouse row overlap")
			}
		}
	}
	for i := 0; i < mmoBagPageSize; i++ {
		a := mmoBagCell(i)
		if a.y+a.h > mmoBagPrev.y {
			t.Fatal("bag row overlaps pagination")
		}
		for j := 0; j < i; j++ {
			if mmoFarmHUDOverlaps(a, mmoBagCell(j)) {
				t.Fatal("bag row overlap")
			}
		}
	}
}
