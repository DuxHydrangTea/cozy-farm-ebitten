package rivercontent

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

// Stable P5-C content identifiers. Domain ownership remains in world/river.
const CommunityGardenBoardFixtureID = "community_garden_board"
const CommunityGardenLandmarkID = "community-garden"
const CommunityGardenPennantFixtureID = "community-garden-pennant"

//go:embed testdata/community_garden_qa.json
var communityGardenQAJSON []byte

func CommunityGardenQARegistry(base *Registry) (*Registry, error) {
	return communityGardenQARegistry(base, true)
}

// CommunityGardenLegacyQARegistry reconstructs a pre-feature registry for
// old-save and fail-closed tests; never called on normal game startup.
func CommunityGardenLegacyQARegistry(base *Registry) (*Registry, error) {
	return communityGardenQARegistry(base, false)
}

func communityGardenQARegistry(base *Registry, enable bool) (*Registry, error) {
	if base == nil {
		return nil, fmt.Errorf("missing base registry")
	}
	var addition struct {
		Version  int           `json:"version"`
		Fixtures []TownFixture `json:"fixtures"`
		Ground   []TownPatch   `json:"ground"`
		Landmark TownLandmark  `json:"landmark"`
	}
	if err := decodeDocument(communityGardenQAJSON, &addition); err != nil {
		return nil, err
	}
	docs := base.source
	var town TownSpec
	if err := decodeDocument(docs[3], &town); err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, f := range addition.Fixtures {
		ids[f.ID] = true
	}
	fs := town.Fixtures[:0]
	for _, f := range town.Fixtures {
		if !ids[f.ID] {
			fs = append(fs, f)
		}
	}
	town.Fixtures = fs
	landmarks := town.Landmarks[:0]
	for _, p := range town.Landmarks {
		if p.ID != addition.Landmark.ID {
			landmarks = append(landmarks, p)
		}
	}
	town.Landmarks = landmarks
	patches := town.Ground[:0]
	for _, p := range town.Ground {
		matched := false
		for _, a := range addition.Ground {
			if p == a {
				matched = true
				break
			}
		}
		if !matched {
			patches = append(patches, p)
		}
	}
	town.Ground = patches
	if enable {
		town.Ground = append(town.Ground, addition.Ground...)
		town.Fixtures = append(town.Fixtures, addition.Fixtures...)
		town.Landmarks = append(town.Landmarks, addition.Landmark)
	}
	b, err := json.Marshal(town)
	if err != nil {
		return nil, err
	}
	docs[3] = b
	return decodeDocs(docs)
}

// CommunityGardenLandmark reads the paired map pin and real interaction point.
func CommunityGardenLandmark(t *TownSpec) (TownLandmark, [2]int, bool) {
	if t == nil {
		return TownLandmark{}, [2]int{}, false
	}
	p, ok := t.Landmark(CommunityGardenLandmarkID)
	if !ok {
		return TownLandmark{}, [2]int{}, false
	}
	for _, f := range t.Fixtures {
		if f.ID == CommunityGardenBoardFixtureID && f.Approach != nil && f.Service == "talk" {
			return p, *f.Approach, true
		}
	}
	return TownLandmark{}, [2]int{}, false
}
