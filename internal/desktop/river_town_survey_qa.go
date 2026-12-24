package desktop

import (
	"fmt"

	c "cozyfarm.local/golang/content/river"
	r "cozyfarm.local/golang/internal/world/river"
)

// prepareTownSurveyQA only places a fresh, disposable debug player. The stock
// map/square fixture walks this player through the real travel gate.
func (g *riverGame) prepareTownSurveyQA(scene string) (bool, error) {
	if matched, err := g.prepareHouseholderQA(scene); matched {
		return true, err
	}
	if matched, err := g.prepareTownStreetQA(scene); matched {
		return true, err
	}
	switch scene {
	case "town-life-noon", "town-life-evening", "town-life-bubble", "town-life-plaza":
		return true, g.prepareTownLifeQA(scene)
	case "town-survey-native":
		return true, g.prepareTownQA("town-map")
	case "town-night":
		if err := g.prepareTownQA("town-square"); err != nil {
			return true, err
		}
		// Opt-in nighttime viewport for art readability, never a normal farm save.
		g.s.Minutes = g.s.Minutes/r.Day*r.Day + 22*60
		return true, nil
	}
	return false, nil
}

// captureTownSurvey reads the exact pre-HUD, pre-map-marker F4 surface at
// native game resolution. It never crops/reprojects a screenshot or duplicates
// any terrain, layer, crop or resident rules from the renderer.
func (q *riverFarmQA) captureTownSurvey() bool {
	if q.scene != "town-survey-native" {
		return false
	}
	t := &c.Active().Town
	q.townGround.resolve(t)
	frame := q.townSurvey(t)
	q.err = (&riverCropReview{capture: q.capture}).write(frame)
	q.done = true
	if q.err == nil {
		dims := frame.Bounds().Size()
		fmt.Printf("PASS: native River town survey %dx%d (%dx%d cells), no HUD or markers\n", dims.X, dims.Y, t.Cols, t.Rows)
	}
	return true
}
