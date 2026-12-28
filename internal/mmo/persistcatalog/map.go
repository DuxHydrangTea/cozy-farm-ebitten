package persistcatalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
)

// Identity is captured at startup. RegistryDigest remains an in-process
// consistency guard; only PersistenceDigest is stored with sparse map rows.
// Do not activate content while a codec/world is running.
type Identity struct {
	MapID             string
	BaselineVersion   int
	PersistenceDigest string
	RegistryDigest    string
}

type objectIdentity struct {
	ID                              string
	Slot, Width, Depth, BuildMinRow int
	Flags                           []string
	Ground                          c.GroundSpec
}
type treeIdentity struct {
	ID, Base string
	Root     [4]int
	Harvest  c.WoodProfile
}
type terrainIdentity struct {
	Sole                              c.SoleSpec
	Inset, Lip, Width, Height         int
	CollisionProfile, DiagonalSaddles string
	VertexOrigins                     [][]int
	BlockedRows                       []uint64
}
type mapManifest struct {
	Domain, MapID             string
	Version, Rows, Cols, Tile int
	Terrain                   []byte
	Fields                    map[int]r.Plot
	Objects                   []r.Object
	ObjectKinds               []objectIdentity
	Trees                     []treeIdentity
	FencePost                 [4]int
	FenceBeam                 [2]int
	GateBoxes                 [5][4]int
	Geometry                  terrainIdentity
	FarmPortal, FarmArrival   [2]int
	Starter                   r.Cell
	Resources                 []r.SurfaceResource
}

// Capture uses the exact current domain baseline, not art bytes and not the
// mutable player's RNG seed. It is intentionally conservative for geometry,
// stable persistent IDs, object ordering, ownership flags and tree damage
// interpretation. UI labels, source sprite paths/rectangles, draw offsets,
// vegetation FX, and town-only art/metadata do not identify sparse farm rows.
// Price/timer balance changes and other non-map gameplay migrations remain
// subject to their separate save/domain version contracts.
func Capture() (Identity, error) {
	if err := CheckV12Catalog(); err != nil {
		return Identity{}, err
	}
	reg := c.Active()
	base := r.New()
	m := mapManifest{
		Domain: "cozyfarm.private-farm.baseline", MapID: MapID,
		Version: BaselineVersion, Rows: r.Rows, Cols: r.Cols, Tile: r.Tile,
		Terrain: make([]byte, r.Size), Fields: base.Fields, Objects: base.Objects,
		FencePost: reg.Objects.Fence.Post, FenceBeam: reg.Objects.Fence.Beam,
		FarmPortal: reg.Town.Portal.FarmCell, FarmArrival: reg.Town.Portal.FarmArrival, Starter: r.StarterPosition(),
	}
	g := reg.Objects.Gate
	m.GateBoxes = [5][4]int{g.North.Box, g.East.Box, g.South.Box, g.West.Box, g.Isolated.Box}
	for id := range m.Terrain {
		m.Terrain[id] = byte(r.Land(r.From(id)))
	}
	for _, s := range reg.Objects.Objects {
		flags := append([]string(nil), s.Flags...)
		sort.Strings(flags)
		m.ObjectKinds = append(m.ObjectKinds, objectIdentity{s.ID, s.Slot, s.Width, s.Depth, s.BuildMinRow, flags, reg.Objects.GroundProfiles[s.Ground]})
	}
	for _, s := range reg.Trees.Types {
		m.Trees = append(m.Trees, treeIdentity{s.ID, s.Base, s.Root, reg.Trees.Harvest(s)})
	}
	// Tree type definitions are keyed by ID. Rule priority changes which
	// generated objects occur and is already represented in Objects.
	sort.Slice(m.Trees, func(i, j int) bool { return m.Trees[i].ID < m.Trees[j].ID })
	b := reg.Terrain.Shore
	m.Geometry = terrainIdentity{Sole: reg.Terrain.PlayerSole, Inset: b.ContactInset(), Lip: b.LipPixels, Width: b.Atlas.Width, Height: b.Atlas.Height, DiagonalSaddles: b.DiagonalSaddles, VertexOrigins: b.VertexOrigins}
	if b.Collision != nil {
		m.Geometry.CollisionProfile = b.Collision.Profile
	}
	for i := 0; i < b.Atlas.Height; i++ {
		m.Geometry.BlockedRows = append(m.Geometry.BlockedRows, b.Atlas.ContactRow(i))
	}
	base.SurfaceResources(func(v r.SurfaceResource) bool { m.Resources = append(m.Resources, v); return true })
	if reg != c.Active() {
		return Identity{}, fmt.Errorf("registry changed while capturing private farm baseline")
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return Identity{}, err
	}
	sum := sha256.Sum256(raw)
	return Identity{MapID, BaselineVersion, hex.EncodeToString(sum[:]), reg.Digest()}, nil
}

// Compatible is a fail-closed check. A different baseline needs a pinned old
// interpretation and explicit migration; never replay ordinal overrides on it.
func (i Identity) Compatible(mapID string, version int, digest string) bool {
	return i.MapID == mapID && i.BaselineVersion == version && i.PersistenceDigest != "" && i.PersistenceDigest == digest
}
