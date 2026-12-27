package river

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestPenVisualRevisionReadOnlyWithoutSession(t *testing.T) {
	s := New()
	start := s.penLayout
	before, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	key := s.PenVisualRevision()
	for range 20 {
		if s.PenVisualRevision() != key {
			t.Fatal("revision read changed key")
		}
	}
	if s.penLayout.session != start.session || s.penLayout.epoch != start.epoch || s.penLayout.revision != start.revision {
		t.Fatal("visual key initialized or synced pen session")
	}
	after, err := json.Marshal(s)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("visual key mutated gameplay bytes", err)
	}
	s.InvalidatePenLayout()
	if s.PenVisualRevision() == key {
		t.Fatal("field/layout change did not invalidate")
	}
	key = s.PenVisualRevision()
	s.structureEpoch++
	if s.PenVisualRevision() == key {
		t.Fatal("unsynchronized structure change did not invalidate")
	}
	key = s.PenVisualRevision()
	s.resetPenSession()
	if s.PenVisualRevision() == key {
		t.Fatal("same-pointer reload session did not invalidate")
	}
}
