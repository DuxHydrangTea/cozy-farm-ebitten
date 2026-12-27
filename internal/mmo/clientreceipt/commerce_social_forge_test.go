package clientreceipt

import (
	"encoding/json"
	"os"
	"testing"

	c "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/mmo/protocol"
	r "cozyfarm.local/golang/internal/world/river"
)

type extensionFixture struct {
	Type    protocol.CommandType `json:"type"`
	Payload json.RawMessage      `json:"payload"`
	Result  json.RawMessage      `json:"result"`
}

func loadExtensionFixtures(t *testing.T) []extensionFixture {
	t.Helper()
	if r.ActiveInteriorRoom() == nil {
		old := c.Active()
		pack, e := c.LoadDir("../../../content/river")
		if e != nil {
			t.Fatal(e)
		}
		if e = c.Activate(pack); e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() {
			if e := c.Activate(old); e != nil {
				t.Error(e)
			}
		})
	}
	raw, e := os.ReadFile("testdata/commerce-social-forge-receipts.json")
	if e != nil {
		t.Fatal(e)
	}
	var rows []extensionFixture
	if e = json.Unmarshal(raw, &rows); e != nil {
		t.Fatal(e)
	}
	return rows
}

// Fixtures are the direct outputs of real authoritative domain.Execute calls
// from TestM2TownTrade/Commerce, TestM2Social, TestM2Forge/Furniture/Kitchen.
// Only typed intent and committed result projection are retained; no snapshots.
func TestActualCommerceSocialForgeReceiptProjections(t *testing.T) {
	rows := loadExtensionFixtures(t)
	kinds := map[protocol.CommandType]bool{}
	for _, f := range rows {
		kinds[f.Type] = true
		if _, e := Validate(f.Type, f.Payload, f.Result); e != nil {
			t.Errorf("%s %s result %s rejected: %v", f.Type, f.Payload, f.Result, e)
		}
	}
	if len(kinds) != 28 {
		t.Fatal("coverage", len(kinds))
	}
}
func TestCommerceSocialForgeRejectAmbiguousAndUnrelatedResults(t *testing.T) {
	for _, f := range loadExtensionFixtures(t) {
		// Every action must reject naked success and unrelated extra projection,
		// duplicate/case variant/null keys, and wrong affected count.
		var m map[string]json.RawMessage
		if e := json.Unmarshal(f.Result, &m); e != nil {
			t.Fatal(e)
		}
		m["service"] = json.RawMessage(`{"coin_delta":1}`)
		unrelated, _ := json.Marshal(m)
		delete(m, "service")
		m["affected"] = json.RawMessage(`2147483647`)
		badAffected, _ := json.Marshal(m)
		for _, bad := range []json.RawMessage{
			json.RawMessage(`{"affected":1}`), unrelated, badAffected,
			append([]byte(`{"affected":1,`), f.Result[1:]...),
			append([]byte(`{"Affected":1,`), f.Result[1:]...),
			append([]byte(`{"inventory":null,`), f.Result[1:]...),
		} {
			if _, e := Validate(f.Type, f.Payload, bad); e == nil {
				t.Errorf("%s accepted false projection %s", f.Type, bad)
			}
		}
	}
}
func TestCommerceSocialForgeRejectWrongTypedCorrelation(t *testing.T) {
	loadExtensionFixtures(t)
	rows := []extensionFixture{
		{protocol.CommandTownTrade, json.RawMessage(`{"mode":"buy","item_id":0,"quantity":2}`), json.RawMessage(`{"affected":1,"item_id":0,"quantity":2,"commerce":{"venue":"seed-house","bag":[{"item_id":0,"delta":2}],"coin_delta":-399,"unit_price":200}}`)},
		{protocol.CommandLocalOrder, json.RawMessage(`{"sequence":0}`), json.RawMessage(`{"affected":1,"commerce":{"bag":[{"item_id":32,"delta":-299}],"coin_delta":2200,"order_sequence":0}}`)},
		{protocol.CommandResidentDelivery, json.RawMessage(`{"offer_id":"resident-order/lien-produce/0"}`), json.RawMessage(`{"affected":1,"commerce":{"venue":"produce-hall","bag":[{"item_id":33,"delta":-100},{"item_id":33,"delta":-60}],"coin_delta":3300,"offer_id":"resident-order/lien-produce/0"}}`)},
		{protocol.CommandMarketDeposit, json.RawMessage(`{"slot":0,"item_id":32,"quantity":500,"percent":100}`), json.RawMessage(`{"affected":1,"item_id":32,"quantity":500,"commerce":{"venue":"quay-booth","bag":[{"item_id":32,"delta":-500}],"unit_price":6,"slot":{"slot":1,"item_id":32,"quantity":500,"sold":0,"percent":100,"unit_price":6},"stall_open":false,"unclaimed_coins":0}}`)},
		{protocol.CommandFairEntry, json.RawMessage(`{"item_id":32}`), json.RawMessage(`{"affected":1,"item_id":32,"quantity":99,"commerce":{"venue":"garden-booth","bag":[{"item_id":32,"delta":-99}],"fair_day":7,"fair_score":1}}`)},
		{protocol.CommandFairClaim, json.RawMessage(`{"day":7,"threshold":4}`), json.RawMessage(`{"affected":1,"commerce":{"venue":"garden-booth","coin_delta":1000,"fair_day":7,"fair_score":4}}`)},
		{protocol.CommandGardenDonate, json.RawMessage(`{"material":"wood","quantity":20}`), json.RawMessage(`{"affected":1,"quantity":20,"social":{"project_id":"community_garden","material":"wood","phase":"funding","ready_minute":0,"next_claim_day":0,"inauguration_seen":false,"wood_delta":-19}}`)},
		{protocol.CommandResidentGreet, json.RawMessage(`{"resident_id":"hoa"}`), json.RawMessage(`{"affected":0,"social":{"resident_id":"hoa","first_meeting":true,"score":1}}`)},
		{protocol.CommandResidentStory, json.RawMessage(`{"resident_id":"hoa","milestone":0}`), json.RawMessage(`{"affected":1,"social":{"resident_id":"hoa","score":24,"story_index":0}}`)},
		{protocol.CommandResidentGift, json.RawMessage(`{"resident_id":"hoa","item_id":49}`), json.RawMessage(`{"affected":1,"item_id":49,"quantity":1,"social":{"resident_id":"hoa","score":6,"bag":[{"item_id":49,"delta":1}]}}`)},
		{protocol.CommandForgeUpgrade, json.RawMessage(`{"tool":"axe"}`), json.RawMessage(`{"affected":1,"forge":{"tool":"hoe","tier":1,"coin_delta":-12000,"wood_delta":-10,"ore_delta":-4}}`)},
		{protocol.CommandFurnitureMove, json.RawMessage(`{"target":{"placement_id":2,"decor":"interior.chair","x":24,"y":52},"to":{"x":28,"y":52}}`), json.RawMessage(`{"affected":1,"furniture":{"decor":"interior.chair","placement":{"placement_id":3,"decor":"interior.chair","x":28,"y":52},"coin_delta":0,"stock_delta":0}}`)},
		{protocol.CommandKitchenStart, json.RawMessage(`{"recipe_id":"omelette","choices":[65],"batches":2}`), json.RawMessage(`{"affected":2,"kitchen":{"station_id":"kitchen:inn","job":{"id":1,"recipe_id":"omelette","batches":2,"start_minute":421,"ready_minute":461,"pending_outputs":[{"item_id":77,"quantity":2}]},"bag":[{"item_id":65,"delta":-39}]}}`)},
		{protocol.CommandKitchenCollect, json.RawMessage(`{"job_id":1}`), json.RawMessage(`{"affected":2,"item_id":77,"quantity":2,"kitchen":{"station_id":"kitchen:inn","job":{"id":2,"recipe_id":"omelette","batches":2,"start_minute":421,"ready_minute":461},"bag":[{"item_id":77,"delta":2}]}}`)},
	}
	for _, f := range rows {
		if _, e := Validate(f.Type, f.Payload, f.Result); e == nil {
			t.Error("false correlation accepted", f.Type, string(f.Result))
		}
	}
}

// These impossible prices are otherwise internally consistent projections.
// They must not be accepted merely because the debit/credit has the right sign
// or because quantity*unit_price happens to agree.
func TestRejectImpossibleFixedCommercePricesAndRewards(t *testing.T) {
	rows := loadExtensionFixtures(t)
	covered := map[protocol.CommandType]int{}
	for _, f := range rows {
		var m map[string]any
		if e := json.Unmarshal(f.Result, &m); e != nil {
			t.Fatal(e)
		}
		switch f.Type {
		case protocol.CommandTownTrade:
			x := m["commerce"].(map[string]any)
			price := x["unit_price"].(float64) + 1
			sign := float64(1)
			if x["coin_delta"].(float64) < 0 {
				sign = -1
			}
			x["unit_price"] = price
			x["coin_delta"] = sign * price * m["quantity"].(float64)
		case protocol.CommandLocalOrder, protocol.CommandFairOrder:
			x := m["commerce"].(map[string]any)
			x["coin_delta"] = x["coin_delta"].(float64) + 1
		case protocol.CommandFairClaim:
			x := m["commerce"].(map[string]any)
			if x["coin_delta"] == nil {
				continue
			}
			x["coin_delta"] = x["coin_delta"].(float64) + 1
		case protocol.CommandMarketDeposit, protocol.CommandMarketReprice:
			x := m["commerce"].(map[string]any)
			slot := x["slot"].(map[string]any)
			slot["unit_price"] = slot["unit_price"].(float64) + 1
			x["unit_price"] = slot["unit_price"]
		case protocol.CommandForgeUpgrade:
			x := m["forge"].(map[string]any)
			x["coin_delta"] = x["coin_delta"].(float64) - 1
		case protocol.CommandFurnitureBuy:
			x := m["furniture"].(map[string]any)
			x["coin_delta"] = x["coin_delta"].(float64) - 1
		case protocol.CommandCollectionClaim:
			x := m["social"].(map[string]any)
			x["coin_delta"] = x["coin_delta"].(float64) + 1
		default:
			continue
		}
		covered[f.Type]++
		raw, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = Validate(f.Type, f.Payload, raw); e == nil {
			t.Errorf("impossible fixed amount accepted %s: %s", f.Type, raw)
		}
	}
	if len(covered) != 9 {
		t.Fatal("missing fixed-rule coverage", covered)
	}
	if _, e := Validate(protocol.CommandCollectionClaim, json.RawMessage(`{"milestone_id":"nature:25"}`), json.RawMessage(`{"affected":1,"social":{"milestone_id":"nature:25","coin_delta":300}}`)); e == nil {
		t.Fatal("disabled nature claim accepted")
	}
	if _, e := Validate(protocol.CommandCollectionClaim, json.RawMessage(`{"milestone_id":"unknown:25"}`), json.RawMessage(`{"affected":1,"social":{"milestone_id":"unknown:25","coin_delta":1000}}`)); e == nil {
		t.Fatal("unknown group accepted")
	}
}

// Frozen stall stock is not repriced by a withdrawal and must retain its
// witnessed historical quote. This is structurally valid, not evidence that
// the authoritative snapshot has that lot.
func TestFrozenStallWithdrawalDoesNotInferCurrentPrice(t *testing.T) {
	for _, f := range loadExtensionFixtures(t) {
		if f.Type != protocol.CommandMarketWithdraw {
			continue
		}
		var m map[string]any
		if e := json.Unmarshal(f.Result, &m); e != nil {
			t.Fatal(e)
		}
		x := m["commerce"].(map[string]any)
		x["slot"].(map[string]any)["unit_price"] = float64(17)
		raw, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = Validate(f.Type, f.Payload, raw); e != nil {
			t.Fatal("historical quote incorrectly repriced", e)
		}
		return
	}
	t.Fatal("missing actual withdrawal fixture")
}
