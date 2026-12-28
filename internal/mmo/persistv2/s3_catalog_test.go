//go:build storagev2_integrated

package persistv2_test

import (
	"fmt"
	"reflect"
	"testing"

	"cozyfarm.local/golang/internal/mmo/persistcatalog"
	p "cozyfarm.local/golang/internal/mmo/persistv2"
	r "cozyfarm.local/golang/internal/world/river"
)

// Gate after S1 merges. Compare the real typed domain and codec across the
// full frozen V12 namespace, not just the largest ID.
func TestS3EconomyCatalogParity(t *testing.T) {
	c := p.EconomyCodec{}
	n := 0
	for id := -100; id <= 300; id++ {
		want := persistcatalog.ValidV12ItemID(id)
		if p.ValidItemID(id) != want || r.FarmItem(id).Valid() != want {
			t.Fatalf("set drift at %d", id)
		}
		for _, quantity := range []int{0, 1} {
			raw := []byte(fmt.Sprintf(`{"Version":12,"Coins":0,"farmEconomy":{"Bag":{"%d":%d},"Shipping":{}}}`, id, quantity))
			got, e := c.Split(raw)
			if (e == nil) != want {
				t.Fatalf("split %d qty=%d: %v", id, quantity, e)
			}
			if !want {
				continue
			}
			if quantity == 0 {
				if !reflect.DeepEqual(got.Containers[0].ZeroIDs, []int{id}) || len(got.Containers[0].Items) != 0 {
					t.Fatal("zero presence", id)
				}
			} else {
				if !reflect.DeepEqual(got.Containers[0].Items, []p.Item{{ID: id, Quantity: 1}}) || len(got.Containers[0].ZeroIDs) != 0 {
					t.Fatal("positive row", id)
				}
			}
			back, e := c.Join(got)
			if e != nil || !p.EqualJSON(raw, back) {
				t.Fatalf("join %d qty=%d: %v", id, quantity, e)
			}
		}
		if want {
			n++
		}
	}
	if n != 75 {
		t.Fatal(n)
	}
	for _, k := range []string{"00", "01", "+0", "-0", "0.0", "0e0", "9223372036854775808"} {
		raw := []byte(fmt.Sprintf(`{"Version":12,"Coins":0,"farmEconomy":{"Bag":{"%s":1},"Shipping":{}}}`, k))
		if _, e := c.Split(raw); e == nil {
			t.Fatal("accepted aliased ID", k)
		}
	}
}
