package river

import (
	"slices"

	rc "cozyfarm.local/golang/content/river"
	"cozyfarm.local/golang/internal/world"
)

// RouteValidationWitness is a successful full exterior route check, scoped
// to exact geometry and feet. It is transient, immutable and never serialized.
// Epoch alone is insufficient: exported Objects/Player may be directly edited,
// and runtime state can be copied. No cache is used for preview/place checks.
type RouteValidationWitness struct {
	registry       *rc.Registry
	catalog        [Count]Spec
	surface        *ResourceNodes
	surfaceEnabled bool
	resources      []ResourceNodeState
	objects        []routeValidationObject
	player         world.Vec
	portal         bool
}
type routeValidationObject struct {
	kind           Kind
	foot           Cell
	subRow, subCol int
	typeID         string
	customPen      bool
}

func routeValidationGeometry(o Object) routeValidationObject {
	return routeValidationObject{o.Kind, o.Foot, o.SubRow, o.SubCol, o.TypeID, o.IsCustomPen()}
}

const maxRouteWitnessObjects = 4096 // Bound transient per-actor memory; dense farms fall back to BFS.

func (s *State) captureRouteWitness(portal bool) *RouteValidationWitness {
	if s.InTown() || s.InInterior() || len(s.Objects) > maxRouteWitnessObjects {
		return nil
	}
	w := &RouteValidationWitness{
		registry: rc.Active(), catalog: Catalog, surface: surfaceCatalog,
		surfaceEnabled: s.surfaceNodesEnabled, resources: slices.Clone(s.ResourceNodeDeltas),
		objects: make([]routeValidationObject, len(s.Objects)), player: s.Player, portal: portal,
	}
	for i, o := range s.Objects {
		w.objects[i] = routeValidationGeometry(o)
	}
	return w
}

// matches is called only after validation rebuilt the spatial index and
// checked surface occupancy. Exact ordered geometry, content and pose are
// required; no hash collision or epoch can incorrectly bless a route.
func (w *RouteValidationWitness) matches(s *State, portal bool) bool {
	if w == nil || s.InTown() || s.InInterior() || portal && !w.portal || w.player != s.Player || w.registry != rc.Active() || w.catalog != Catalog || w.surface != surfaceCatalog || w.surfaceEnabled != s.surfaceNodesEnabled || !slices.Equal(w.resources, s.ResourceNodeDeltas) || len(w.objects) != len(s.Objects) {
		return false
	}
	for i, o := range s.Objects {
		if w.objects[i] != routeValidationGeometry(o) {
			return false
		}
	}
	return true
}

// ValidateLoadedWithRouteWitness preserves all load-time normalization and
// validation. Only the expensive route traversal can be reused, and only
// after exact geometry/pose/content comparison. A nil witness is a cold load.
func (s *State) ValidateLoadedWithRouteWitness(w *RouteValidationWitness) error {
	s.routeMemoEnabled = true
	s.routeValidation = w
	return s.validateLoaded()
}

// RouteWitness is opaque outside River and useful only as an optimization
// hint; a stale witness always falls back to a full route traversal.
func (s *State) RouteWitness() *RouteValidationWitness {
	if s == nil {
		return nil
	}
	return s.routeValidation
}
