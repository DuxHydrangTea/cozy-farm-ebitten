// Package persistv2 defines pure, server-internal records shared by the storage
// adapter and canonical V12 codec. No storage/SQL, game domain, or wire types.
package persistv2

// Presence preserves JSON member absence/null/object distinctions. The pooled
// warehouse and its goods map have independent presence: the warehouse's
// parent object/NextWarehouseID remains in Aux, only Goods is container-owned.
type Presence uint8

const (
	Missing Presence = iota
	Null
	Object
)

const (
	Bag       = "bag"
	Shipping  = "shipping"
	Warehouse = "warehouse"
)

// Item holds a positive existing V12 FarmItem quantity. ZeroIDs in Container
// preserve explicitly stored zero keys (permitted for Bag and Shipping), not
// physical slots or inventory balances. They are distinct from positive Items.
type Item struct {
	ID       int
	Quantity int64
}

type Container struct {
	Kind     string
	Presence Presence
	Items    []Item
	ZeroIDs  []int
}

type Chunk struct {
	X, Y int
	Data []byte
}

type Entity struct {
	Kind, ID string
	Order    int
	Data     []byte
}

// Projection is a detached, deterministic split of one canonical V12 view.
// Aux contains only fields not owned by the other records. MapID/MapDigest,
// ChunkSize and ObjectCount pin a spatial codec or are zero for an economy-
// only projection. The farm anchor owns owner, revision, cursor and cooldown;
// codec metadata here describes the representation, not gameplay authority.
// Lists must have canonical order and no duplicate keys; all buffers belong to
// the caller. Each codec version must preserve all V12 semantics, including
// absent/null distinctions, array order, IDs, checked amounts, and exact numbers.
type Projection struct {
	CodecVersion int
	MapID        string
	MapDigest    string
	ChunkSize    int
	ObjectCount  int
	Wallet       int64
	Containers   []Container
	Aux          []byte
	Chunks       []Chunk
	Entities     []Entity
}

// Codec splits and reconstructs trusted, validated canonical V12 bytes.
// Split and Join must be deterministic, not modify their inputs and never
// consult a database, runtime clock, client fields or mutable global registry.
// Join must reject incomplete, incompatible or ambiguous projections.
type Codec interface {
	Split(canonicalV12 []byte) (Projection, error)
	Join(Projection) ([]byte, error)
}
