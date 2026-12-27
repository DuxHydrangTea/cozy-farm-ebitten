package river

import rc "cozyfarm.local/golang/content/river"

// CollectionNatureRequirement is detached authored metadata only. It contains
// no image bytes and cannot change the canonical registration. The online
// headless verifier uses the same rows/fixture checks as native observation.
type CollectionNatureRequirement struct {
	FixtureID, ObservationID, SpriteID, Asset string
	Anchor                                    Cell
	Frames                                    [][4]int
	VisibleMinutes                            [2]int
	HoldTicks                                 int
}

// CollectionNatureRequirements returns all four only when the entire audited
// registry remains valid. No partial catalog or denominator is ever returned.
func CollectionNatureRequirements() ([]CollectionNatureRequirement, bool) {
	if len(collectionNatureRows) != 4 || !collectionNatureEnabled(true) {
		return nil, false
	}
	result := make([]CollectionNatureRequirement, 0, 4)
	for _, row := range collectionNatureRows {
		// Native graphics gate requires the explicit no-service marker as well.
		exactNoService := false
		for _, f := range rc.Active().Town.Fixtures {
			if f.ID == row.fixture {
				exactNoService = f.Service == "none"
				break
			}
		}
		if !exactNoService {
			return nil, false
		}
		a, ok := collectionFixtureRegistered(row)
		if !ok {
			return nil, false
		}
		q := CollectionNatureRequirement{FixtureID: row.fixture, ObservationID: row.entry.ID, SpriteID: row.sprite, Asset: row.asset, Anchor: row.anchor, Frames: [][4]int{row.crop}}
		if a.Loop != nil {
			q.Frames = append(q.Frames, a.Loop.Frame(1))
			q.VisibleMinutes = *a.Loop.VisibleMinutes
			q.HoldTicks = a.Loop.HoldTicks
		}
		result = append(result, q)
	}
	return result, true
}
