package protocol

// Stable River Kind IDs are append-only. These DTOs describe spatial intent
// and identity, never the mutable Object payload or a transaction ticket.
const (
	CommandBuildAcquire CommandType = "build_acquire"
	CommandBuildPlace   CommandType = "build_place"
	CommandBuildMove    CommandType = "build_move"
	CommandBuildReclaim CommandType = "build_reclaim"
	CommandTreeBuy      CommandType = "tree_buy"
	CommandTreePlace    CommandType = "tree_place"
	CommandTreeMove     CommandType = "tree_move"
	CommandTreeReturn   CommandType = "tree_return"
	MaxBuildKind                    = 27
	MaxTreeBuyQuantity              = 9999
)

type BuildAcquirePayload struct {
	Kind  uint8 `json:"kind" required:"true"`
	Craft bool  `json:"craft" required:"true"`
}
type BuildPlacePayload struct {
	Kind                   uint8 `json:"kind" required:"true"`
	Row                    int   `json:"row" required:"true"`
	Col                    int   `json:"col" required:"true"`
	SubRow                 uint8 `json:"sub_row" required:"true"`
	SubCol                 uint8 `json:"sub_col" required:"true"`
	CustomPen              bool  `json:"custom_pen" required:"true"`
	ConfirmReducedCapacity bool  `json:"confirm_reduced_capacity" required:"true"`
}

// BuildingRef identifies an existing object by exact foot/offset/kind and
// stable ID where the domain has one. Legacy objects use object_id=0 and
// station_id=""; the revision boundary prevents same-cell replacement reuse.
type BuildingRef struct {
	Kind      uint8  `json:"kind" required:"true"`
	Row       int    `json:"row" required:"true"`
	Col       int    `json:"col" required:"true"`
	SubRow    uint8  `json:"sub_row" required:"true"`
	SubCol    uint8  `json:"sub_col" required:"true"`
	ObjectID  uint64 `json:"object_id" required:"true"`
	StationID string `json:"station_id" required:"true"`
}
type BuildingDestination struct {
	Row    int   `json:"row" required:"true"`
	Col    int   `json:"col" required:"true"`
	SubRow uint8 `json:"sub_row" required:"true"`
	SubCol uint8 `json:"sub_col" required:"true"`
}
type BuildMovePayload struct {
	ConfirmReducedCapacity bool                `json:"confirm_reduced_capacity" required:"true"`
	From                   BuildingRef         `json:"from" required:"true"`
	To                     BuildingDestination `json:"to" required:"true"`
}
type BuildReclaimPayload struct {
	Target  BuildingRef `json:"target" required:"true"`
	Confirm bool        `json:"confirm" required:"true"`
}
type TreeBuyPayload struct {
	Species  string `json:"species" required:"true"`
	Quantity int    `json:"quantity" required:"true"`
}
type TreePlacePayload struct {
	Species string `json:"species" required:"true"`
	Row     int    `json:"row" required:"true"`
	Col     int    `json:"col" required:"true"`
}
type TreeMovePayload struct {
	TreeID uint64      `json:"tree_id" required:"true"`
	From   TilePayload `json:"from" required:"true"`
	To     TilePayload `json:"to" required:"true"`
}
type TreeReturnPayload struct {
	TreeID uint64 `json:"tree_id" required:"true"`
	Row    int    `json:"row" required:"true"`
	Col    int    `json:"col" required:"true"`
}

func validBuildTile(row, col int, sr, sc uint8) bool {
	return (TilePayload{Row: row, Col: col}).validate() == nil && sr < 4 && sc < 4
}
func (p BuildAcquirePayload) validate() error {
	if p.Kind > MaxBuildKind {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (p BuildPlacePayload) validate() error {
	if p.Kind > MaxBuildKind || !validBuildTile(p.Row, p.Col, p.SubRow, p.SubCol) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (p BuildingRef) validate() error {
	if p.Kind > MaxBuildKind || !validBuildTile(p.Row, p.Col, p.SubRow, p.SubCol) || p.StationID != "" && !validOpaqueID(p.StationID, 64) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (p BuildingDestination) validate() error {
	if !validBuildTile(p.Row, p.Col, p.SubRow, p.SubCol) {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (p BuildMovePayload) validate() error {
	if err := p.From.validate(); err != nil {
		return err
	}
	return p.To.validate()
}
func (p BuildReclaimPayload) validate() error { return p.Target.validate() }

// The canonical species allowlist is revalidated against the actual content
// registry in domain before a purchase or placement.
func validTreeSpecies(id string) bool {
	return id == "tree.oak" || id == "tree.birch" || id == "tree.spruce"
}
func (p TreeBuyPayload) validate() error {
	if !validTreeSpecies(p.Species) || p.Quantity < 1 || p.Quantity > MaxTreeBuyQuantity {
		return ErrorFor(CodeInvalidAction)
	}
	return nil
}
func (p TreePlacePayload) validate() error {
	if !validTreeSpecies(p.Species) {
		return ErrorFor(CodeInvalidAction)
	}
	return (TilePayload{Row: p.Row, Col: p.Col}).validate()
}
func (p TreeMovePayload) validate() error {
	if p.TreeID == 0 {
		return ErrorFor(CodeInvalidAction)
	}
	if err := p.From.validate(); err != nil {
		return err
	}
	return p.To.validate()
}
func (p TreeReturnPayload) validate() error {
	if p.TreeID == 0 {
		return ErrorFor(CodeInvalidAction)
	}
	return (TilePayload{Row: p.Row, Col: p.Col}).validate()
}
