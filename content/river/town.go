package rivercontent

import "image"

// TownSpec defines a separate scene. Cell pairs always mean [row,column].
// Stable string IDs identify places/people; selling and buying are distinct
// service categories, not building-name or scene-coordinate special cases.
type TownSpec struct {
	Areas            []TownArea `json:"areas,omitempty"`
	WaterPatches     [][4]int   `json:"water_patches,omitempty"`
	water            map[[2]int]uint8
	Landmarks        []TownLandmark        `json:"landmarks,omitempty"`
	BoundaryProfiles []TownBoundaryProfile `json:"boundary_profiles,omitempty"`
	Boundaries       []TownBoundaryRun     `json:"boundaries,omitempty"`
	boundaryTiles    []TownBoundaryTile
	FloorMaterials   []TownFloorMaterial `json:"floor_materials,omitempty"`
	ClearLanes       []TownClearLane     `json:"clear_lanes,omitempty"`
	RoadsideSprites  []string            `json:"roadside_sprites,omitempty"`
	Art              []TownArt           `json:"art,omitempty"`
	localArt         map[string]TownArt
	contact          []image.Rectangle
	Frames           []TownFrame    `json:"frames,omitempty"`
	PlazaInlay       *TownInlay     `json:"plaza_inlay,omitempty"`
	Version          int            `json:"version"`
	ID               string         `json:"id"`
	Name             string         `json:"name"`
	Rows             int            `json:"rows"`
	Cols             int            `json:"cols"`
	Portal           TownPortal     `json:"portal"`
	Ground           []TownPatch    `json:"ground"`
	Fixtures         []TownFixture  `json:"fixtures"`
	Residents        []TownResident `json:"residents"`
}

// TownInlay describes one optional native tile from a whole, existing PNG.
// A town authored without it uses the normal paving material.
type TownInlay struct {
	Asset  string `json:"asset"`
	Source [4]int `json:"source"` // source x,y,width,height, in native pixels
}

type TownPortal struct {
	FarmCell    [2]int `json:"farm_cell"`
	FarmArrival [2]int `json:"farm_arrival"`
	TownCell    [2]int `json:"town_cell"`
	TownArrival [2]int `json:"town_arrival"`
}
type TownPatch struct {
	Kind string `json:"kind"`
	Rect [4]int `json:"rect"` // top row, left col, height, width in cells; later patches win
}
type TownFixture struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Sprite   string  `json:"sprite"`
	Cell     [2]int  `json:"cell"`  // art bottom at center of cell + (0,8) native pixels
	Solid    [4]int  `json:"solid"` // native [minX,minY,maxX,maxY) from that cell's center; zeros are decorative
	Service  string  `json:"service"`
	Approach *[2]int `json:"approach,omitempty"` // publicly reachable interaction cell
}
type TownResident struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Line  string `json:"line"`
	Skin  int    `json:"skin"`
	Cell  [2]int `json:"cell"`
	Venue string `json:"venue"` // fixture ID, or empty for an independent resident
}
