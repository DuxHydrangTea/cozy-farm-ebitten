package quests

import (
	"encoding/csv"
	"os"
	"strconv"
	"testing"
)

func TestEveryOfferAgainstOdinGolden(t *testing.T) {
	f, e := os.Open("testdata/offers.csv")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	rd := csv.NewReader(f)
	rd.FieldsPerRecord = 7
	rows, e := rd.ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	if len(rows) != 560 {
		t.Fatal(len(rows))
	}
	seen := map[[4]int]bool{}
	for _, line := range rows {
		var a [7]int
		for i, v := range line {
			a[i], e = strconv.Atoi(v)
			if e != nil {
				t.Fatal(e)
			}
		}
		k := [4]int{a[0], a[1], a[2], a[3]}
		if seen[k] {
			t.Fatal("repeated oracle row", k)
		}
		seen[k] = true
		have := Offer(a[2], a[3], a[1], a[0])
		want := Record{Status: Offered, Item: a[4], Qty: a[5], Reward: a[6], OfferDay: a[1]}
		if have != want || !have.Valid(a[1]) {
			t.Fatalf("%v: got %+v want %+v", k, have, want)
		}
	}
}
func TestAcceptDeliverOnlyOnceAndNoChest(t *testing.T) {
	var b Book
	b.Refresh(1, 0)
	coins := 30
	var bag [27]int
	if b[0][0].Status != Offered || !b.Accept(0, 0, 1) || b.Accept(0, 0, 1) || coins != 30 || bag[wheat] != 0 {
		t.Fatal("accept did not solely change contract")
	}
	if b.DeliveryState(0, 0, 1, coins, bag) != BagShort || b.Deliver(0, 0, 1, &coins, &bag) {
		t.Fatal("missing wheat")
	}
	bag[wheat] = 2
	coins = maxPouch - 29
	before := b
	if b.DeliveryState(0, 0, 1, coins, bag) != PouchFull || b.Deliver(0, 0, 1, &coins, &bag) || b != before || bag[wheat] != 2 {
		t.Fatal("coin cap not atomic")
	}
	coins = maxPouch - 30
	if !b.Deliver(0, 0, 2, &coins, &bag) || b[0][0].ClosedDay != 2 || b[0][0].Status != Complete || coins != maxPouch || bag[wheat] != 0 {
		t.Fatal("exact last day/room hand-in")
	}
	b.Refresh(2, 0)
	if b[0][0].Status != Complete || b.Deliver(0, 0, 2, &coins, &bag) {
		t.Fatal("repeat granted coins")
	}
	b.Refresh(3, 0)
	if b[0][0] != Offer(0, 0, 3, 0) {
		t.Fatal("completed offer didn't renew next day")
	}
}
func TestExpiryTerminalAndPersistedQuotes(t *testing.T) {
	var b Book
	b.Refresh(5, 2)
	if b.Accept(1, 1, 6) || !b.Accept(1, 1, 5) {
		t.Fatal("old offer accepted or fresh offer rejected")
	}
	b.Refresh(6, 2)
	if b[1][1].Status != Active {
		t.Fatal("deadline inclusive")
	}
	b.Refresh(7, 2)
	if b[1][1].Status != Expired || b[1][1].ClosedDay != 7 {
		t.Fatal("expiry")
	}
	b.Refresh(7, 2)
	if b[1][1].Status != Expired {
		t.Fatal("premature refresh")
	}
	b.Refresh(8, 2)
	if b[1][1].Status != Offered || b[1][1].OfferDay != 8 {
		t.Fatal("expired slot not renewed")
	}
	b.Refresh(lastDay, 4)
	if b.Accept(0, 0, lastDay) {
		t.Fatal("impossible deadline accepted")
	}
	q := Record{Status: Active, Item: wheat, Qty: 2, Reward: 79, OfferDay: lastDay, Deadline: lastDay + 1}
	b[0][0] = q
	if !q.Valid(lastDay) || q.PlayableDeadline() != lastDay {
		t.Fatal("valid legacy active terminal quote")
	}
	var bag [27]int
	bag[wheat] = 2
	coins := 0
	if !b.Deliver(0, 0, lastDay, &coins, &bag) || coins != 79 {
		t.Fatal("recomputed persisted quote")
	}
}
func TestPriorityAndInvalidSelectors(t *testing.T) {
	var b Book
	b.Refresh(1, 2)
	var bag [27]int
	coins := 1
	if b.DefaultSlot(-1, 1, coins, bag) != 0 || b.Accept(2, 0, 1) || b.Deliver(0, 2, 1, &coins, &bag) {
		t.Fatal("invalid selector")
	}
	b[0][0] = Record{Status: Active, Item: berry, Qty: 1, Reward: 27, OfferDay: 2, Deadline: 3}
	b[0][1] = Record{Status: Active, Item: wheat, Qty: 1, Reward: 15, OfferDay: 1, Deadline: 2}
	if b.DefaultSlot(0, 2, coins, bag) != 1 {
		t.Fatal("earliest active")
	}
	bag[berry] = 1
	if b.DefaultSlot(0, 2, coins, bag) != 0 {
		t.Fatal("ready beats not ready")
	}
	bag[wheat] = 1
	if b.DefaultSlot(0, 2, coins, bag) != 1 {
		t.Fatal("earliest ready")
	}
	b[0][1].Item = 999
	if b.Deliver(0, 1, 2, &coins, &bag) {
		t.Fatal("invalid record applied")
	}
}
