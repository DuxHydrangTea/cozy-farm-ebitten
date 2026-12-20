package save

import (
	"bytes"
	"errors"
	"os"
	"testing"
)

func TestObservedSaveRejectsStaleSessionsAndPreservesBackup(t *testing.T) {
	st, e := OpenStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	v := loaded(t, 7)
	_, a, e := st.Observe()
	if !errors.Is(e, os.ErrNotExist) {
		t.Fatal(e)
	}
	b := a
	if e = st.SaveObserved(v, &a); e != nil {
		t.Fatal(e)
	}
	if e = st.SaveObserved(v, &b); !errors.Is(e, ErrProtected) {
		t.Fatal("second absent session created file", e)
	}
	_, b, e = st.Observe()
	if e != nil || b != a {
		t.Fatal("observed existing wrong", e)
	}
	v.Coins++
	if e = st.SaveObserved(v, &a); e != nil {
		t.Fatal(e)
	}
	raw, _ := os.ReadFile(st.Path())
	bak, _ := os.ReadFile(st.Path() + ".bak")
	v.Coins += 15
	if e = st.SaveObserved(v, &b); !errors.Is(e, ErrProtected) {
		t.Fatal("overwrote newer session", e)
	}
	after, _ := os.ReadFile(st.Path())
	afterbak, _ := os.ReadFile(st.Path() + ".bak")
	if !bytes.Equal(raw, after) || !bytes.Equal(bak, afterbak) {
		t.Fatal("stale save touched either copy")
	}
	_, b, e = st.Observe()
	if e != nil {
		t.Fatal(e)
	}
	if e = st.SaveObserved(v, &b); e != nil {
		t.Fatal("explicit reload did not resume", e)
	}
	if e = os.Remove(st.Path()); e != nil {
		t.Fatal(e)
	}
	if e = st.SaveObserved(v, &b); !errors.Is(e, ErrProtected) {
		t.Fatal("recreated removed existing", e)
	}
}
func TestObservedSaveRequiresKnownSpecificProfile(t *testing.T) {
	s, _ := OpenStore(t.TempDir())
	other, _ := OpenStore(t.TempDir())
	v := loaded(t, 6)
	_, missing, _ := s.Observe()
	for _, r := range []*Revision{nil, {}, &missing} {
		if e := other.SaveObserved(v, r); !errors.Is(e, ErrProtected) {
			t.Fatal("wrong or unknown writes", e)
		}
	}
	if _, e := os.Stat(other.Path()); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("created unselected profile", e)
	}
}
