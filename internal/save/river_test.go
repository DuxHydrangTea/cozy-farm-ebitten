package save

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRiverProfile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "river.json")
	s, e := OpenRiver(p)
	if e != nil {
		t.Fatal(e)
	}
	for i := 1; i <= 2; i++ {
		s.Coins = i
		if e = SaveRiver(p, s); e != nil {
			t.Fatal(e)
		}
	}
	b, e := OpenRiver(p)
	if e != nil || b.Coins != 2 {
		t.Fatal(e)
	}
	os.WriteFile(p, []byte("{}"), 0600)
	if _, e = OpenRiver(p); e == nil {
		t.Fatal("accepted damaged profile")
	}
}
