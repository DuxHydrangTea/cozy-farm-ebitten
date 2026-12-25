package river

import (
	"fmt"
	"math"
	"slices"
)

const (
	maxResourceNodeHits        = 32
	maxResourceNodeYield       = 99
	maxResourceNodeRespawnDays = 365
)

// ResourceNodeSpec describes an authored surface deposit, separate from the
// original Rock object. MaterialKey is resolved by the shared item catalog
// when mining is wired to inventory; it is not a saved FarmItem number.
type ResourceNodeSpec struct {
	ID          string `json:"id"`
	Anchor      Cell   `json:"anchor"`
	MaterialKey string `json:"materialKey"`
	Hits        int    `json:"hits"`
	Yield       int    `json:"yield"`
	RespawnDays int    `json:"respawnDays"`
}

// ResourceNodeState is the sparse persisted delta for one stable authored ID.
// An omitted node is pristine. Zero remaining means depleted until RespawnDay
// (inclusive), expressed as a zero-based River care day, not wall-clock time.
type ResourceNodeState struct {
	ID         string `json:"id"`
	Remaining  int    `json:"remaining"`
	RespawnDay int    `json:"respawnDay,omitempty"`
}

type ResourceNodeReward struct {
	MaterialKey string
	Quantity    int
}

type ResourceHit uint8

const (
	ResourceHitInvalid ResourceHit = iota
	ResourceHitDamaged
	ResourceHitDepleted
	ResourceHitRewardBlocked
)

// ResourceNodes is a single-threaded world-domain model. It owns its catalog
// and damage state, but does not mutate terrain, collision or River's bag.
type ResourceNodes struct {
	order []string
	spec  map[string]ResourceNodeSpec
	state map[string]ResourceNodeState
	busy  bool // block nested mutations from transaction/occupancy adapters
}

// NewResourceNodes validates authored configuration and synthetic/save deltas.
// It rejects malformed or orphaned deltas rather than reviving a deposit whose
// reward could already have been paid. Catalog removals need explicit migration.
func NewResourceNodes(specs []ResourceNodeSpec, saved []ResourceNodeState) (*ResourceNodes, error) {
	if len(specs) > Size || len(saved) > len(specs) {
		return nil, fmt.Errorf("too many resource nodes or saved deltas")
	}
	n := &ResourceNodes{
		order: make([]string, 0, len(specs)),
		spec:  make(map[string]ResourceNodeSpec, len(specs)),
		state: make(map[string]ResourceNodeState, len(saved)),
	}
	anchors := make(map[Cell]bool, len(specs))
	for _, d := range specs {
		if !resourceNodeKey(d.ID) || !resourceNodeKey(d.MaterialKey) ||
			!d.Anchor.Valid() || Land(d.Anchor) != Grass ||
			d.Hits < 1 || d.Hits > maxResourceNodeHits ||
			d.Yield < 1 || d.Yield > maxResourceNodeYield ||
			d.RespawnDays < 1 || d.RespawnDays > maxResourceNodeRespawnDays {
			return nil, fmt.Errorf("invalid surface resource node %q", d.ID)
		}
		if _, exists := n.spec[d.ID]; exists || anchors[d.Anchor] {
			return nil, fmt.Errorf("duplicate resource node ID or anchor: %q at %v", d.ID, d.Anchor)
		}
		n.spec[d.ID] = d
		anchors[d.Anchor] = true
		n.order = append(n.order, d.ID)
	}
	slices.Sort(n.order)
	for _, delta := range saved {
		d, known := n.spec[delta.ID]
		if !known || delta.Remaining < 0 || delta.Remaining >= d.Hits ||
			(delta.Remaining == 0 && delta.RespawnDay < d.RespawnDays) ||
			(delta.Remaining > 0 && delta.RespawnDay != 0) {
			return nil, fmt.Errorf("invalid resource node delta %q", delta.ID)
		}
		if _, exists := n.state[delta.ID]; exists {
			return nil, fmt.Errorf("duplicate resource node delta %q", delta.ID)
		}
		n.state[delta.ID] = delta
	}
	return n, nil
}

func resourceNodeKey(s string) bool {
	if len(s) == 0 || len(s) > 64 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		b := s[i]
		if !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '.' || b == '_' || b == '-') {
			return false
		}
	}
	return true
}

func (n *ResourceNodes) Node(id string) (ResourceNodeSpec, ResourceNodeState, bool) {
	d, ok := n.spec[id]
	if !ok {
		return ResourceNodeSpec{}, ResourceNodeState{}, false
	}
	delta, changed := n.state[id]
	if !changed {
		delta = ResourceNodeState{ID: id, Remaining: d.Hits}
	}
	return d, delta, true
}

// Snapshot returns a detached, deterministic list of non-pristine nodes.
func (n *ResourceNodes) Snapshot() []ResourceNodeState {
	var out []ResourceNodeState
	for _, id := range n.order {
		if delta, changed := n.state[id]; changed {
			out = append(out, delta)
		}
	}
	return out
}

// Strike applies one hit. The caller resolves the target and verifies range,
// scene and collision before invoking it. Clear is the existing mining action;
// a rejected final reward leaves the last hit available. The reward adapter
// must commit the entire reward on true, or leave inventory unchanged on false;
// a preview-only adapter is not sufficient.
// Publish gameplay events and take save snapshots only after Strike returns,
// so observers see the inventory and depletion change together.
func (n *ResourceNodes) Strike(id string, tool Tool, day int, grant func(ResourceNodeReward) bool) ResourceHit {
	d, delta, ok := n.Node(id)
	if n.busy || !ok || delta.Remaining == 0 || tool != Clear ||
		day < 0 || day > math.MaxInt-d.RespawnDays {
		return ResourceHitInvalid
	}
	if delta.Remaining > 1 {
		delta.Remaining--
		n.state[id] = delta
		return ResourceHitDamaged
	}
	if grant == nil {
		return ResourceHitRewardBlocked
	}
	n.busy = true
	defer func() { n.busy = false }()
	if !grant(ResourceNodeReward{MaterialKey: d.MaterialKey, Quantity: d.Yield}) {
		return ResourceHitRewardBlocked
	}
	n.state[id] = ResourceNodeState{ID: id, RespawnDay: day + d.RespawnDays}
	return ResourceHitDepleted
}

// Respawn restores due nodes in stable ID order. An occupied anchor stays
// depleted and is eligible on a later check; skipping never shifts its due day.
// The adapter must account for actors, crops, and placed objects at the anchor.
// Missing occupancy information fails closed.
func (n *ResourceNodes) Respawn(day int, occupied func(Cell) bool) []string {
	if n.busy || day < 0 || occupied == nil {
		return nil
	}
	n.busy = true
	defer func() { n.busy = false }()
	var restored []string
	for _, id := range n.order {
		delta, changed := n.state[id]
		if changed && delta.Remaining == 0 && delta.RespawnDay <= day && !occupied(n.spec[id].Anchor) {
			delete(n.state, id)
			restored = append(restored, id)
		}
	}
	return restored
}
